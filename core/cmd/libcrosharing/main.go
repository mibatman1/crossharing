package main

/*
#include <stdint.h>
#include <stdlib.h>

typedef void (*cs_event_cb)(const char* event_json);

static inline void call_event_cb(cs_event_cb cb, const char* event_json) {
	if (cb != NULL) {
		cb(event_json);
	}
}
*/
import "C"
import (
	"encoding/json"
	"sync"
	"unsafe"

	"github.com/mibatman1/crossharing/core/internal/core"
)

var (
	engine = core.NewEngine()
	cbMu   sync.RWMutex
	eventCb C.cs_event_cb
)

func init() {
	engine.SetEmitter(func(ev core.Event) {
		cbMu.RLock()
		cb := eventCb
		cbMu.RUnlock()
		if cb == nil {
			return
		}
		b, err := json.Marshal(ev)
		if err != nil {
			return
		}
		// Allocated with C.CString; receiver must call cs_free().
		cStr := C.CString(string(b))
		C.call_event_cb(cb, cStr)
	})
}

//export cs_init
func cs_init(configJSON *C.char) C.int32_t {
	var cfg string
	if configJSON != nil {
		cfg = C.GoString(configJSON)
	}
	if err := engine.Init(cfg); err != nil {
		return -1
	}
	return 0
}

//export cs_set_event_callback
func cs_set_event_callback(cb C.cs_event_cb) {
	cbMu.Lock()
	eventCb = cb
	cbMu.Unlock()
}

//export cs_call
func cs_call(requestJSON *C.char) *C.char {
	var req string
	if requestJSON != nil {
		req = C.GoString(requestJSON)
	}
	resp := engine.Call(req)
	return C.CString(resp)
}

//export cs_free
func cs_free(ptr *C.char) {
	if ptr != nil {
		C.free(unsafe.Pointer(ptr))
	}
}

//export cs_shutdown
func cs_shutdown() {
	engine.Shutdown()
}

func main() {}
