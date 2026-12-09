package engine

import (
	"bytes"
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mibatman1/crossharing/core/store"
	"github.com/mibatman1/crossharing/core/transport"
)

func TestSuperSpeedStripedTransfer(t *testing.T) {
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

	engA := NewTransferEngine(Config{DeviceID: "ss-a", DeviceName: "Mac A", DeviceType: "laptop"}, idA, nil, sinkA)
	engA.SetSuperSpeed(true)
	engB := NewTransferEngine(Config{DeviceID: "ss-b", DeviceName: "Mac B", DeviceType: "laptop", SaveDir: saveDir}, idB, stB, sinkB)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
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

	// 17 MiB (> 8 MiB threshold and non-multiple of 4 MiB) to verify partial tail block.
	srcData := make([]byte, 17*1024*1024+123)
	if _, err := rand.Read(srcData); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	srcPath := filepath.Join(t.TempDir(), "superspeed-17mb.bin")
	if err := os.WriteFile(srcPath, srcData, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	tid, err := engA.SendFile(ctx, "127.0.0.1", portB, srcPath)
	if err != nil {
		t.Fatalf("SendFile: %v", err)
	}

	select {
	case <-sinkB.incoming:
	case e := <-sinkA.errCh:
		t.Fatalf("sender error: %+v", e)
	case e := <-sinkB.errCh:
		t.Fatalf("receiver error: %+v", e)
	case <-ctx.Done():
		t.Fatal("timeout waiting for incoming")
	}

	if err := engB.RespondTransfer(tid, true); err != nil {
		t.Fatalf("RespondTransfer: %v", err)
	}

	var doneEv map[string]any
	select {
	case doneEv = <-sinkB.done:
	case e := <-sinkA.errCh:
		t.Fatalf("sender error: %+v", e)
	case e := <-sinkB.errCh:
		t.Fatalf("receiver error: %+v", e)
	case <-ctx.Done():
		t.Fatal("timeout waiting for done")
	}

	savedPath, _ := doneEv["saved_path"].(string)
	got, err := os.ReadFile(savedPath)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", savedPath, err)
	}
	if !bytes.Equal(got, srcData) {
		t.Fatalf("super speed received bytes mismatch (got %d, want %d)", len(got), len(srcData))
	}
}
