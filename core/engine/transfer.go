// Package engine implements the F2 file transfer state machine over QUIC.
package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/mibatman1/crossharing/core/proto"
	"github.com/mibatman1/crossharing/core/transport"
	"github.com/quic-go/quic-go"
	"github.com/zeebo/blake3"
)

const chunkBytes = 64 * 1024 // 64 KiB read/write buffer

// EventSink receives transfer lifecycle events (Observer pattern).
type EventSink interface {
	OnTransferEvent(eventType string, payload any)
}

// Config configures the TransferEngine.
type Config struct {
	DeviceID   string
	DeviceName string
	DeviceType string
	SaveDir    string
}

type pendingDecision struct {
	ch chan bool
}

// TransferEngine runs the QUIC listener and handles sending/receiving files.
type TransferEngine struct {
	cfg      Config
	identity *transport.Identity
	sink     EventSink
	listener *quic.Listener
	port     int

	mu      sync.Mutex
	pending map[string]*pendingDecision
	cancel  context.CancelFunc
}

// NewTransferEngine creates an engine with an Ed25519 identity.
func NewTransferEngine(cfg Config, id *transport.Identity, sink EventSink) *TransferEngine {
	return &TransferEngine{
		cfg:      cfg,
		identity: id,
		sink:     sink,
		pending:  make(map[string]*pendingDecision),
	}
}

// Start opens the QUIC listener (preferring preferredPort) and accepts peers.
func (te *TransferEngine) Start(parent context.Context, preferredPort int) (int, error) {
	te.Stop()

	ln, actualPort, err := transport.ListenQUIC(preferredPort, te.identity.ServerTLSConfig(nil))
	if err != nil {
		return 0, err
	}

	ctx, cancel := context.WithCancel(parent)
	te.mu.Lock()
	te.listener = ln
	te.port = actualPort
	te.cancel = cancel
	te.mu.Unlock()

	go func() {
		for {
			conn, err := ln.Accept(ctx)
			if err != nil {
				return
			}
			go te.handleIncomingConn(ctx, conn)
		}
	}()

	return actualPort, nil
}

// Port returns the actual UDP port the QUIC listener is bound to.
func (te *TransferEngine) Port() int {
	te.mu.Lock()
	defer te.mu.Unlock()
	return te.port
}

// SetSaveDir updates where received files are stored.
func (te *TransferEngine) SetSaveDir(dir string) {
	te.mu.Lock()
	te.cfg.SaveDir = dir
	te.mu.Unlock()
}

// Stop closes the QUIC listener and cancels pending transfers.
func (te *TransferEngine) Stop() {
	te.mu.Lock()
	cancel := te.cancel
	ln := te.listener
	te.cancel = nil
	te.listener = nil
	te.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if ln != nil {
		_ = ln.Close()
	}
}

// RespondTransfer delivers the user's Accept or Decline choice to a waiting offer.
func (te *TransferEngine) RespondTransfer(transferID string, accept bool) error {
	te.mu.Lock()
	dec, ok := te.pending[transferID]
	if ok {
		delete(te.pending, transferID)
	}
	te.mu.Unlock()

	if !ok {
		return fmt.Errorf("no pending transfer %s", transferID)
	}
	select {
	case dec.ch <- accept:
	default:
	}
	return nil
}

