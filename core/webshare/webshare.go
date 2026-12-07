// Package webshare runs a temporary local HTTP server so anyone on the same
// Wi-Fi can download or upload files in a browser without installing CroSharing.
// Note: local HTTP is NOT end-to-end encrypted; the UI labels this clearly.
package webshare

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mibatman1/crossharing/core/proto"
)

const (
	PreferredPort = 47772
	DefaultTTL    = 30 * time.Minute
)

// Mode controls whether browsers download shared files or upload into SaveDir.
type Mode string

const (
	ModeDownload Mode = "download"
	ModeUpload   Mode = "upload"
)

// EventSink receives notifications when browser share starts, stops, or receives a file.
type EventSink interface {
	OnWebShareEvent(eventType string, payload any)
}

// SharedFile describes one file exposed for browser download.
type SharedFile struct {
	Index int
	Name  string
	Size  int64
	Path  string
}

// Status summarizes the currently running browser share session.
type Status struct {
	Active    bool   `json:"active"`
	URL       string `json:"url"`
	Mode      Mode   `json:"mode"`
	Port      int    `json:"port"`
	ExpiresAt int64  `json:"expires_at"`
	HasPIN    bool   `json:"has_pin"`
	Downloads int64  `json:"downloads"`
}

// Server manages a single active temporary HTTP share session.
type Server struct {
	sink EventSink

	mu        sync.Mutex
	active    bool
	mode      Mode
	token     string
	pin       string
	url       string
	port      int
	expiresAt time.Time
	saveDir   string
	files     []SharedFile
	downloads atomic.Int64
	httpSrv   *http.Server
	timer     *time.Timer
}

// NewServer creates a webshare Server.
func NewServer(sink EventSink) *Server {
	return &Server{sink: sink}
}

// Start begins a download or upload session bound to lanIP (for the displayed URL).
func (s *Server) Start(lanIP string, mode Mode, paths []string, saveDir, pin string) (Status, error) {
	s.Stop()

	if mode == "" {
		mode = ModeDownload
	}
	var shared []SharedFile
	if mode == ModeDownload {
		if len(paths) == 0 {
			return Status{}, fmt.Errorf("pick at least one file to share")
		}
		for i, p := range paths {
			info, err := os.Stat(p)
			if err != nil {
				return Status{}, fmt.Errorf("stat %s: %w", p, err)
			}
			if info.IsDir() {
				return Status{}, fmt.Errorf("browser link supports files (not folders yet): %s", info.Name())
			}
			shared = append(shared, SharedFile{
				Index: i,
				Name:  info.Name(),
				Size:  info.Size(),
				Path:  p,
			})
		}
	}

	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", PreferredPort))
	if err != nil {
		ln, err = net.Listen("tcp", ":0")
		if err != nil {
			return Status{}, fmt.Errorf("listen http: %w", err)
		}
	}
	port := ln.Addr().(*net.TCPAddr).Port

	var tokBytes [16]byte
	_, _ = rand.Read(tokBytes[:])
	token := hex.EncodeToString(tokBytes[:])

	if lanIP == "" {
		lanIP = "127.0.0.1"
	}
	prefix := "s"
	if mode == ModeUpload {
		prefix = "r"
	}
	shareURL := fmt.Sprintf("http://%s:%d/%s/%s/", lanIP, port, prefix, token)
	exp := time.Now().Add(DefaultTTL)

	srv := &http.Server{
		Handler:           s.routes(prefix, token),
		ReadHeaderTimeout: 10 * time.Second,
	}

	s.mu.Lock()
	s.active = true
	s.mode = mode
	s.token = token
	s.pin = strings.TrimSpace(pin)
	s.url = shareURL
	s.port = port
	s.expiresAt = exp
	s.saveDir = saveDir
	s.files = shared
	s.downloads.Store(0)
	s.httpSrv = srv
	s.timer = time.AfterFunc(DefaultTTL, s.Stop)
	s.mu.Unlock()

	go func() {
		_ = srv.Serve(ln)
	}()

	st := s.Status()
	if s.sink != nil {
		s.sink.OnWebShareEvent("browser_share_started", st)
	}
	return st, nil
}

