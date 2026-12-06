package engine

import (
	"bytes"
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/mibatman1/crossharing/core/proto"
	"github.com/mibatman1/crossharing/core/store"
	"github.com/mibatman1/crossharing/core/transport"
)

type testSink struct {
	mu       sync.Mutex
	incoming chan map[string]any
	progress chan map[string]any
	done     chan map[string]any
	text     chan map[string]any
	errCh    chan map[string]any
}

func newTestSink() *testSink {
	return &testSink{
		incoming: make(chan map[string]any, 8),
		progress: make(chan map[string]any, 64),
		done:     make(chan map[string]any, 8),
		text:     make(chan map[string]any, 8),
		errCh:    make(chan map[string]any, 8),
	}
}

func (s *testSink) OnTransferEvent(eventType string, payload any) {
	m, _ := payload.(map[string]any)
	switch eventType {
	case "transfer_incoming":
		s.incoming <- m
	case "transfer_progress":
		select {
		case s.progress <- m:
		default:
		}
	case "transfer_complete":
		s.done <- m
	case "text_received":
		s.text <- m
	case "transfer_error":
		s.errCh <- m
	}
}

func TestSingleFileTransferE2EE(t *testing.T) {
	idA, _ := transport.NewIdentity()
	idB, _ := transport.NewIdentity()
	stB, err := store.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer stB.Close()

	saveDir := t.TempDir()
	sinkA := newTestSink()
	sinkB := newTestSink()

	engA := NewTransferEngine(Config{DeviceID: "a", DeviceName: "Mac A", DeviceType: "laptop"}, idA, nil, sinkA)
	engB := NewTransferEngine(Config{DeviceID: "b", DeviceName: "iPhone B", DeviceType: "phone", SaveDir: saveDir}, idB, stB, sinkB)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := engA.Start(ctx, 0); err != nil {
		t.Fatalf("Start A: %v", err)
	}
	defer engA.Stop()

	portB, err := engB.Start(ctx, 0)
	if err != nil {
		t.Fatalf("Start B: %v", err)
	}
	defer engB.Stop()

	srcData := make([]byte, 2*1024*1024)
	if _, err := rand.Read(srcData); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	srcPath := filepath.Join(t.TempDir(), "sample.bin")
	if err := os.WriteFile(srcPath, srcData, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	tid, err := engA.SendFile(ctx, "127.0.0.1", portB, srcPath)
	if err != nil {
		t.Fatalf("SendFile: %v", err)
	}

	var inc map[string]any
	select {
	case inc = <-sinkB.incoming:
	case e := <-sinkA.errCh:
		t.Fatalf("sender error before incoming: %+v", e)
	case e := <-sinkB.errCh:
		t.Fatalf("receiver error before incoming: %+v", e)
	case <-ctx.Done():
		t.Fatalf("timed out waiting for incoming prompt")
	}

	if inc["transfer_id"] != tid || inc["file_name"] != "sample.bin" {
		t.Fatalf("unexpected incoming event: %+v", inc)
	}
	if err := engB.RespondTransfer(tid, true); err != nil {
		t.Fatalf("RespondTransfer: %v", err)
	}

	for i := 0; i < 2; i++ {
		select {
		case <-sinkA.done:
		case <-sinkB.done:
		case e := <-sinkA.errCh:
			t.Fatalf("sender error: %+v", e)
		case e := <-sinkB.errCh:
			t.Fatalf("receiver error: %+v", e)
		case <-ctx.Done():
			t.Fatalf("timed out waiting for transfer completion")
		}
	}

	gotData, err := os.ReadFile(filepath.Join(saveDir, "sample.bin"))
	if err != nil {
		t.Fatalf("ReadFile received: %v", err)
	}
	if !bytes.Equal(gotData, srcData) {
		t.Fatalf("received file bytes do not match source")
	}
}

func TestFolderAndResumeTransfer(t *testing.T) {
	idA, _ := transport.NewIdentity()
	idB, _ := transport.NewIdentity()
	stB, err := store.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer stB.Close()

	saveDir := t.TempDir()
	sinkA := newTestSink()
	sinkB := newTestSink()

	engA := NewTransferEngine(Config{DeviceID: "a", DeviceName: "Mac A", DeviceType: "laptop"}, idA, nil, sinkA)
	engB := NewTransferEngine(Config{DeviceID: "b", DeviceName: "Win B", DeviceType: "desktop", SaveDir: saveDir}, idB, stB, sinkB)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	portB, err := engB.Start(ctx, 0)
	if err != nil {
		t.Fatalf("Start B: %v", err)
	}
	defer engB.Stop()

	// Build a folder tree: Album/note.txt + Album/nested/big.bin (6 MiB = 2 blocks).
	rootDir := filepath.Join(t.TempDir(), "Album")
	if err := os.MkdirAll(filepath.Join(rootDir, "nested"), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	noteBytes := []byte("hello folder transfer")
	if err := os.WriteFile(filepath.Join(rootDir, "note.txt"), noteBytes, 0o600); err != nil {
		t.Fatalf("WriteFile note: %v", err)
	}
	bigBytes := make([]byte, 6*1024*1024)
	if _, err := rand.Read(bigBytes); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	bigPath := filepath.Join(rootDir, "nested", "big.bin")
	if err := os.WriteFile(bigPath, bigBytes, 0o600); err != nil {
		t.Fatalf("WriteFile big: %v", err)
	}

	// Simulate an interrupted transfer where block 0 (4 MiB) of big.bin (fileID 1)
	// was already written to the partial file and recorded in SQLite.
	_, tidHex := newTransferID()
	entries, _, err := expandPaths([]string{rootDir})
	if err != nil {
		t.Fatalf("expandPaths: %v", err)
	}
	var bigEntry localFileEntry
	for _, e := range entries {
		if e.info.Name == "big.bin" {
			bigEntry = e
		}
	}
	partPath := partialFilePath(saveDir, tidHex, bigEntry.info.FileID)
	if err := os.WriteFile(partPath, bigBytes[:proto.DefaultBlockSize], 0o644); err != nil {
		t.Fatalf("WriteFile partial: %v", err)
	}
	bm := store.NewBitmap(2)
	bm.SetBlock(0)
	if err := stB.SavePartial(store.PartialRecord{
		TransferID:     tidHex,
		FileID:         bigEntry.info.FileID,
		PartPath:       partPath,
		BlockSize:      proto.DefaultBlockSize,
		TotalBytes:     bigEntry.info.Size,
		FirstBlockHash: bigEntry.info.FirstBlockHash,
		Bitmap:         bm.Bytes(),
	}); err != nil {
		t.Fatalf("SavePartial: %v", err)
	}

	// Now resume with the same transfer_id!
	if _, err := engA.SendItems(ctx, "127.0.0.1", portB, []string{rootDir}, tidHex); err != nil {
		t.Fatalf("SendItems resume: %v", err)
	}

	inc := <-sinkB.incoming
	if inc["file_count"] != 2 {
		t.Fatalf("expected 2 files in folder offer, got %+v", inc)
	}
	if err := engB.RespondTransfer(tidHex, true); err != nil {
		t.Fatalf("RespondTransfer: %v", err)
	}

	for i := 0; i < 2; i++ {
		select {
		case <-sinkA.done:
		case <-sinkB.done:
		case e := <-sinkA.errCh:
			t.Fatalf("sender error: %+v", e)
		case e := <-sinkB.errCh:
			t.Fatalf("receiver error: %+v", e)
		case <-ctx.Done():
			t.Fatalf("timed out waiting for resumed folder transfer")
		}
	}

	gotNote, err := os.ReadFile(filepath.Join(saveDir, "Album", "note.txt"))
	if err != nil || !bytes.Equal(gotNote, noteBytes) {
		t.Fatalf("note.txt mismatch: err=%v", err)
	}
	gotBig, err := os.ReadFile(filepath.Join(saveDir, "Album", "nested", "big.bin"))
	if err != nil || !bytes.Equal(gotBig, bigBytes) {
		t.Fatalf("big.bin mismatch after resume: err=%v len=%d", err, len(gotBig))
	}
}

func TestMineAutoAcceptAndKeyMismatchBlock(t *testing.T) {
	idA, _ := transport.NewIdentity()
	idB, _ := transport.NewIdentity()
	stB, _ := store.OpenSQLite(":memory:")
	defer stB.Close()

	saveDir := t.TempDir()
	sinkA := newTestSink()
	sinkB := newTestSink()

	engA := NewTransferEngine(Config{DeviceID: "dev-a", DeviceName: "Mac A", DeviceType: "laptop"}, idA, nil, sinkA)
	engB := NewTransferEngine(Config{DeviceID: "dev-b", DeviceName: "iPhone B", DeviceType: "phone", SaveDir: saveDir}, idB, stB, sinkB)

	// Mark dev-a as "Mine" on B -> transfers should auto-accept without incoming prompt.
	if err := stB.SaveTrustedDevice(store.TrustedDevice{
		DeviceID:    "dev-a",
		Name:        "Mac A",
		Type:        "laptop",
		Fingerprint: idA.Fingerprint,
		IsMine:      true,
	}); err != nil {
		t.Fatalf("SaveTrustedDevice: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	portB, err := engB.Start(ctx, 0)
	if err != nil {
		t.Fatalf("Start B: %v", err)
	}
	defer engB.Stop()

	srcPath := filepath.Join(t.TempDir(), "auto.txt")
	_ = os.WriteFile(srcPath, []byte("auto accepted"), 0o600)

	if _, err := engA.SendFile(ctx, "127.0.0.1", portB, srcPath); err != nil {
		t.Fatalf("SendFile: %v", err)
	}

	for i := 0; i < 2; i++ {
		select {
		case <-sinkA.done:
		case <-sinkB.done:
		case inc := <-sinkB.incoming:
			t.Fatalf("expected Mine device to auto-accept without incoming prompt, got %+v", inc)
		case e := <-sinkA.errCh:
			t.Fatalf("sender error: %+v", e)
		case e := <-sinkB.errCh:
			t.Fatalf("receiver error: %+v", e)
		case <-ctx.Done():
			t.Fatalf("timeout waiting for auto-accept transfer")
		}
	}

	// Now simulate an attacker with device_id "dev-a" but a different identity key!
	idAttacker, _ := transport.NewIdentity()
	engAttacker := NewTransferEngine(Config{DeviceID: "dev-a", DeviceName: "Fake Mac A", DeviceType: "laptop"}, idAttacker, nil, sinkA)
	if _, err := engAttacker.SendFile(ctx, "127.0.0.1", portB, srcPath); err != nil {
		t.Fatalf("SendFile attacker: %v", err)
	}

	select {
	case e := <-sinkB.errCh:
		if e["error"] == nil {
			t.Fatalf("expected key mismatch error")
		}
	case <-ctx.Done():
		t.Fatalf("expected key mismatch block on B")
	}
}

func TestTextAndClipboardSharing(t *testing.T) {
	idA, _ := transport.NewIdentity()
	idB, _ := transport.NewIdentity()
	stB, _ := store.OpenSQLite(":memory:")
	defer stB.Close()

	sinkA := newTestSink()
	sinkB := newTestSink()
	engA := NewTransferEngine(Config{DeviceID: "a", DeviceName: "Mac A", DeviceType: "laptop"}, idA, nil, sinkA)
	engB := NewTransferEngine(Config{DeviceID: "b", DeviceName: "iPhone B", DeviceType: "phone"}, idB, stB, sinkB)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	portB, err := engB.Start(ctx, 0)
	if err != nil {
		t.Fatalf("Start B: %v", err)
	}
	defer engB.Stop()

	if _, err := engA.SendText(ctx, "127.0.0.1", portB, "https://crosharing.dev"); err != nil {
		t.Fatalf("SendText: %v", err)
	}

	select {
	case msg := <-sinkB.text:
		if msg["text"] != "https://crosharing.dev" || msg["peer_name"] != "Mac A" {
			t.Fatalf("unexpected text_received: %+v", msg)
		}
	case e := <-sinkA.errCh:
		t.Fatalf("sender error: %+v", e)
	case <-ctx.Done():
		t.Fatalf("timed out waiting for text_received")
	}

	<-sinkA.done
}
