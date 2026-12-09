// Package engine implements multi-file, folder, and resumable QUIC transfers.
package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/mibatman1/crossharing/core/proto"
	"github.com/mibatman1/crossharing/core/store"
	"github.com/mibatman1/crossharing/core/transport"
	"github.com/quic-go/quic-go"
	"github.com/zeebo/blake3"
)

const (
	chunkBytes              = 1024 * 1024 // 1 MiB pipelined read/write buffer
	maxConcurrentFiles      = 8           // Up to 8 unidirectional file streams at once
	maxTextBytes            = 1 << 20     // 1 MiB cap for clipboard/text sharing
	superSpeedMinBytes      = 8 << 20     // 8 MiB threshold for multi-connection striping
	defaultSuperSpeedStripe = 4           // 4 parallel QUIC connections in Super Speed mode
)

// EventSink receives transfer lifecycle events (Observer pattern).
type EventSink interface {
	OnTransferEvent(eventType string, payload any)
}

// PairHandler handles incoming pairing requests on the QUIC control stream.
type PairHandler interface {
	HandleIncomingPair(conn *quic.Conn, ctrl *quic.Stream, peerHello proto.Hello, firstEnv proto.Envelope)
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

type localFileEntry struct {
	info proto.FileInfo
	path string
}

// TransferEngine runs the QUIC listener and handles sending/receiving files.
type TransferEngine struct {
	cfg      Config
	identity *transport.Identity
	store    store.Store
	sink     EventSink
	pairer   PairHandler
	listener *quic.Listener
	port     int

	mu             sync.Mutex
	superSpeed     bool
	pending        map[string]*pendingDecision
	active         map[string]context.CancelFunc
	cancel         context.CancelFunc
	stripeSessions sync.Map // transferID -> *stripeSession
}

// NewTransferEngine creates an engine with an Ed25519 identity and optional Store.
func NewTransferEngine(cfg Config, id *transport.Identity, st store.Store, sink EventSink) *TransferEngine {
	return &TransferEngine{
		cfg:      cfg,
		identity: id,
		store:    st,
		sink:     sink,
		pending:  make(map[string]*pendingDecision),
		active:   make(map[string]context.CancelFunc),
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

// SetDeviceName updates the advertised device name for future transfers.
func (te *TransferEngine) SetDeviceName(name string) {
	te.mu.Lock()
	te.cfg.DeviceName = name
	te.mu.Unlock()
}

// SetSuperSpeed enables or disables opt-in multi-connection QUIC striping.
func (te *TransferEngine) SetSuperSpeed(enabled bool) {
	te.mu.Lock()
	te.superSpeed = enabled
	te.mu.Unlock()
}

// SuperSpeed returns whether multi-connection QUIC striping is enabled.
func (te *TransferEngine) SuperSpeed() bool {
	te.mu.Lock()
	defer te.mu.Unlock()
	return te.superSpeed
}

// SetPairHandler attaches a handler for incoming QR/code pairing requests.
func (te *TransferEngine) SetPairHandler(ph PairHandler) {
	te.mu.Lock()
	te.pairer = ph
	te.mu.Unlock()
}

// Stop closes the QUIC listener and cancels active transfers.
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

// CancelTransfer aborts an active transfer by ID.
func (te *TransferEngine) CancelTransfer(transferID string) bool {
	te.mu.Lock()
	cancel, ok := te.active[transferID]
	dec, hasPending := te.pending[transferID]
	if hasPending {
		delete(te.pending, transferID)
	}
	te.mu.Unlock()

	if hasPending {
		select {
		case dec.ch <- false:
		default:
		}
	}
	if ok && cancel != nil {
		cancel()
		return true
	}
	return hasPending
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

// SendFile sends a single file (kept for convenience).
func (te *TransferEngine) SendFile(ctx context.Context, ip string, port int, filePath string) (string, error) {
	return te.SendItems(ctx, ip, port, []string{filePath}, "")
}

// SendText sends clipboard or text content (up to 1 MB) over E2EE QUIC.
func (te *TransferEngine) SendText(ctx context.Context, ip string, port int, text string) (string, error) {
	if len(text) == 0 {
		return "", fmt.Errorf("text cannot be empty")
	}
	if len(text) > maxTextBytes {
		return "", fmt.Errorf("text exceeds 1 MB limit")
	}
	_, tidHex := newTransferID()
	addr := net.JoinHostPort(ip, fmt.Sprintf("%d", port))

	go func() {
		connCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()

		fail := func(err error) {
			te.emit("transfer_error", map[string]any{
				"transfer_id": tidHex,
				"direction":   "send",
				"file_name":   "Clipboard text",
				"error":       err.Error(),
			})
		}

		conn, err := quic.DialAddr(connCtx, addr, te.identity.ClientTLSConfig(nil), &quic.Config{MaxIdleTimeout: 15 * time.Second})
		if err != nil {
			fail(err)
			return
		}
		defer conn.CloseWithError(0, "done")

		ctrl, err := conn.OpenStreamSync(connCtx)
		if err != nil {
			fail(err)
			return
		}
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
		if err != nil || env.Type != proto.MsgHello {
			fail(fmt.Errorf("handshake failed: %v", err))
			return
		}
		var peerHello proto.Hello
		_ = cbor.Unmarshal(env.Payload, &peerHello)

		if err := proto.WriteControl(ctrl, proto.MsgText, proto.TextPayload{
			TransferID: tidHex,
			Text:       text,
		}); err != nil {
			fail(err)
			return
		}

		ack, err := proto.ReadControl(ctrl)
		if err != nil || ack.Type != proto.MsgFileOK {
			fail(fmt.Errorf("peer did not confirm text: %v", err))
			return
		}
		te.emit("transfer_complete", map[string]any{
			"transfer_id": tidHex,
			"direction":   "send",
			"peer_name":   peerHello.DeviceName,
			"file_name":   "Clipboard text",
			"total_bytes": len(text),
		})
	}()

	return tidHex, nil
}

// SendItems sends multiple files and/or folders recursively.
// Pass resumeTransferID to resume an interrupted transfer with the same ID.
func (te *TransferEngine) SendItems(
	ctx context.Context,
	ip string,
	port int,
	paths []string,
	resumeTransferID string,
) (string, error) {
	entries, totalSize, err := expandPaths(paths)
	if err != nil {
		return "", err
	}
	if len(entries) == 0 {
		return "", fmt.Errorf("no files found to send")
	}

	var tidBytes [16]byte
	var tidHex string
	if resumeTransferID != "" {
		raw, err := hex.DecodeString(resumeTransferID)
		if err != nil || len(raw) != 16 {
			return "", fmt.Errorf("invalid resume transfer_id")
		}
		copy(tidBytes[:], raw)
		tidHex = resumeTransferID
	} else {
		tidBytes, tidHex = newTransferID()
	}

	addr := net.JoinHostPort(ip, fmt.Sprintf("%d", port))
	txCtx, cancel := context.WithCancel(ctx)
	te.registerActive(tidHex, cancel)

	go te.runSendItems(txCtx, cancel, addr, tidBytes, tidHex, entries, totalSize)
	return tidHex, nil
}

func (te *TransferEngine) runSendItems(
	ctx context.Context,
	cancel context.CancelFunc,
	addr string,
	tidBytes [16]byte,
	tidHex string,
	entries []localFileEntry,
	totalSize int64,
) {
	defer func() {
		cancel()
		te.unregisterActive(tidHex)
	}()

	displayName := entries[0].info.Name
	if len(entries) > 1 {
		displayName = fmt.Sprintf("%s (+%d more)", entries[0].info.Name, len(entries)-1)
	}

	fail := func(err error) {
		te.recordHistory(tidHex, "send", addr, "error", totalSize, len(entries), time.Now().Unix())
		te.emit("transfer_error", map[string]any{
			"transfer_id": tidHex,
			"direction":   "send",
			"file_name":   displayName,
			"file_count":  len(entries),
			"error":       err.Error(),
		})
	}

	connCtx, connCancel := context.WithTimeout(ctx, 30*time.Minute)
	defer connCancel()

	conn, err := quic.DialAddr(connCtx, addr, te.identity.ClientTLSConfig(nil), transport.DefaultQUICConfig())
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
	sasStr := strings.Join(sas[:], " ")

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
	if err != nil || env.Type != proto.MsgHello {
		fail(fmt.Errorf("handshake failed: %v", err))
		return
	}
	var peerHello proto.Hello
	if err := cbor.Unmarshal(env.Payload, &peerHello); err != nil {
		fail(err)
		return
	}

	// 2. Send OFFER with all file metadata and wait for ACCEPT / DECLINE.
	offerFiles := make([]proto.FileInfo, len(entries))
	for i, e := range entries {
		offerFiles[i] = e.info
	}
	useSuperSpeed := te.SuperSpeed() && len(entries) == 1 && entries[0].info.Size >= superSpeedMinBytes
	if err := proto.WriteControl(ctrl, proto.MsgOffer, proto.Offer{
		TransferID: tidHex,
		Kind:       "files",
		Files:      offerFiles,
		TotalSize:  totalSize,
		SuperSpeed: useSuperSpeed,
	}); err != nil {
		fail(err)
		return
	}

	te.recordHistory(tidHex, "send", peerHello.DeviceName, "waiting", totalSize, len(entries), 0)
	te.emit("transfer_progress", map[string]any{
		"transfer_id": tidHex,
		"direction":   "send",
		"peer_name":   peerHello.DeviceName,
		"file_name":   displayName,
		"file_count":  len(entries),
		"bytes_done":  0,
		"total_bytes": totalSize,
		"status":      "waiting_accept",
		"sas":         sasStr,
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
	var accept proto.Accept
	if err := cbor.Unmarshal(respEnv.Payload, &accept); err != nil {
		fail(err)
		return
	}

	// Calculate bytes already acknowledged on the receiver from previous attempts.
	var totalDone atomic.Int64
	startBlocks := make(map[uint32]uint32, len(entries))
	for _, entry := range entries {
		if rawBm, ok := accept.Resume[entry.info.FileID]; ok && len(rawBm) > 0 {
			bm := store.BitmapFromBytes(rawBm)
			numBlocks := numBlocksForSize(entry.info.Size, entry.info.BlockSize)
			sb := uint32(bm.FirstMissing(numBlocks))
			startBlocks[entry.info.FileID] = sb
			totalDone.Add(bm.ContiguousPrefixBytes(entry.info.BlockSize, entry.info.Size))
		}
	}

	// Listen for FILE_OK / FILE_FAIL / CANCEL on the control stream while sending.
	var ctrlMu sync.Mutex
	fileOKCount := 0
	ctrlDone := make(chan error, 1)
	go func() {
		for {
			m, err := proto.ReadControl(ctrl)
			if err != nil {
				ctrlDone <- err
				return
			}
			switch m.Type {
			case proto.MsgFileOK:
				fileOKCount++
				if fileOKCount >= len(entries) {
					ctrlDone <- nil
					return
				}
			case proto.MsgFileFail:
				var res proto.FileResult
				_ = cbor.Unmarshal(m.Payload, &res)
				ctrlDone <- fmt.Errorf("receiver rejected file %d: %s", res.FileID, res.Reason)
				return
			case proto.MsgCancel:
				ctrlDone <- fmt.Errorf("transfer cancelled by %s", peerHello.DeviceName)
				return
			}
		}
	}()

	// 3. Stream up to maxConcurrentFiles files concurrently.
	var lastEmitUnix atomic.Int64
	if accept.Stripes > 1 && len(entries) == 1 && startBlocks[entries[0].info.FileID] == 0 {
		digest, err := te.sendFileStriped(connCtx, addr, peerFP, tidHex, entries[0], accept.Stripes, func(delta int64) {
			done := totalDone.Add(delta)
			now := time.Now().UnixMilli()
			prev := lastEmitUnix.Load()
			if now-prev >= 120 || done >= totalSize {
				if lastEmitUnix.CompareAndSwap(prev, now) {
					te.emit("transfer_progress", map[string]any{
						"transfer_id": tidHex,
						"direction":   "send",
						"peer_name":   peerHello.DeviceName,
						"file_name":   displayName,
						"file_count":  len(entries),
						"bytes_done":  done,
						"total_bytes": totalSize,
						"status":      "sending",
						"sas":         sasStr,
					})
				}
			}
		})
		if err != nil {
			fail(err)
			return
		}
		ctrlMu.Lock()
		err = proto.WriteControl(ctrl, proto.MsgFileDone, proto.FileDone{
			FileID: entries[0].info.FileID,
			Blake3: digest,
		})
		ctrlMu.Unlock()
		if err != nil {
			fail(err)
			return
		}
		if err := <-ctrlDone; err != nil {
			fail(err)
			return
		}
		te.recordHistory(tidHex, "send", peerHello.DeviceName, "complete", totalSize, len(entries), time.Now().Unix())
		te.emit("transfer_complete", map[string]any{
			"transfer_id": tidHex,
			"direction":   "send",
			"peer_name":   peerHello.DeviceName,
			"file_name":   displayName,
			"file_count":  len(entries),
			"total_bytes": totalSize,
		})
		return
	}

	sem := make(chan struct{}, maxConcurrentFiles)
	var wg sync.WaitGroup
	var firstErr error
	var errMu sync.Mutex

	for _, entry := range entries {
		startBlock := startBlocks[entry.info.FileID]
		numBlocks := numBlocksForSize(entry.info.Size, entry.info.BlockSize)

		// If all blocks were already received in a previous attempt, just send FILE_DONE.
		if int(startBlock) >= numBlocks && entry.info.Size > 0 {
			digest, err := hashWholeFile(entry.path)
			if err != nil {
				fail(err)
				return
			}
			ctrlMu.Lock()
			err = proto.WriteControl(ctrl, proto.MsgFileDone, proto.FileDone{
				FileID: entry.info.FileID,
				Blake3: digest,
			})
			ctrlMu.Unlock()
			if err != nil {
				fail(err)
				return
			}
			continue
		}

		wg.Add(1)
		sem <- struct{}{}
		go func(e localFileEntry, sb uint32) {
			defer wg.Done()
			defer func() { <-sem }()

			digest, err := te.sendOneFileStream(connCtx, conn, tidBytes, e, sb, func(delta int64) {
				done := totalDone.Add(delta)
				now := time.Now().UnixMilli()
				prev := lastEmitUnix.Load()
				if now-prev >= 120 || done >= totalSize {
					if lastEmitUnix.CompareAndSwap(prev, now) {
						te.emit("transfer_progress", map[string]any{
							"transfer_id": tidHex,
							"direction":   "send",
							"peer_name":   peerHello.DeviceName,
							"file_name":   displayName,
							"file_count":  len(entries),
							"bytes_done":  done,
							"total_bytes": totalSize,
							"status":      "sending",
							"sas":         sasStr,
						})
					}
				}
			})
			if err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				errMu.Unlock()
				return
			}

			ctrlMu.Lock()
			err = proto.WriteControl(ctrl, proto.MsgFileDone, proto.FileDone{
				FileID: e.info.FileID,
				Blake3: digest,
			})
			ctrlMu.Unlock()
			if err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				errMu.Unlock()
			}
		}(entry, startBlock)
	}

	wg.Wait()
	if firstErr != nil {
		fail(firstErr)
		return
	}

	if err := <-ctrlDone; err != nil {
		fail(err)
		return
	}

	te.recordHistory(tidHex, "send", peerHello.DeviceName, "complete", totalSize, len(entries), time.Now().Unix())
	te.emit("transfer_complete", map[string]any{
		"transfer_id": tidHex,
		"direction":   "send",
		"peer_name":   peerHello.DeviceName,
		"file_name":   displayName,
		"file_count":  len(entries),
		"total_bytes": totalSize,
	})
}

func (te *TransferEngine) sendOneFileStream(
	ctx context.Context,
	conn *quic.Conn,
	tidBytes [16]byte,
	entry localFileEntry,
	startBlock uint32,
	onBytes func(delta int64),
) (string, error) {
	f, err := os.Open(entry.path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	// Compute the whole-file BLAKE3 (needed even on resume).
	hasher := blake3.New()
	offset := int64(startBlock) * int64(entry.info.BlockSize)
	if offset > 0 {
		if _, err := io.CopyN(hasher, f, offset); err != nil {
			return "", err
		}
	}

	stream, err := conn.OpenUniStreamSync(ctx)
	if err != nil {
		return "", err
	}
	if err := proto.WriteFileHeader(stream, tidBytes, entry.info.FileID, startBlock); err != nil {
		return "", err
	}

	// Pipeline disk reads + BLAKE3 hashing concurrently with QUIC stream writes.
	const poolSize = 4
	freeCh := make(chan []byte, poolSize)
	for i := 0; i < poolSize; i++ {
		freeCh <- make([]byte, chunkBytes)
	}
	type chunkMsg struct {
		buf []byte
		n   int
		err error
	}
	dataCh := make(chan chunkMsg, poolSize)

	go func() {
		defer close(dataCh)
		for {
			var b []byte
			select {
			case b = <-freeCh:
			case <-ctx.Done():
				return
			}
			n, readErr := f.Read(b)
			if n > 0 {
				_, _ = hasher.Write(b[:n])
				select {
				case dataCh <- chunkMsg{buf: b, n: n}:
				case <-ctx.Done():
					return
				}
			} else {
				freeCh <- b
			}
			if readErr == io.EOF {
				return
			}
			if readErr != nil {
				select {
				case dataCh <- chunkMsg{err: readErr}:
				case <-ctx.Done():
				}
				return
			}
		}
	}()

	for msg := range dataCh {
		if msg.err != nil {
			return "", msg.err
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if _, err := stream.Write(msg.buf[:msg.n]); err != nil {
			return "", err
		}
		onBytes(int64(msg.n))
		freeCh <- msg.buf
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err := stream.Close(); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func (te *TransferEngine) handleIncomingConn(parent context.Context, conn *quic.Conn) {
	defer conn.CloseWithError(0, "done")

	ctrl, err := conn.AcceptStream(parent)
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
	sasStr := strings.Join(sas[:], " ")

	// 1. Exchange HELLO.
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

	// 2. Read OFFER or PAIR_* message.
	offerEnv, err := proto.ReadControl(ctrl)
	if err != nil {
		return
	}
	if offerEnv.Type == proto.MsgPairQR || offerEnv.Type == proto.MsgPairCode || offerEnv.Type == proto.MsgTrustSync {
		te.mu.Lock()
		ph := te.pairer
		te.mu.Unlock()
		if ph != nil {
			ph.HandleIncomingPair(conn, ctrl, peerHello, offerEnv)
		}
		return
	}
	if offerEnv.Type == proto.MsgText {
		te.handleIncomingText(ctrl, peerHello, peerFP, offerEnv)
		return
	}
	if offerEnv.Type == proto.MsgStripeJoin {
		var join proto.StripeJoin
		if err := cbor.Unmarshal(offerEnv.Payload, &join); err == nil {
			te.handleIncomingStripe(parent, conn, peerFP, join)
		}
		return
	}
	if offerEnv.Type != proto.MsgOffer {
		return
	}
	var offer proto.Offer
	if err := cbor.Unmarshal(offerEnv.Payload, &offer); err != nil || len(offer.Files) == 0 {
		return
	}

	// Enforce pinned-key verification: if this device_id was paired with a
	// different public key fingerprint, block immediately with a warning.
	isMine := false
	if te.store != nil && peerHello.DeviceID != "" {
		if trusted, err := te.store.GetTrustedByDeviceID(peerHello.DeviceID); err == nil && trusted != nil {
			if trusted.Fingerprint != peerFP {
				te.emit("transfer_error", map[string]any{
					"transfer_id": offer.TransferID,
					"direction":   "receive",
					"peer_name":   peerHello.DeviceName,
					"file_name":   proto.SanitizeFilename(offer.Files[0].Name),
					"error":       fmt.Sprintf("BLOCKED: %s's identity key changed (possible MITM)", peerHello.DeviceName),
				})
				_ = proto.WriteControl(ctrl, proto.MsgDecline, proto.Decline{
					TransferID: offer.TransferID,
					Reason:     "key_mismatch",
				})
				return
			}
			isMine = trusted.IsMine
		}
	}

	displayName := proto.SanitizeFilename(offer.Files[0].Name)
	if len(offer.Files) > 1 {
		displayName = fmt.Sprintf("%s (+%d more)", displayName, len(offer.Files)-1)
	}

	txCtx, cancel := context.WithCancel(parent)
	te.registerActive(offer.TransferID, cancel)
	defer func() {
		cancel()
		te.unregisterActive(offer.TransferID)
	}()

	fail := func(err error) {
		te.recordHistory(offer.TransferID, "receive", peerHello.DeviceName, "error", offer.TotalSize, len(offer.Files), time.Now().Unix())
		te.emit("transfer_error", map[string]any{
			"transfer_id": offer.TransferID,
			"direction":   "receive",
			"peer_name":   peerHello.DeviceName,
			"file_name":   displayName,
			"file_count":  len(offer.Files),
			"error":       err.Error(),
		})
	}

	// 3. Auto-accept if this peer is a paired "Mine" device; otherwise prompt the user.
	var accepted bool
	if isMine {
		accepted = true
	} else {
		dec := &pendingDecision{ch: make(chan bool, 1)}
		te.mu.Lock()
		te.pending[offer.TransferID] = dec
		te.mu.Unlock()

		te.emit("transfer_incoming", map[string]any{
			"transfer_id": offer.TransferID,
			"peer_name":   peerHello.DeviceName,
			"peer_type":   peerHello.DeviceType,
			"peer_fp":     peerFP,
			"file_name":   displayName,
			"file_count":  len(offer.Files),
			"file_size":   offer.TotalSize,
			"sas":         sasStr,
		})

		select {
		case accepted = <-dec.ch:
		case <-time.After(2 * time.Minute):
			te.mu.Lock()
			delete(te.pending, offer.TransferID)
			te.mu.Unlock()
			accepted = false
		case <-txCtx.Done():
			return
		}
	}

	if !accepted {
		_ = proto.WriteControl(ctrl, proto.MsgDecline, proto.Decline{
			TransferID: offer.TransferID,
			Reason:     "user",
		})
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

	// Build file map and check SQLite for any partial blocks we can resume from.
	fileByID := make(map[uint32]proto.FileInfo, len(offer.Files))
	fileIDs := make([]uint32, 0, len(offer.Files))
	resumeMap := make(map[uint32][]byte)
	bitmaps := make(map[uint32]*store.Bitmap, len(offer.Files))
	var totalDone atomic.Int64

	for _, f := range offer.Files {
		if f.BlockSize == 0 {
			f.BlockSize = proto.DefaultBlockSize
		}
		fileByID[f.FileID] = f
		fileIDs = append(fileIDs, f.FileID)

		numBlocks := numBlocksForSize(f.Size, f.BlockSize)
		bm := store.NewBitmap(numBlocks)
		if te.store != nil {
			if rec, err := te.store.GetPartial(offer.TransferID, f.FileID); err == nil && rec != nil {
				if rec.TotalBytes == f.Size && rec.FirstBlockHash == f.FirstBlockHash {
					if _, statErr := os.Stat(rec.PartPath); statErr == nil {
						bm = store.BitmapFromBytes(rec.Bitmap)
						resumeMap[f.FileID] = bm.Bytes()
						totalDone.Add(bm.ContiguousPrefixBytes(f.BlockSize, f.Size))
					}
				}
			}
		}
		bitmaps[f.FileID] = bm
	}

	stripes := 0
	var sSess *stripeSession
	if offer.SuperSpeed && len(offer.Files) == 1 && offer.Files[0].Size >= superSpeedMinBytes {
		f0 := offer.Files[0]
		nb := numBlocksForSize(f0.Size, f0.BlockSize)
		if bitmaps[f0.FileID].FirstMissing(nb) == 0 {
			stripes = defaultSuperSpeedStripe
			partPath := partialFilePath(saveDir, offer.TransferID, f0.FileID)
			outFile, openErr := os.OpenFile(partPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o644)
			if openErr != nil {
				fail(openErr)
				return
			}
			sSess = newStripeSession(txCtx, peerFP, f0, outFile, bitmaps[f0.FileID], stripes)
			te.stripeSessions.Store(offer.TransferID, sSess)
			defer func() {
				te.stripeSessions.Delete(offer.TransferID)
				_ = outFile.Close()
			}()
		}
	}

	if err := proto.WriteControl(ctrl, proto.MsgAccept, proto.Accept{
		TransferID: offer.TransferID,
		FileIDs:    fileIDs,
		Resume:     resumeMap,
		Stripes:    stripes,
	}); err != nil {
		fail(err)
		return
	}

	te.recordHistory(offer.TransferID, "receive", peerHello.DeviceName, "receiving", offer.TotalSize, len(offer.Files), 0)

	// Collect FILE_DONE hashes from the control stream.
	doneHashes := make(map[uint32]string)
	doneCh := make(chan proto.FileDone, len(offer.Files))
	ctrlErrCh := make(chan error, 1)
	go func() {
		for {
			m, err := proto.ReadControl(ctrl)
			if err != nil {
				ctrlErrCh <- err
				return
			}
			switch m.Type {
			case proto.MsgFileDone:
				var fd proto.FileDone
				if err := cbor.Unmarshal(m.Payload, &fd); err == nil {
					doneCh <- fd
				}
			case proto.MsgCancel:
				ctrlErrCh <- fmt.Errorf("transfer cancelled")
				return
			}
		}
	}()

	// Accept unidirectional file streams for any files not yet finished.
	streamsNeeded := 0
	for _, f := range offer.Files {
		numBlocks := numBlocksForSize(f.Size, f.BlockSize)
		if f.Size == 0 || bitmaps[f.FileID].FirstMissing(numBlocks) < numBlocks {
			streamsNeeded++
		}
	}

	var ctrlMu sync.Mutex
	var lastEmitUnix atomic.Int64
	var streamWg sync.WaitGroup
	var streamErr error
	var streamErrMu sync.Mutex
	var computedHashes sync.Map

	if sSess != nil {
		sSess.setOnBytes(func(delta int64) {
			done := totalDone.Add(delta)
			now := time.Now().UnixMilli()
			prev := lastEmitUnix.Load()
			if now-prev >= 120 || done >= offer.TotalSize {
				if lastEmitUnix.CompareAndSwap(prev, now) {
					te.emit("transfer_progress", map[string]any{
						"transfer_id": offer.TransferID,
						"direction":   "receive",
						"peer_name":   peerHello.DeviceName,
						"file_name":   displayName,
						"file_count":  len(offer.Files),
						"bytes_done":  done,
						"total_bytes": offer.TotalSize,
						"status":      "receiving",
						"sas":         sasStr,
					})
				}
			}
		})
		sSess.wg.Wait()
		if err := sSess.err(); err != nil {
			fail(err)
			return
		}
		if err := sSess.outFile.Sync(); err != nil {
			fail(err)
			return
		}
		computedHashes.Store(offer.Files[0].FileID, sSess.rootHash())
		_ = sSess.outFile.Close()
	} else {
		for i := 0; i < streamsNeeded; i++ {
			stream, err := conn.AcceptUniStream(txCtx)
			if err != nil {
				fail(err)
				return
			}
			streamWg.Add(1)
			go func(s *quic.ReceiveStream) {
				defer streamWg.Done()
				if err := te.receiveOneFileStream(
					txCtx, s, offer.TransferID, saveDir, fileByID, bitmaps,
					&ctrlMu, ctrl, &computedHashes, func(delta int64) {
						done := totalDone.Add(delta)
						now := time.Now().UnixMilli()
						prev := lastEmitUnix.Load()
						if now-prev >= 120 || done >= offer.TotalSize {
							if lastEmitUnix.CompareAndSwap(prev, now) {
								te.emit("transfer_progress", map[string]any{
									"transfer_id": offer.TransferID,
									"direction":   "receive",
									"peer_name":   peerHello.DeviceName,
									"file_name":   displayName,
									"file_count":  len(offer.Files),
									"bytes_done":  done,
									"total_bytes": offer.TotalSize,
									"status":      "receiving",
									"sas":         sasStr,
								})
							}
						}
					},
				); err != nil {
					streamErrMu.Lock()
					if streamErr == nil {
						streamErr = err
					}
					streamErrMu.Unlock()
				}
			}(stream)
		}

		streamWg.Wait()
		if streamErr != nil {
			fail(streamErr)
			return
		}
	}

	// Wait for all FILE_DONE messages, verify each file's whole-file BLAKE3, and finalize.
	for len(doneHashes) < len(offer.Files) {
		select {
		case fd := <-doneCh:
			doneHashes[fd.FileID] = fd.Blake3
		case err := <-ctrlErrCh:
			fail(err)
			return
		case <-txCtx.Done():
			fail(txCtx.Err())
			return
		}
	}

	var lastSavedPath string
	for _, f := range offer.Files {
		partPath := partialFilePath(saveDir, offer.TransferID, f.FileID)
		var actual string
		if v, ok := computedHashes.Load(f.FileID); ok {
			actual = v.(string)
		} else {
			var err error
			actual, err = hashWholeFile(partPath)
			if err != nil {
				fail(err)
				return
			}
		}
		expected := doneHashes[f.FileID]
		if actual != expected {
			ctrlMu.Lock()
			_ = proto.WriteControl(ctrl, proto.MsgFileFail, proto.FileResult{
				FileID: f.FileID,
				Reason: "blake3 mismatch",
			})
			ctrlMu.Unlock()
			fail(fmt.Errorf("hash mismatch for %s", f.Name))
			return
		}

		rel := f.RelativePath
		if rel == "" {
			rel = f.Name
		}
		safeRel := proto.SanitizeRelativePath(rel)
		finalPath := uniquePath(saveDir, safeRel)
		if err := os.MkdirAll(filepath.Dir(finalPath), 0o755); err != nil {
			fail(err)
			return
		}
		if err := os.Rename(partPath, finalPath); err != nil {
			fail(err)
			return
		}
		lastSavedPath = finalPath
		if te.store != nil {
			_ = te.store.DeletePartial(offer.TransferID, f.FileID)
		}

		ctrlMu.Lock()
		_ = proto.WriteControl(ctrl, proto.MsgFileOK, proto.FileResult{FileID: f.FileID})
		ctrlMu.Unlock()
	}

	te.recordHistory(offer.TransferID, "receive", peerHello.DeviceName, "complete", offer.TotalSize, len(offer.Files), time.Now().Unix())
	te.emit("transfer_complete", map[string]any{
		"transfer_id": offer.TransferID,
		"direction":   "receive",
		"peer_name":   peerHello.DeviceName,
		"file_name":   displayName,
		"file_count":  len(offer.Files),
		"saved_path":  lastSavedPath,
		"total_bytes": offer.TotalSize,
	})

	// Flush control stream and let the sender close the connection once it
	// finishes reading every FILE_OK, avoiding a premature CONNECTION_CLOSE.
	_ = ctrl.Close()
	select {
	case <-ctrlErrCh:
	case <-time.After(2 * time.Second):
	}
}

func (te *TransferEngine) handleIncomingText(ctrl *quic.Stream, peerHello proto.Hello, peerFP string, env proto.Envelope) {
	var tp proto.TextPayload
	if err := cbor.Unmarshal(env.Payload, &tp); err != nil {
		return
	}
	if len(tp.Text) > maxTextBytes {
		_ = proto.WriteControl(ctrl, proto.MsgFileFail, proto.FileResult{Reason: "text too large"})
		return
	}

	isMine := false
	if te.store != nil && peerHello.DeviceID != "" {
		if trusted, err := te.store.GetTrustedByDeviceID(peerHello.DeviceID); err == nil && trusted != nil {
			if trusted.Fingerprint != peerFP {
				_ = proto.WriteControl(ctrl, proto.MsgFileFail, proto.FileResult{Reason: "key mismatch"})
				te.emit("transfer_error", map[string]any{
					"transfer_id": tp.TransferID,
					"direction":   "receive",
					"peer_name":   peerHello.DeviceName,
					"file_name":   "Clipboard text",
					"error":       fmt.Sprintf("BLOCKED: %s's identity key changed", peerHello.DeviceName),
				})
				return
			}
			isMine = trusted.IsMine
		}
	}

	_ = proto.WriteControl(ctrl, proto.MsgFileOK, proto.FileResult{})
	_ = ctrl.Close()

	te.emit("text_received", map[string]any{
		"transfer_id": tp.TransferID,
		"peer_name":   peerHello.DeviceName,
		"text":        tp.Text,
		"is_mine":     isMine,
	})

	// Wait for sender to close after reading FILE_OK so we don't race CONNECTION_CLOSE.
	_, _ = io.ReadAll(ctrl)
}

func (te *TransferEngine) receiveOneFileStream(
	ctx context.Context,
	stream *quic.ReceiveStream,
	transferID string,
	saveDir string,
	fileByID map[uint32]proto.FileInfo,
	bitmaps map[uint32]*store.Bitmap,
	ctrlMu *sync.Mutex,
	ctrl *quic.Stream,
	computedHashes *sync.Map,
	onBytes func(delta int64),
) error {
	ver, _, fileID, startBlock, err := proto.ReadFileHeader(stream)
	if err != nil || ver != 1 {
		return fmt.Errorf("invalid file header: %v", err)
	}
	fInfo, ok := fileByID[fileID]
	if !ok {
		return fmt.Errorf("unknown file ID %d", fileID)
	}
	bm := bitmaps[fileID]
	blockSize := int64(fInfo.BlockSize)
	if blockSize <= 0 {
		blockSize = int64(proto.DefaultBlockSize)
	}

	partPath := partialFilePath(saveDir, transferID, fileID)
	outFile, err := os.OpenFile(partPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer outFile.Close()

	hasher := blake3.New()
	offset := int64(startBlock) * blockSize
	if offset > 0 {
		if _, err := io.CopyN(hasher, outFile, offset); err != nil {
			return err
		}
	}

	currentBlock := startBlock
	var bytesInBlock int64

	persistCh := make(chan uint32, 64)
	var persistWg sync.WaitGroup
	persistWg.Add(1)
	go func() {
		defer persistWg.Done()
		for blkIdx := range persistCh {
			bm.SetBlock(int(blkIdx))
			if te.store != nil {
				_ = te.store.SavePartial(store.PartialRecord{
					TransferID:     transferID,
					FileID:         fileID,
					PartPath:       partPath,
					BlockSize:      uint32(blockSize),
					TotalBytes:     fInfo.Size,
					FirstBlockHash: fInfo.FirstBlockHash,
					Bitmap:         bm.Bytes(),
				})
			}
			ctrlMu.Lock()
			_ = proto.WriteControl(ctrl, proto.MsgBlockAck, proto.BlockAck{
				FileID:     fileID,
				BlockIndex: blkIdx,
			})
			ctrlMu.Unlock()
		}
	}()
	defer func() {
		close(persistCh)
		persistWg.Wait()
	}()

	// Pipeline QUIC stream reads concurrently with disk writes + BLAKE3 hashing.
	const poolSize = 4
	freeCh := make(chan []byte, poolSize)
	for i := 0; i < poolSize; i++ {
		freeCh <- make([]byte, chunkBytes)
	}
	type rxChunk struct {
		buf []byte
		n   int
	}
	rxCh := make(chan rxChunk, poolSize)
	var writeErr error
	var writeWg sync.WaitGroup
	writeWg.Add(1)
	go func() {
		defer writeWg.Done()
		for msg := range rxCh {
			if writeErr == nil {
				chunk := msg.buf[:msg.n]
				if _, err := outFile.Write(chunk); err != nil {
					writeErr = err
				} else {
					_, _ = hasher.Write(chunk)
					onBytes(int64(msg.n))
					bytesInBlock += int64(msg.n)
					for bytesInBlock >= blockSize {
						persistCh <- currentBlock
						currentBlock++
						bytesInBlock -= blockSize
					}
				}
			}
			freeCh <- msg.buf
		}
	}()

	for {
		if ctx.Err() != nil {
			close(rxCh)
			writeWg.Wait()
			return ctx.Err()
		}
		var b []byte
		select {
		case b = <-freeCh:
		case <-ctx.Done():
			close(rxCh)
			writeWg.Wait()
			return ctx.Err()
		}
		n, readErr := stream.Read(b)
		if n > 0 {
			select {
			case rxCh <- rxChunk{buf: b, n: n}:
			case <-ctx.Done():
				close(rxCh)
				writeWg.Wait()
				return ctx.Err()
			}
		} else {
			freeCh <- b
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			close(rxCh)
			writeWg.Wait()
			return readErr
		}
	}
	close(rxCh)
	writeWg.Wait()
	if writeErr != nil {
		return writeErr
	}

	if bytesInBlock > 0 || fInfo.Size == 0 {
		persistCh <- currentBlock
	}
	computedHashes.Store(fileID, hex.EncodeToString(hasher.Sum(nil)))
	return outFile.Sync()
}

func (te *TransferEngine) registerActive(id string, cancel context.CancelFunc) {
	te.mu.Lock()
	te.active[id] = cancel
	te.mu.Unlock()
}

func (te *TransferEngine) unregisterActive(id string) {
	te.mu.Lock()
	delete(te.active, id)
	te.mu.Unlock()
}

func (te *TransferEngine) recordHistory(tid, dir, peer, status string, total int64, count int, finished int64) {
	if te.store == nil {
		return
	}
	_ = te.store.UpsertTransfer(store.TransferRecord{
		TransferID: tid,
		Direction:  dir,
		PeerName:   peer,
		Status:     status,
		TotalBytes: total,
		FileCount:  count,
		StartedAt:  time.Now().Unix(),
		FinishedAt: finished,
	})
}

func (te *TransferEngine) emit(eventType string, payload any) {
	if te.sink != nil {
		te.sink.OnTransferEvent(eventType, payload)
	}
}

// expandPaths turns a mix of file paths and directory paths into a flat list
// with preserved relative paths and first-block BLAKE3 hashes.
func expandPaths(paths []string) ([]localFileEntry, int64, error) {
	var out []localFileEntry
	var total int64
	var nextID uint32 = 1

	for _, raw := range paths {
		info, err := os.Stat(raw)
		if err != nil {
			return nil, 0, fmt.Errorf("stat %s: %w", raw, err)
		}
		if !info.IsDir() {
			fbh, err := hashFirstBlock(raw, int64(proto.DefaultBlockSize))
			if err != nil {
				return nil, 0, err
			}
			out = append(out, localFileEntry{
				path: raw,
				info: proto.FileInfo{
					FileID:         nextID,
					Name:           info.Name(),
					RelativePath:   info.Name(),
					Size:           info.Size(),
					BlockSize:      proto.DefaultBlockSize,
					FirstBlockHash: fbh,
				},
			})
			total += info.Size()
			nextID++
			continue
		}

		parent := filepath.Dir(raw)
		err = filepath.WalkDir(raw, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			fi, err := d.Info()
			if err != nil || !fi.Mode().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(parent, p)
			if err != nil {
				rel = d.Name()
			}
			fbh, err := hashFirstBlock(p, int64(proto.DefaultBlockSize))
			if err != nil {
				return err
			}
			out = append(out, localFileEntry{
				path: p,
				info: proto.FileInfo{
					FileID:         nextID,
					Name:           d.Name(),
					RelativePath:   filepath.ToSlash(rel),
					Size:           fi.Size(),
					BlockSize:      proto.DefaultBlockSize,
					FirstBlockHash: fbh,
				},
			})
			total += fi.Size()
			nextID++
			return nil
		})
		if err != nil {
			return nil, 0, err
		}
	}
	return out, total, nil
}

func hashFirstBlock(path string, blockSize int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := blake3.New()
	if _, err := io.CopyN(h, f, blockSize); err != nil && err != io.EOF {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func hashWholeFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := blake3.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func numBlocksForSize(size int64, blockSize uint32) int {
	if size <= 0 || blockSize == 0 {
		return 1
	}
	return int((size + int64(blockSize) - 1) / int64(blockSize))
}

func partialFilePath(saveDir, transferID string, fileID uint32) string {
	prefix := transferID
	if len(prefix) > 8 {
		prefix = prefix[:8]
	}
	return filepath.Join(saveDir, fmt.Sprintf(".%s_%d.crosharing-partial", prefix, fileID))
}

func newTransferID() ([16]byte, string) {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return b, hex.EncodeToString(b[:])
}

func uniquePath(dir, relPath string) string {
	candidate := filepath.Join(dir, relPath)
	if _, err := os.Stat(candidate); os.IsNotExist(err) {
		return candidate
	}
	subDir := filepath.Dir(candidate)
	base := filepath.Base(candidate)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 1; i < 1000; i++ {
		p := filepath.Join(subDir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return p
		}
	}
	return filepath.Join(subDir, fmt.Sprintf("%d-%s", time.Now().Unix(), base))
}
