package core

import (
	"encoding/json"
	"path/filepath"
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

	var resp Response
	if err := json.Unmarshal([]byte(eng.Call(`{"method":"get_local_ips"}`)), &resp); err != nil {
		t.Fatalf("unmarshal ips: %v", err)
	}
	if !resp.OK {
		t.Fatalf("expected get_local_ips OK, got: %s", resp.Error)
	}

	// Visibility validation + manual peer event.
	if err := json.Unmarshal([]byte(eng.Call(`{"method":"set_visibility","params":{"visibility":"bad"}}`)), &resp); err != nil {
		t.Fatalf("unmarshal vis: %v", err)
	}
	if resp.OK {
		t.Fatalf("expected invalid visibility to fail")
	}

	if err := json.Unmarshal([]byte(eng.Call(`{"method":"add_manual_peer","params":{"ip":"192.168.1.99","port":47771,"name":"Test PC"}}`)), &resp); err != nil {
		t.Fatalf("unmarshal manual peer: %v", err)
	}
	if !resp.OK {
		t.Fatalf("expected manual peer OK, got: %s", resp.Error)
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		hasPeer := false
		for _, ev := range events {
			if ev.Type == "peer_found" {
				hasPeer = true
			}
		}
		mu.Unlock()
		if hasPeer {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	mu.Lock()
	found := false
	for _, ev := range events {
		if ev.Type == "peer_found" {
			found = true
		}
	}
	mu.Unlock()
	if !found {
		t.Fatalf("expected peer_found event from add_manual_peer")
	}

	// Custom device name & save directory persistence.
	if err := json.Unmarshal([]byte(eng.Call(`{"method":"set_device_name","params":{"device_name":"Studio Mac"}}`)), &resp); err != nil {
		t.Fatalf("unmarshal set_device_name: %v", err)
	}
	if !resp.OK {
		t.Fatalf("expected set_device_name OK, got: %s", resp.Error)
	}
	customDir := filepath.Join(t.TempDir(), "custom-recv")
	saveReq, _ := json.Marshal(map[string]any{"method": "set_save_dir", "params": map[string]any{"save_dir": customDir}})
	if err := json.Unmarshal([]byte(eng.Call(string(saveReq))), &resp); err != nil {
		t.Fatalf("unmarshal set_save_dir: %v", err)
	}
	if !resp.OK {
		t.Fatalf("expected set_save_dir OK, got: %s", resp.Error)
	}

	eng.Shutdown()
}
