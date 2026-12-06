package core

import (
	"encoding/json"
	"sync"
	"testing"
	"time"
)

func TestInitCallShutdown(t *testing.T) {
	eng := NewEngine()

	// Before init, only version works.
	var uninitResp Response
	if err := json.Unmarshal([]byte(eng.Call(`{"method":"ping"}`)), &uninitResp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if uninitResp.OK {
		t.Fatalf("expected ping before init to fail")
	}

	var mu sync.Mutex
	var events []Event
	eng.SetEmitter(func(ev Event) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	})

	// Init is idempotent (safe for Flutter hot restart).
	if err := eng.Init(`{"device_name":"Mac Test"}`); err != nil {
		t.Fatalf("first init: %v", err)
	}
	if err := eng.Init(`{"device_name":"Mac Test 2"}`); err != nil {
		t.Fatalf("second init: %v", err)
	}

	var pingResp Response
	if err := json.Unmarshal([]byte(eng.Call(`{"method":"ping"}`)), &pingResp); err != nil {
		t.Fatalf("unmarshal ping: %v", err)
	}
	if !pingResp.OK {
		t.Fatalf("expected ping OK, got error: %s", pingResp.Error)
	}

	if err := json.Unmarshal([]byte(eng.Call(`{"method":"emit_test_event","params":{"n":42}}`)), &pingResp); err != nil {
		t.Fatalf("unmarshal emit: %v", err)
	}
	if !pingResp.OK {
		t.Fatalf("expected emit OK")
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		count := len(events)
		mu.Unlock()
		if count >= 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(events) < 3 {
		t.Fatalf("expected >= 3 events (2 core_ready + 1 test_event), got %d", len(events))
	}

	eng.Shutdown()
}