// SendFile connects to a peer over QUIC + mutual TLS 1.3 and sends one file.
func (te *TransferEngine) SendFile(ctx context.Context, ip string, port int, filePath string) (string, error) {
	info, err := os.Stat(filePath)
	if err != nil {
		return "", fmt.Errorf("stat file: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("folders are added in F3; please pick a file")
	}

	tidBytes, tidHex := newTransferID()
	addr := net.JoinHostPort(ip, fmt.Sprintf("%d", port))

	go te.runSendFile(ctx, addr, tidBytes, tidHex, filePath, info.Name(), info.Size())
	return tidHex, nil
}

func (te *TransferEngine) runSendFile(
	ctx context.Context,
	addr string,
	tidBytes [16]byte,
	tidHex string,
	filePath, fileName string,
	fileSize int64,
) {
	fail := func(err error) {
		te.emit("transfer_error", map[string]any{
			"transfer_id": tidHex,
			"direction":   "send",
			"file_name":   fileName,
			"error":       err.Error(),
		})
	}

	connCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	conn, err := quic.DialAddr(connCtx, addr, te.identity.ClientTLSConfig(nil), &quic.Config{
		MaxIdleTimeout:  30 * time.Second,
		KeepAlivePeriod: 10 * time.Second,
	})
	if err != nil {
		fail(fmt.Errorf("connect %s: %w", addr, err))
		return
	}
	defer conn.CloseWithError(0, "done")

	peerFP, err := transport.PeerFingerprint(conn)
	if err != nil {
		fail(err)
		return
	}
	sas, err := transport.DeriveSAS(conn, te.identity.Fingerprint, peerFP)
	if err != nil {
		fail(err)
		return
	}

	ctrl, err := conn.OpenStreamSync(connCtx)
	if err != nil {
		fail(fmt.Errorf("open control stream: %w", err))
		return
	}

	// 1. Exchange HELLO.
	if err := proto.WriteControl(ctrl, proto.MsgHello, proto.Hello{
		ProtocolVersion: proto.ProtocolVersion,
		DeviceID:        te.cfg.DeviceID,
		DeviceName:      te.cfg.DeviceName,
		DeviceType:      te.cfg.DeviceType,
	}); err != nil {
		fail(err)
		return
	}
	env, err := proto.ReadControl(ctrl)
	if err != nil {
		fail(err)
		return
	}
	if env.Type != proto.MsgHello {
		fail(fmt.Errorf("expected HELLO, got %s", env.Type))
		return
	}
	var peerHello proto.Hello
	if err := cbor.Unmarshal(env.Payload, &peerHello); err != nil {
		fail(err)
		return
	}

	// 2. Send OFFER and wait for ACCEPT / DECLINE.
	const fileID uint32 = 1
	if err := proto.WriteControl(ctrl, proto.MsgOffer, proto.Offer{
		TransferID: tidHex,
		Kind:       "files",
		Files:      []proto.FileInfo{{FileID: fileID, Name: fileName, Size: fileSize}},
		TotalSize:  fileSize,
	}); err != nil {
		fail(err)
		return
	}

	te.emit("transfer_progress", map[string]any{
		"transfer_id": tidHex,
		"direction":   "send",
		"peer_name":   peerHello.DeviceName,
		"file_name":   fileName,
		"bytes_done":  0,
		"total_bytes": fileSize,
		"status":      "waiting_accept",
		"sas":         strings.Join(sas[:], " "),
	})

	respEnv, err := proto.ReadControl(ctrl)
	if err != nil {
		fail(err)
		return
	}
	if respEnv.Type == proto.MsgDecline {
		fail(fmt.Errorf("%s declined the transfer", peerHello.DeviceName))
		return
	}
	if respEnv.Type != proto.MsgAccept {
		fail(fmt.Errorf("expected ACCEPT, got %s", respEnv.Type))
		return
	}

	// 3. Stream file over a unidirectional QUIC stream while computing BLAKE3.
	f, err := os.Open(filePath)
	if err != nil {
		fail(err)
		return
	}
	defer f.Close()

	dataStream, err := conn.OpenUniStreamSync(connCtx)
	if err != nil {
		fail(err)
		return
	}
	if err := proto.WriteFileHeader(dataStream, tidBytes, fileID, 0); err != nil {
		fail(err)
		return
	}

	hasher := blake3.New()
	buf := make([]byte, chunkBytes)
	var sent int64
	lastEmit := time.Now()

	for {
		n, readErr := f.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if _, err := dataStream.Write(chunk); err != nil {
				fail(err)
				return
			}
			_, _ = hasher.Write(chunk)
			sent += int64(n)

			if time.Since(lastEmit) >= 120*time.Millisecond || sent == fileSize {
				te.emit("transfer_progress", map[string]any{
					"transfer_id": tidHex,
					"direction":   "send",
					"peer_name":   peerHello.DeviceName,
					"file_name":   fileName,
					"bytes_done":  sent,
					"total_bytes": fileSize,
					"status":      "sending",
					"sas":         strings.Join(sas[:], " "),
				})
				lastEmit = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			fail(readErr)
			return
		}
	}
	if err := dataStream.Close(); err != nil {
		fail(err)
		return
	}

	// 4. Send FILE_DONE with BLAKE3 digest and wait for receiver's FILE_OK.
	digest := hex.EncodeToString(hasher.Sum(nil))
	if err := proto.WriteControl(ctrl, proto.MsgFileDone, proto.FileDone{
		FileID: fileID,
		Blake3: digest,
	}); err != nil {
		fail(err)
		return
	}

	ackEnv, err := proto.ReadControl(ctrl)
	if err != nil {
		fail(err)
		return
	}
	if ackEnv.Type == proto.MsgFileFail {
		var res proto.FileResult
		_ = cbor.Unmarshal(ackEnv.Payload, &res)
		fail(fmt.Errorf("receiver rejected file: %s", res.Reason))
		return
	}
	if ackEnv.Type != proto.MsgFileOK {
		fail(fmt.Errorf("expected FILE_OK, got %s", ackEnv.Type))
		return
	}

	te.emit("transfer_complete", map[string]any{
		"transfer_id": tidHex,
		"direction":   "send",
		"peer_name":   peerHello.DeviceName,
		"file_name":   fileName,
		"total_bytes": fileSize,
		"blake3":      digest,
	})
}

func (te *TransferEngine) handleIncomingConn(ctx context.Context, conn *quic.Conn) {
	defer conn.CloseWithError(0, "done")

	ctrl, err := conn.AcceptStream(ctx)
	if err != nil {
		return
	}

	peerFP, err := transport.PeerFingerprint(conn)
	if err != nil {
		return
	}
	sas, err := transport.DeriveSAS(conn, te.identity.Fingerprint, peerFP)
	if err != nil {
		return
	}

	// 1. Read sender HELLO and reply with our HELLO.
	env, err := proto.ReadControl(ctrl)
	if err != nil || env.Type != proto.MsgHello {
		return
	}
	var peerHello proto.Hello
	if err := cbor.Unmarshal(env.Payload, &peerHello); err != nil {
		return
	}
	if err := proto.WriteControl(ctrl, proto.MsgHello, proto.Hello{
		ProtocolVersion: proto.ProtocolVersion,
		DeviceID:        te.cfg.DeviceID,
		DeviceName:      te.cfg.DeviceName,
		DeviceType:      te.cfg.DeviceType,
	}); err != nil {
		return
	}

	// 2. Read OFFER.
	offerEnv, err := proto.ReadControl(ctrl)
	if err != nil || offerEnv.Type != proto.MsgOffer {
		return
	}
	var offer proto.Offer
	if err := cbor.Unmarshal(offerEnv.Payload, &offer); err != nil || len(offer.Files) == 0 {
		return
	}
	fileInfo := offer.Files[0]
	safeName := proto.SanitizeFilename(fileInfo.Name)

	fail := func(err error) {
		te.emit("transfer_error", map[string]any{
			"transfer_id": offer.TransferID,
			"direction":   "receive",
			"peer_name":   peerHello.DeviceName,
			"file_name":   safeName,
			"error":       err.Error(),
		})
	}

	// 3. Ask the UI whether the user accepts this incoming file.
	dec := &pendingDecision{ch: make(chan bool, 1)}
	te.mu.Lock()
	te.pending[offer.TransferID] = dec
	te.mu.Unlock()

	te.emit("transfer_incoming", map[string]any{
		"transfer_id": offer.TransferID,
		"peer_name":   peerHello.DeviceName,
		"peer_type":   peerHello.DeviceType,
		"peer_fp":     peerFP,
		"file_name":   safeName,
		"file_size":   fileInfo.Size,
		"sas":         strings.Join(sas[:], " "),
	})

	var accepted bool
	select {
	case accepted = <-dec.ch:
	case <-time.After(2 * time.Minute):
		te.mu.Lock()
		delete(te.pending, offer.TransferID)
		te.mu.Unlock()
		accepted = false
	case <-ctx.Done():
		return
	}

	if !accepted {
		_ = proto.WriteControl(ctrl, proto.MsgDecline, proto.Decline{
			TransferID: offer.TransferID,
			Reason:     "user",
		})
		return
	}

	if err := proto.WriteControl(ctrl, proto.MsgAccept, proto.Accept{
		TransferID: offer.TransferID,
		FileIDs:    []uint32{fileInfo.FileID},
	}); err != nil {
		fail(err)
		return
	}

	// 4. Accept the unidirectional file stream and write to a temp file first.
	dataStream, err := conn.AcceptUniStream(ctx)
	if err != nil {
		fail(err)
		return
	}
	ver, _, _, _, err := proto.ReadFileHeader(dataStream)
	if err != nil || ver != 1 {
		fail(fmt.Errorf("invalid file stream header: %v", err))
		return
	}

	te.mu.Lock()
	saveDir := te.cfg.SaveDir
	te.mu.Unlock()
	if saveDir == "" {
		saveDir = os.TempDir()
	}
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		fail(err)
		return
	}

	partPath := filepath.Join(saveDir, fmt.Sprintf(".%s.%s.part", safeName, offer.TransferID[:8]))
	outFile, err := os.Create(partPath)
	if err != nil {
		fail(err)
		return
	}
	defer func() {
		_ = outFile.Close()
		_ = os.Remove(partPath) // No-op once renamed on success.
	}()

	hasher := blake3.New()
	buf := make([]byte, chunkBytes)
	var received int64
	lastEmit := time.Now()

	for {
		n, readErr := dataStream.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if _, err := outFile.Write(chunk); err != nil {
				fail(err)
				return
			}
			_, _ = hasher.Write(chunk)
			received += int64(n)

			if time.Since(lastEmit) >= 120*time.Millisecond || received == fileInfo.Size {
				te.emit("transfer_progress", map[string]any{
					"transfer_id": offer.TransferID,
					"direction":   "receive",
					"peer_name":   peerHello.DeviceName,
					"file_name":   safeName,
					"bytes_done":  received,
					"total_bytes": fileInfo.Size,
					"status":      "receiving",
					"sas":         strings.Join(sas[:], " "),
				})
				lastEmit = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			fail(readErr)
			return
		}
	}
	if err := outFile.Close(); err != nil {
		fail(err)
		return
	}

	// 5. Verify BLAKE3 digest from FILE_DONE before moving the file into place.
	doneEnv, err := proto.ReadControl(ctrl)
	if err != nil || doneEnv.Type != proto.MsgFileDone {
		fail(fmt.Errorf("expected FILE_DONE: %v", err))
		return
	}
	var done proto.FileDone
	if err := cbor.Unmarshal(doneEnv.Payload, &done); err != nil {
		fail(err)
		return
	}

	actualDigest := hex.EncodeToString(hasher.Sum(nil))
	if actualDigest != done.Blake3 {
		_ = proto.WriteControl(ctrl, proto.MsgFileFail, proto.FileResult{
			FileID: fileInfo.FileID,
			Reason: "blake3 mismatch",
		})
		fail(fmt.Errorf("hash mismatch: got %s want %s", actualDigest, done.Blake3))
		return
	}

	finalPath := uniquePath(saveDir, safeName)
	if err := os.Rename(partPath, finalPath); err != nil {
		fail(err)
		return
	}

	_ = proto.WriteControl(ctrl, proto.MsgFileOK, proto.FileResult{FileID: fileInfo.FileID})
	te.emit("transfer_complete", map[string]any{
		"transfer_id": offer.TransferID,
		"direction":   "receive",
		"peer_name":   peerHello.DeviceName,
		"file_name":   filepath.Base(finalPath),
		"saved_path":  finalPath,
		"total_bytes": received,
		"blake3":      actualDigest,
	})
}

func (te *TransferEngine) emit(eventType string, payload any) {
	if te.sink != nil {
		te.sink.OnTransferEvent(eventType, payload)
	}
}

func newTransferID() ([16]byte, string) {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return b, hex.EncodeToString(b[:])
}

func uniquePath(dir, name string) string {
	candidate := filepath.Join(dir, name)
	if _, err := os.Stat(candidate); os.IsNotExist(err) {
		return candidate
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		p := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return p
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%d-%s", time.Now().Unix(), name))
}
