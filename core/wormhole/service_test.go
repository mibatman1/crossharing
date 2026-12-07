package wormhole

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOptInGateAndDirectoryCollection(t *testing.T) {
	dir := t.TempDir()
	svc := NewService(dir, nil)

	if svc.IsEnabled() {
		t.Fatal("expected internet mode to be disabled by default")
	}

	if _, err := svc.Send(nil, "hello"); err == nil {
		t.Fatal("expected Send to fail when internet mode is disabled")
	}
	if _, err := svc.Receive("7-guitar-sunset"); err == nil {
		t.Fatal("expected Receive to fail when internet mode is disabled")
	}

	svc.SetEnabled(true)
	if !svc.IsEnabled() {
		t.Fatal("expected internet mode to be enabled after SetEnabled(true)")
	}

	if _, err := svc.Send(nil, ""); err == nil {
		t.Fatal("expected Send with empty payload to fail")
	}
	if _, err := svc.Receive("   "); err == nil {
		t.Fatal("expected Receive with blank code to fail")
	}

	status := svc.Status()
	if enabled, ok := status["enabled"].(bool); !ok || !enabled {
		t.Fatalf("expected Status().enabled=true, got %#v", status)
	}

	// Verify directory collection builds relative slash-separated entries.
	sub := filepath.Join(dir, "bundle", "nested")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	sample := filepath.Join(sub, "hello.txt")
	if err := os.WriteFile(sample, []byte("world"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := collectDirectoryEntries(filepath.Join(dir, "bundle"), "")
	if err != nil {
		t.Fatalf("collectDirectoryEntries failed: %v", err)
	}
	if len(entries) != 1 || entries[0].Path != "nested/hello.txt" {
		t.Fatalf("unexpected entries: %+v", entries)
	}
}