// Stop shuts down the active HTTP share session if running.
func (s *Server) Stop() {
	s.mu.Lock()
	wasActive := s.active
	srv := s.httpSrv
	timer := s.timer
	s.active = false
	s.httpSrv = nil
	s.timer = nil
	s.files = nil
	s.mu.Unlock()

	if timer != nil {
		timer.Stop()
	}
	if srv != nil {
		_ = srv.Close()
	}
	if wasActive && s.sink != nil {
		s.sink.OnWebShareEvent("browser_share_stopped", map[string]any{"stopped": true})
	}
}

// Status returns the current session status.
func (s *Server) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Status{
		Active:    s.active,
		URL:       s.url,
		Mode:      s.mode,
		Port:      s.port,
		ExpiresAt: s.expiresAt.Unix(),
		HasPIN:    s.pin != "",
		Downloads: s.downloads.Load(),
	}
}

func (s *Server) routes(prefix, token string) http.Handler {
	base := fmt.Sprintf("/%s/%s", prefix, token)
	mux := http.NewServeMux()
	mux.HandleFunc(base+"/", func(w http.ResponseWriter, r *http.Request) {
		if !s.checkPIN(w, r, base+"/") {
			return
		}
		if s.mode == ModeUpload {
			s.handleUploadPage(w, r, base+"/")
			return
		}
		s.handleDownloadPage(w, r, base)
	})
	mux.HandleFunc(base+"/file/", func(w http.ResponseWriter, r *http.Request) {
		if !s.checkPIN(w, r, base+"/") {
			return
		}
		idxStr := strings.TrimPrefix(r.URL.Path, base+"/file/")
		idx, err := strconv.Atoi(strings.Split(idxStr, "/")[0])
		if err != nil {
			http.NotFound(w, r)
			return
		}
		s.mu.Lock()
		var target *SharedFile
		if idx >= 0 && idx < len(s.files) {
			f := s.files[idx]
			target = &f
		}
		s.mu.Unlock()
		if target == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", proto.SanitizeFilename(target.Name)))
		s.downloads.Add(1)
		http.ServeFile(w, r, target.Path)
	})
	return mux
}

