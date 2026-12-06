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

	"github.com/mibatman1/crossharing/core/transport"
)

type testSink struct {
	mu       sync.Mutex
	incoming chan map[string]any
	done     chan map[string]any
	errCh    chan map[string]any
}

func newTestSink() *testSink {
	return &testSink{
		incoming: make(chan map[string]any, 4),
		done:     make(chan map[string]any, 4),
		errCh:    make(chan map[string]any, 4),
	}
}

func (s *testSink) OnTransferEvent(eventType string, payload any) {
	m, _ := payload.(map[string]any)
	switch eventType {
	case "transfer_incoming":
		s.incoming <- m
	case "transfer_complete":
		s.done <- m
	case "transfer_error":
		s.errCh <- m
	}
}

func TestSingleFileTransferE2EE(t *testing.T) {
	idA, err := transport.NewIdentity()
	if err != nil {
		t.Fatalf("NewIdentity A: %v", err)
	}
	idB, err := transport.NewIdentity()
	if err != nil {
		t.Fatalf("NewIdentity B: %v", err)
	}

	saveDir := t.TempDir()
	sinkA := newTestSink()
	sinkB := newTestSink()

	engA := NewTransferEngine(Config{DeviceID: "a", DeviceName: "Mac A", DeviceType: "laptop"}, idA, sinkA)
	engB := NewTransferEngine(Config{DeviceID: "b", DeviceName: "iPhone B", DeviceType: "phone", SaveDir: saveDir}, idB, sinkB)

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

	// Create a 2 MiB random file to send.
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

	// Receiver gets incoming prompt with matching SAS, then accepts.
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

	// Wait for both sides to complete without errors.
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
