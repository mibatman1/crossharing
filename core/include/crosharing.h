#ifndef CROSHARING_H
#define CROSHARING_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

// Callback invoked asynchronously from Go goroutines with a heap-allocated
// JSON event string. The receiver MUST free the pointer with cs_free() after
// reading it (required for Dart's NativeCallable.listener, which runs async).
typedef void (*cs_event_cb)(const char* event_json);

// Initializes (or re-initializes) the CroSharing core. Safe to call multiple
// times (e.g. on Flutter hot restart). Returns 0 on success, non-zero on error.
int32_t cs_init(const char* config_json);

// Registers the asynchronous event callback. Pass NULL to clear.
void cs_set_event_callback(cs_event_cb cb);

// Synchronous JSON-RPC style call into the Go core.
// Caller must free the returned string using cs_free().
char* cs_call(const char* request_json);

// Frees a C string allocated by Go (returned by cs_call or passed to cs_event_cb).
void cs_free(char* ptr);

// Shuts down the core cleanly. Safe to call multiple times.
void cs_shutdown(void);

#ifdef __cplusplus
}
#endif

#endif // CROSHARING_H