func (s *Server) checkPIN(w http.ResponseWriter, r *http.Request, base string) bool {
	s.mu.Lock()
	pin := s.pin
	token := s.token
	s.mu.Unlock()
	if pin == "" {
		return true
	}

	// Check cookie first.
	if c, err := r.Cookie("cs_pin"); err == nil {
		if subtle.ConstantTimeCompare([]byte(c.Value), []byte(token+":"+pin)) == 1 {
			return true
		}
	}

	// Check submitted PIN form or query param.
	entered := r.URL.Query().Get("pin")
	if r.Method == http.MethodPost && r.FormValue("pin") != "" {
		entered = r.FormValue("pin")
	}
	if entered != "" && subtle.ConstantTimeCompare([]byte(entered), []byte(pin)) == 1 {
		http.SetCookie(w, &http.Cookie{
			Name:     "cs_pin",
			Value:    token + ":" + pin,
			Path:     base,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
		})
		if r.Method == http.MethodPost && r.FormValue("pin") != "" {
			http.Redirect(w, r, base, http.StatusSeeOther)
			return false
		}
		return true
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	_ = pinPageTmpl.Execute(w, map[string]any{"Wrong": entered != ""})
	return false
}

func (s *Server) handleDownloadPage(w http.ResponseWriter, _ *http.Request, base string) {
	s.mu.Lock()
	files := append([]SharedFile(nil), s.files...)
	s.mu.Unlock()

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = downloadPageTmpl.Execute(w, map[string]any{
		"Base":  base,
		"Files": files,
	})
}

func (s *Server) handleUploadPage(w http.ResponseWriter, r *http.Request, base string) {
	if r.Method == http.MethodPost {
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			http.Error(w, "upload failed: "+err.Error(), http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		saveDir := s.saveDir
		s.mu.Unlock()
		if saveDir == "" {
			saveDir = os.TempDir()
		}
		_ = os.MkdirAll(saveDir, 0o755)

		var saved []string
		for _, fh := range r.MultipartForm.File["files"] {
			src, err := fh.Open()
			if err != nil {
				continue
			}
			safeName := proto.SanitizeFilename(fh.Filename)
			destPath := filepath.Join(saveDir, safeName)
			dst, err := os.Create(destPath)
			if err != nil {
				_ = src.Close()
				continue
			}
			n, _ := io.Copy(dst, src)
			_ = dst.Close()
			_ = src.Close()
			saved = append(saved, safeName)
			s.downloads.Add(1)
			if s.sink != nil {
				s.sink.OnWebShareEvent("transfer_complete", map[string]any{
					"transfer_id": fmt.Sprintf("web-%d", time.Now().UnixNano()),
					"direction":   "receive",
					"peer_name":   "Browser upload",
					"file_name":   safeName,
					"saved_path":  destPath,
					"total_bytes": n,
				})
			}
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = uploadPageTmpl.Execute(w, map[string]any{"Uploaded": saved})
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = uploadPageTmpl.Execute(w, map[string]any{"Base": base})
}

var pinPageTmpl = template.Must(template.New("pin").Parse(`<!doctype html>
<html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>CroSharing PIN</title>
<style>body{font-family:system-ui,sans-serif;max-width:420px;margin:60px auto;padding:20px;background:#f8fafc;color:#0f172a}
.card{background:#fff;border:1px solid #e2e8f0;border-radius:12px;padding:24px}
input,button{width:100%;padding:10px;border-radius:8px;margin-top:10px;box-sizing:border-box}
input{border:1px solid #cbd5e1}button{background:#4f46e5;color:#fff;border:0;font-weight:600}</style></head>
<body><div class="card"><h2>Enter PIN</h2>
<p style="color:#64748b;font-size:13px">Local Wi-Fi HTTP share (not E2E encrypted).</p>
{{if .Wrong}}<p style="color:#dc2626">Incorrect PIN.</p>{{end}}
<form method="post"><input name="pin" type="password" placeholder="PIN" autofocus><button type="submit">Continue</button></form>
</div></body></html>`))

var downloadPageTmpl = template.Must(template.New("dl").Parse(`<!doctype html>
<html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>CroSharing</title>
<style>body{font-family:system-ui,sans-serif;max-width:560px;margin:40px auto;padding:20px;background:#f8fafc;color:#0f172a}
.card{background:#fff;border:1px solid #e2e8f0;border-radius:12px;padding:20px}
.warn{background:#fef3c7;border:1px solid #fcd34d;color:#92400e;padding:10px 12px;border-radius:8px;font-size:13px;margin-bottom:16px}
.row{display:flex;justify-content:space-between;align-items:center;padding:12px 0;border-top:1px solid #e2e8f0}
a.btn{background:#4f46e5;color:#fff;text-decoration:none;padding:8px 14px;border-radius:8px;font-size:13px;font-weight:600}</style></head>
<body><div class="card"><h2>CroSharing</h2>
<div class="warn">Local Wi-Fi HTTP link (not end-to-end encrypted).</div>
{{range .Files}}
<div class="row"><div><strong>{{.Name}}</strong><div style="font-size:12px;color:#64748b">{{.Size}} bytes</div></div>
<a class="btn" href="{{$.Base}}/file/{{.Index}}">Download</a></div>
{{end}}
</div></body></html>`))

var uploadPageTmpl = template.Must(template.New("ul").Parse(`<!doctype html>
<html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>Send to CroSharing</title>
<style>body{font-family:system-ui,sans-serif;max-width:560px;margin:40px auto;padding:20px;background:#f8fafc;color:#0f172a}
.card{background:#fff;border:1px solid #e2e8f0;border-radius:12px;padding:20px}
.warn{background:#fef3c7;border:1px solid #fcd34d;color:#92400e;padding:10px 12px;border-radius:8px;font-size:13px;margin-bottom:16px}
button{background:#4f46e5;color:#fff;border:0;padding:10px 16px;border-radius:8px;font-weight:600;margin-top:12px}</style></head>
<body><div class="card"><h2>Send files to CroSharing</h2>
<div class="warn">Local Wi-Fi HTTP upload (not end-to-end encrypted).</div>
{{if .Uploaded}}<p style="color:#059669;font-weight:600">Sent: {{range .Uploaded}}{{.}} {{end}}</p>{{end}}
<form method="post" enctype="multipart/form-data"><input type="file" name="files" multiple required><br><button type="submit">Upload</button></form>
</div></body></html>`))
