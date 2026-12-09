package engine

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/mibatman1/crossharing/core/proto"
	"github.com/mibatman1/crossharing/core/store"
	"github.com/mibatman1/crossharing/core/transport"
	"github.com/quic-go/quic-go"
	"github.com/zeebo/blake3"
)

type stripeSession struct {
	ctx         context.Context
	peerFP      string
	fileInfo    proto.FileInfo
	outFile     *os.File
	bm          *store.Bitmap
	blockHashes [][32]byte
	wg          sync.WaitGroup

	mu       sync.Mutex
	onBytes  func(int64)
	firstErr error
}

func newStripeSession(
	ctx context.Context,
	peerFP string,
	fInfo proto.FileInfo,
	outFile *os.File,
	bm *store.Bitmap,
	stripes int,
) *stripeSession {
	bs := fInfo.BlockSize
	if bs == 0 {
		bs = proto.DefaultBlockSize
	}
	nb := numBlocksForSize(fInfo.Size, bs)
	s := &stripeSession{
		ctx:         ctx,
		peerFP:      peerFP,
		fileInfo:    fInfo,
		outFile:     outFile,
		bm:          bm,
		blockHashes: make([][32]byte, nb),
	}
	s.wg.Add(stripes)
	return s
}

// rootHash returns the BLAKE3 hash over all per-block BLAKE3 digests (zero disk re-read).
func (s *stripeSession) rootHash() string {
	h := blake3.New()
	for i := range s.blockHashes {
		_, _ = h.Write(s.blockHashes[i][:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (s *stripeSession) setOnBytes(fn func(int64)) {
	s.mu.Lock()
	s.onBytes = fn
	s.mu.Unlock()
}

func (s *stripeSession) emitBytes(delta int64) {
	s.mu.Lock()
	fn := s.onBytes
	s.mu.Unlock()
	if fn != nil {
		fn(delta)
	}
}

func (s *stripeSession) fail(err error) {
	if err == nil {
		return
	}
	s.mu.Lock()
	if s.firstErr == nil {
		s.firstErr = err
	}
	s.mu.Unlock()
}

func (s *stripeSession) err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.firstErr
}

// sendFileStriped sends a large file across `stripes` parallel QUIC connections
// using 4 MiB block striping and hashes each block inline in RAM (zero extra disk read).
func (te *TransferEngine) sendFileStriped(
	ctx context.Context,
	addr string,
	peerFP string,
	transferID string,
	entry localFileEntry,
	stripes int,
	onBytes func(int64),
) (string, error) {
	blockSize := int64(entry.info.BlockSize)
	if blockSize <= 0 {
		blockSize = int64(proto.DefaultBlockSize)
	}
	numBlocks := uint32(numBlocksForSize(entry.info.Size, uint32(blockSize)))
	blockHashes := make([][32]byte, numBlocks)

	var wg sync.WaitGroup
	var errMu sync.Mutex
	var firstErr error
	recordErr := func(err error) {
		if err == nil {
			return
		}
		errMu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		errMu.Unlock()
	}

	for sIdx := 0; sIdx < stripes; sIdx++ {
		wg.Add(1)
		go func(stripeIndex uint32) {
			defer wg.Done()

			sConn, err := quic.DialAddr(ctx, addr, te.identity.ClientTLSConfig(nil), transport.DefaultQUICConfig())
			if err != nil {
				recordErr(err)
				return
			}
			defer sConn.CloseWithError(0, "stripe done")

			gotFP, err := transport.PeerFingerprint(sConn)
			if err != nil || gotFP != peerFP {
				recordErr(errors.New("stripe peer fingerprint mismatch"))
				return
			}

			ctrl, err := sConn.OpenStreamSync(ctx)
			if err != nil {
				recordErr(err)
				return
			}
			te.mu.Lock()
			devName := te.cfg.DeviceName
			te.mu.Unlock()
			if err := proto.WriteControl(ctrl, proto.MsgHello, proto.Hello{
				ProtocolVersion: proto.ProtocolVersion,
				DeviceID:        te.cfg.DeviceID,
				DeviceName:      devName,
				DeviceType:      te.cfg.DeviceType,
			}); err != nil {
				recordErr(err)
				return
			}
			if _, err := proto.ReadControl(ctrl); err != nil {
				recordErr(err)
				return
			}
			if err := proto.WriteControl(ctrl, proto.MsgStripeJoin, proto.StripeJoin{
				TransferID:   transferID,
				FileID:       entry.info.FileID,
				StripeIndex:  stripeIndex,
				TotalStripes: uint32(stripes),
			}); err != nil {
				recordErr(err)
				return
			}

			stream, err := sConn.OpenUniStreamSync(ctx)
			if err != nil {
				recordErr(err)
				return
			}

			f, err := os.Open(entry.path)
			if err != nil {
				recordErr(err)
				return
			}
			defer f.Close()

			buf := make([]byte, blockSize)
			for b := stripeIndex; b < numBlocks; b += uint32(stripes) {
				if ctx.Err() != nil {
					recordErr(ctx.Err())
					return
				}
				off := int64(b) * blockSize
				want := blockSize
				if rem := entry.info.Size - off; rem < want {
					want = rem
				}
				n, readErr := f.ReadAt(buf[:want], off)
				if readErr != nil && readErr != io.EOF {
					recordErr(readErr)
					return
				}
				if n > 0 {
					blockHashes[b] = blake3.Sum256(buf[:n])
					if err := proto.WriteStripeBlockHeader(stream, b, uint32(n)); err != nil {
						recordErr(err)
						return
					}
					if _, err := stream.Write(buf[:n]); err != nil {
						recordErr(err)
						return
					}
					onBytes(int64(n))
				}
			}
			if err := stream.Close(); err != nil {
				recordErr(err)
				return
			}
			// Wait for receiver to finish reading before closing connection.
			<-sConn.Context().Done()
		}(uint32(sIdx))
	}

	wg.Wait()
	if firstErr != nil {
		return "", firstErr
	}
	h := blake3.New()
	for i := range blockHashes {
		_, _ = h.Write(blockHashes[i][:])
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (te *TransferEngine) handleIncomingStripe(
	parent context.Context,
	conn *quic.Conn,
	peerFP string,
	join proto.StripeJoin,
) {
	raw, ok := te.stripeSessions.Load(join.TransferID)
	if !ok {
		return
	}
	sess := raw.(*stripeSession)
	defer sess.wg.Done()

	if sess.peerFP != peerFP {
		sess.fail(fmt.Errorf("stripe peer fingerprint mismatch"))
		return
	}

	stream, err := conn.AcceptUniStream(sess.ctx)
	if err != nil {
		sess.fail(err)
		return
	}

	blockSize := int64(sess.fileInfo.BlockSize)
	if blockSize <= 0 {
		blockSize = int64(proto.DefaultBlockSize)
	}
	buf := make([]byte, blockSize)

	for {
		if sess.ctx.Err() != nil {
			sess.fail(sess.ctx.Err())
			return
		}
		blkIdx, dataLen, err := proto.ReadStripeBlockHeader(stream)
		if err == io.EOF {
			return
		}
		if err != nil {
			sess.fail(err)
			return
		}
		if int64(dataLen) > blockSize || dataLen == 0 {
			sess.fail(fmt.Errorf("invalid stripe block length %d", dataLen))
			return
		}
		if _, err := io.ReadFull(stream, buf[:dataLen]); err != nil {
			sess.fail(err)
			return
		}
		if int(blkIdx) >= len(sess.blockHashes) {
			sess.fail(fmt.Errorf("invalid stripe block index %d", blkIdx))
			return
		}
		sess.blockHashes[blkIdx] = blake3.Sum256(buf[:dataLen])
		off := int64(blkIdx) * blockSize
		if _, err := sess.outFile.WriteAt(buf[:dataLen], off); err != nil {
			sess.fail(err)
			return
		}
		sess.emitBytes(int64(dataLen))
	}
}
