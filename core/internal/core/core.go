package core

import (
	"encoding/json"
	"fmt"
	"runtime"
	"sync"
)

// Version is the semantic version of the CroSharing core.
const Version = "0.1.0-f0"

// Config holds initialization parameters passed from the host app.
type Config struct {
	DataDir    string `json:"data_dir"`
	DeviceName string `json:"device_name"`
}

// Request represents a JSON-RPC style call to cs_call.
type Request struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

// Response represents a JSON-RPC style response from cs_call.
type Response struct {
	OK     bool   `json:"ok"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Event represents an asynchronous event emitted to the host app.
type Event struct {
	Type    string `json:"type"`
	Payload any    `json:"payload,omitempty"`
}

// Engine is the top-level Go core controller.
type Engine struct {
	mu      sync.RWMutex
	inited  bool
	config  Config
	emitFn  func(Event)
}

// NewEngine creates a new Engine instance.
func NewEngine() *Engine {
	return &Engine{}
}

// SetEmitter sets the callback used to send events to the host app.
func (e *Engine) SetEmitter(fn func(Event)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.emitFn = fn
}

// Init initializes or re-initializes the engine idempotently.
func (e *Engine) Init(configJSON string) error {
	var cfg Config
	if configJSON != "" {
		if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
			return fmt.Errorf("invalid config JSON: %w", err)
		}
	}
	if cfg.DeviceName == "" {
		cfg.DeviceName = "CroSharing Device"
	}

	e.mu.Lock()
	e.config = cfg
	e.inited = true
	emit := e.emitFn
	e.mu.Unlock()

	if emit != nil {
		emit(Event{
			Type: "core_ready",
			Payload: map[string]any{
				"version":     Version,
				"device_name": cfg.DeviceName,
				"go_os":       runtime.GOOS,
				"go_arch":     runtime.GOARCH,
			},
		})
	}
	return nil
}

// Shutdown cleanly stops the engine.
func (e *Engine) Shutdown() {
	e.mu.Lock()
	e.inited = false
	e.mu.Unlock()
}

// Call dispatches a JSON request and returns a JSON response.
func (e *Engine) Call(requestJSON string) string {
	var req Request
	if err := json.Unmarshal([]byte(requestJSON), &req); err != nil {
		return marshalResp(Response{OK: false, Error: fmt.Sprintf("invalid request JSON: %v", err)})
	}

	e.mu.RLock()
	inited := e.inited
	cfg := e.config
	emit := e.emitFn
	e.mu.RUnlock()

	if !inited && req.Method != "version" {
		return marshalResp(Response{OK: false, Error: "core not initialized"})
	}

	switch req.Method {
	case "version":
		return marshalResp(Response{
			OK: true,
			Result: map[string]any{
				"version": Version,
				"go":      runtime.Version(),
				"os":      runtime.GOOS,
				"arch":    runtime.GOARCH,
			},
		})
	case "ping":
		return marshalResp(Response{
			OK: true,
			Result: map[string]any{
				"pong":        true,
				"device_name": cfg.DeviceName,
				"data_dir":    cfg.DataDir,
			},
		})
	case "emit_test_event":
		var p map[string]any
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		if p == nil {
			p = map[string]any{"message": "hello from Go"}
		}
		if emit != nil {
			go emit(Event{Type: "test_event", Payload: p})
		}
		return marshalResp(Response{OK: true, Result: map[string]any{"emitted": emit != nil}})
	default:
		return marshalResp(Response{OK: false, Error: fmt.Sprintf("unknown method: %s", req.Method)})
	}
}

func marshalResp(r Response) string {
	b, err := json.Marshal(r)
	if err != nil {
		return `{"ok":false,"error":"marshal error"}`
	}
	return string(b)
}
