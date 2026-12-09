// Package wormhole implements Phase 2 opt-in internet transfers using
// Magic Wormhole (wormhole-william) over public or configured relays.
package wormhole

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/mibatman1/crossharing/core/proto"
	ww "github.com/psanford/wormhole-william/wormhole"
)

const crosharingAppID = "com.crosharing/wormhole/v1"

// SessionSnapshot is a JSON-safe view of a wormhole transfer session.
type SessionSnapshot struct {
	ID         string `json:"session_id"`
	Direction  string `json:"direction"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Code       string `json:"code"`
	State      string `json:"state"`
	BytesDone  int64  `json:"bytes_done"`
	TotalBytes int64  `json:"total_bytes"`
	SavedPath  string `json:"saved_path,omitempty"`
	Text       string `json:"text,omitempty"`
	Error      string `json:"error,omitempty"`
}

type sessionEntry struct {
	snap   SessionSnapshot
	cancel context.CancelFunc
}

// Service manages opt-in internet send/receive sessions via Magic Wormhole.
type Service struct {
	mu                  sync.Mutex
	enabled             bool
	saveDir             string
	rendezvousURL       string
	transitRelayAddress string
	emit                func(event string, payload any)
	sessions            map[string]*sessionEntry
}

// NewService creates a disabled-by-default wormhole service.
func NewService(saveDir string, emit func(event string, payload any)) *Service {
	if emit == nil {
		emit = func(string, any) {}
	}
	return &Service{
		saveDir:  saveDir,
		emit:     emit,
		sessions: make(map[string]*sessionEntry),
	}
}

// SetEndpoints overrides the rendezvous WebSocket URL and transit relay
// address (useful for testing or custom self-hosted relays).
func (s *Service) SetEndpoints(rendezvousURL, transitRelayAddress string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rendezvousURL = strings.TrimSpace(rendezvousURL)
	s.transitRelayAddress = strings.TrimSpace(transitRelayAddress)
}

// SetEnabled toggles opt-in internet mode.
func (s *Service) SetEnabled(enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enabled = enabled
}

// SetSaveDir updates where received wormhole files and folders are saved.
func (s *Service) SetSaveDir(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saveDir = dir
}

func (s *Service) currentSaveDir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveDir
}

// IsEnabled returns whether opt-in internet mode is currently enabled.
func (s *Service) IsEnabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enabled
}

func (s *Service) newClient() *ww.Client {
	s.mu.Lock()
	rv := s.rendezvousURL
	tr := s.transitRelayAddress
	s.mu.Unlock()
	return &ww.Client{
		AppID:               crosharingAppID,
		RendezvousURL:       rv,
		TransitRelayAddress: tr,
	}
}

// Send starts an outgoing wormhole transfer for either text or local paths.
// It returns once the wormhole code has been allocated by the rendezvous server.
func (s *Service) Send(paths []string, text string) (SessionSnapshot, error) {
	if !s.IsEnabled() {
		return SessionSnapshot{}, errors.New("internet mode is disabled; enable it in Settings first")
	}
	trimmedText := strings.TrimSpace(text)
	if trimmedText == "" && len(paths) == 0 {
		return SessionSnapshot{}, errors.New("provide either paths or text to send")
	}

	ctx, cancel := context.WithCancel(context.Background())
	id := newSessionID()
	client := s.newClient()

	progressOpt := ww.WithProgress(func(sent, total int64) {
		s.updateProgress(id, sent, total)
	})

	var (
		code     string
		resultCh chan ww.SendResult
		err      error
		kind     string
		name     string
		cleanup  func()
	)

	if trimmedText != "" {
		kind = "text"
		name = "Text message"
		code, resultCh, err = client.SendText(ctx, trimmedText, progressOpt)
	} else if len(paths) == 1 {
		info, statErr := os.Stat(paths[0])
		if statErr != nil {
			cancel()
			return SessionSnapshot{}, statErr
		}
		if info.IsDir() {
			kind = "dir"
			name = filepath.Base(paths[0])
			entries, buildErr := collectDirectoryEntries(paths[0], "")
			if buildErr != nil {
				cancel()
				return SessionSnapshot{}, buildErr
			}
			code, resultCh, err = client.SendDirectory(ctx, name, entries, progressOpt)
		} else {
			kind = "file"
			name = filepath.Base(paths[0])
			f, openErr := os.Open(paths[0])
			if openErr != nil {
				cancel()
				return SessionSnapshot{}, openErr
			}
			cleanup = func() { _ = f.Close() }
			code, resultCh, err = client.SendFile(ctx, name, f, progressOpt)
		}
	} else {
		kind = "dir"
		name = "CroSharing-Bundle"
		entries, buildErr := collectMultiPathEntries(paths)
		if buildErr != nil {
			cancel()
			return SessionSnapshot{}, buildErr
		}
		code, resultCh, err = client.SendDirectory(ctx, name, entries, progressOpt)
	}

	if err != nil {
		if cleanup != nil {
			cleanup()
		}
		cancel()
		return SessionSnapshot{}, err
	}

	snap := SessionSnapshot{
		ID:        id,
		Direction: "send",
		Kind:      kind,
		Name:      name,
		Code:      code,
		State:     "waiting",
	}
	s.mu.Lock()
	s.sessions[id] = &sessionEntry{snap: snap, cancel: cancel}
	s.mu.Unlock()

	s.emit("wormhole_code", snap)

	go func() {
		defer func() {
			if cleanup != nil {
				cleanup()
			}
			cancel()
		}()
		res := <-resultCh
		if res.Error != nil {
			s.finishError(id, res.Error)
			return
		}
		if !res.OK {
			s.finishError(id, errors.New("wormhole transfer was not confirmed by receiver"))
			return
		}
		s.finishDone(id, "", "")
	}()

	return snap, nil
}

// Receive connects to a peer using the given wormhole code and saves the
// incoming file/directory to saveDir or emits the received text.
func (s *Service) Receive(code string) (SessionSnapshot, error) {
	if !s.IsEnabled() {
		return SessionSnapshot{}, errors.New("internet mode is disabled; enable it in Settings first")
	}
	cleanCode := strings.TrimSpace(code)
	if cleanCode == "" {
		return SessionSnapshot{}, errors.New("wormhole code is required")
	}

	ctx, cancel := context.WithCancel(context.Background())
	id := newSessionID()
	snap := SessionSnapshot{
		ID:        id,
		Direction: "receive",
		Code:      cleanCode,
		State:     "waiting",
	}
	s.mu.Lock()
	s.sessions[id] = &sessionEntry{snap: snap, cancel: cancel}
	s.mu.Unlock()

	go s.runReceive(ctx, cancel, id, cleanCode)
	return snap, nil
}

func (s *Service) runReceive(ctx context.Context, cancel context.CancelFunc, id, code string) {
	defer cancel()
	client := s.newClient()
	msg, err := client.Receive(ctx, code)
	if err != nil {
		s.finishError(id, err)
		return
	}

	s.mu.Lock()
	if entry, ok := s.sessions[id]; ok {
		entry.snap.Name = msg.Name
		entry.snap.TotalBytes = msg.TransferBytes64
		entry.snap.State = "transferring"
		switch msg.Type {
		case ww.TransferText:
			entry.snap.Kind = "text"
		case ww.TransferDirectory:
			entry.snap.Kind = "dir"
		default:
			entry.snap.Kind = "file"
		}
	}
	s.mu.Unlock()

	switch msg.Type {
	case ww.TransferText:
		data, readErr := io.ReadAll(io.LimitReader(msg, 1<<20+1))
		if readErr != nil {
			s.finishError(id, readErr)
			return
		}
		if len(data) > 1<<20 {
			s.finishError(id, errors.New("received text exceeds 1 MiB limit"))
			return
		}
		text := string(data)
		s.finishDone(id, "", text)
		s.emit("wormhole_text", map[string]any{
			"session_id": id,
			"code":       code,
			"text":       text,
		})

	case ww.TransferFile:
		savedPath, saveErr := s.saveIncomingFile(id, msg)
		if saveErr != nil {
			s.finishError(id, saveErr)
			return
		}
		s.finishDone(id, savedPath, "")

	case ww.TransferDirectory:
		savedPath, saveErr := s.saveIncomingDirectory(id, msg)
		if saveErr != nil {
			s.finishError(id, saveErr)
			return
		}
		s.finishDone(id, savedPath, "")

	default:
		s.finishError(id, fmt.Errorf("unsupported wormhole transfer type: %v", msg.Type))
	}
}

func (s *Service) saveIncomingFile(id string, msg *ww.IncomingMessage) (string, error) {
	saveDir := s.currentSaveDir()
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		return "", err
	}
	safeName := proto.SanitizeFilename(msg.Name)
	if safeName == "" {
		safeName = "received-file"
	}
	dest := uniquePath(filepath.Join(saveDir, filepath.Base(safeName)))
	out, err := os.Create(dest)
	if err != nil {
		return "", err
	}
	defer out.Close()

	var copied int64
	buf := make([]byte, 64*1024)
	for {
		n, readErr := msg.Read(buf)
		if n > 0 {
			if _, writeErr := out.Write(buf[:n]); writeErr != nil {
				return "", writeErr
			}
			copied += int64(n)
			s.updateProgress(id, copied, msg.TransferBytes64)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", readErr
		}
	}
	return dest, nil
}

func (s *Service) saveIncomingDirectory(id string, msg *ww.IncomingMessage) (string, error) {
	saveDir := s.currentSaveDir()
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		return "", err
	}
	tmpZip, err := os.CreateTemp(saveDir, ".crosharing-wh-*.zip")
	if err != nil {
		return "", err
	}
	tmpPath := tmpZip.Name()
	defer os.Remove(tmpPath)

	var copied int64
	buf := make([]byte, 64*1024)
	for {
		n, readErr := msg.Read(buf)
		if n > 0 {
			if _, writeErr := tmpZip.Write(buf[:n]); writeErr != nil {
				_ = tmpZip.Close()
				return "", writeErr
			}
			copied += int64(n)
			s.updateProgress(id, copied, msg.TransferBytes64)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = tmpZip.Close()
			return "", readErr
		}
	}
	if err := tmpZip.Close(); err != nil {
		return "", err
	}

	safeDirName := proto.SanitizeFilename(msg.Name)
	if safeDirName == "" {
		safeDirName = "received-folder"
	}
	destRoot := uniquePath(filepath.Join(saveDir, filepath.Base(safeDirName)))
	if err := os.MkdirAll(destRoot, 0o755); err != nil {
		return "", err
	}

	zr, err := zip.OpenReader(tmpPath)
	if err != nil {
		return "", err
	}
	defer zr.Close()

	cleanRoot := filepath.Clean(destRoot) + string(os.PathSeparator)
	for _, f := range zr.File {
		rel := filepath.Clean(f.Name)
		if rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			return "", fmt.Errorf("unsafe zip entry path: %q", f.Name)
		}
		target := filepath.Join(destRoot, rel)
		if !strings.HasPrefix(target, cleanRoot) {
			return "", fmt.Errorf("zip slip detected: %q", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return "", err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		out, err := os.Create(target)
		if err != nil {
			_ = rc.Close()
			return "", err
		}
		_, copyErr := io.Copy(out, rc)
		_ = out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return "", copyErr
		}
	}
	return destRoot, nil
}

// Cancel aborts an active wormhole session.
func (s *Service) Cancel(sessionID string) error {
	s.mu.Lock()
	entry, ok := s.sessions[sessionID]
	if ok && (entry.snap.State == "waiting" || entry.snap.State == "transferring") {
		entry.snap.State = "cancelled"
		entry.cancel()
	}
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("unknown wormhole session %q", sessionID)
	}
	return nil
}

// Status returns whether internet mode is enabled and all recorded sessions.
func (s *Service) Status() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := make([]SessionSnapshot, 0, len(s.sessions))
	for _, entry := range s.sessions {
		list = append(list, entry.snap)
	}
	return map[string]any{
		"enabled":  s.enabled,
		"sessions": list,
	}
}

func (s *Service) updateProgress(id string, done, total int64) {
	s.mu.Lock()
	entry, ok := s.sessions[id]
	if !ok {
		s.mu.Unlock()
		return
	}
	entry.snap.State = "transferring"
	entry.snap.BytesDone = done
	if total > 0 {
		entry.snap.TotalBytes = total
	}
	snap := entry.snap
	s.mu.Unlock()
	s.emit("wormhole_progress", snap)
}

func (s *Service) finishDone(id, savedPath, text string) {
	s.mu.Lock()
	entry, ok := s.sessions[id]
	if !ok {
		s.mu.Unlock()
		return
	}
	entry.snap.State = "done"
	if savedPath != "" {
		entry.snap.SavedPath = savedPath
	}
	if text != "" {
		entry.snap.Text = text
	}
	if entry.snap.TotalBytes > 0 {
		entry.snap.BytesDone = entry.snap.TotalBytes
	}
	snap := entry.snap
	s.mu.Unlock()
	s.emit("wormhole_done", snap)
}

func (s *Service) finishError(id string, err error) {
	s.mu.Lock()
	entry, ok := s.sessions[id]
	if !ok {
		s.mu.Unlock()
		return
	}
	if entry.snap.State != "cancelled" {
		entry.snap.State = "error"
		entry.snap.Error = err.Error()
	}
	snap := entry.snap
	s.mu.Unlock()
	s.emit("wormhole_error", snap)
}

func collectMultiPathEntries(paths []string) ([]ww.DirectoryEntry, error) {
	var entries []ww.DirectoryEntry
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		base := filepath.Base(p)
		if info.IsDir() {
			sub, err := collectDirectoryEntries(p, base)
			if err != nil {
				return nil, err
			}
			entries = append(entries, sub...)
		} else {
			filePath := p
			mode := info.Mode()
			entries = append(entries, ww.DirectoryEntry{
				Path: base,
				Mode: mode,
				Reader: func() (io.ReadCloser, error) {
					return os.Open(filePath)
				},
			})
		}
	}
	return entries, nil
}

func collectDirectoryEntries(root, prefix string) ([]ww.DirectoryEntry, error) {
	var entries []ww.DirectoryEntry
	err := filepath.Walk(root, func(p string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if prefix != "" {
			relSlash = prefix + "/" + relSlash
		}
		filePath := p
		mode := info.Mode()
		entries = append(entries, ww.DirectoryEntry{
			Path: relSlash,
			Mode: mode,
			Reader: func() (io.ReadCloser, error) {
				return os.Open(filePath)
			},
		})
		return nil
	})
	return entries, err
}

func uniquePath(candidate string) string {
	if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
		return candidate
	}
	ext := filepath.Ext(candidate)
	stem := strings.TrimSuffix(candidate, ext)
	for i := 1; i < 1000; i++ {
		next := fmt.Sprintf("%s (%d)%s", stem, i, ext)
		if _, err := os.Stat(next); errors.Is(err, os.ErrNotExist) {
			return next
		}
	}
	return candidate
}

func newSessionID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "wh-" + hex.EncodeToString(b[:])
}
