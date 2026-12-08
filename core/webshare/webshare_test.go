package webshare

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBrowserDownloadWithPINAndUpload(t *testing.T) {
	srv := NewServer(nil)
	defer srv.Stop()

	srcPath := filepath.Join(t.TempDir(), "hello.txt")
	if err := os.WriteFile(srcPath, []byte("browser link payload"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	st, err := srv.Start("127.0.0.1", ModeDownload, []string{srcPath}, "", "1234")
	if err != nil {
		t.Fatalf("Start download: %v", err)
	}
	if !st.Active || !st.HasPIN {
		t.Fatalf("unexpected status: %+v", st)
	}

	// Unauthenticated request should return 401.
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Get(st.URL + "file/0")
	if err != nil {
		t.Fatalf("GET without PIN: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without PIN, got %d", resp.StatusCode)
	}

	// Request with ?pin=1234 returns the exact file bytes.
	resp, err = client.Get(st.URL + "file/0?pin=1234")
	if err != nil {
		t.Fatalf("GET with PIN: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "browser link payload" {
		t.Fatalf("unexpected download: status=%d body=%q", resp.StatusCode, string(body))
	}

	// Switch to upload mode and post a file.
	saveDir := t.TempDir()
	upSt, err := srv.Start("127.0.0.1", ModeUpload, nil, saveDir, "")
	if err != nil {
		t.Fatalf("Start upload: %v", err)
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("files", "../../evil.txt")
	_, _ = fw.Write([]byte("uploaded via browser"))
	_ = mw.Close()

	upResp, err := client.Post(upSt.URL, mw.FormDataContentType(), &buf)
	if err != nil {
		t.Fatalf("POST upload: %v", err)
	}
	_ = upResp.Body.Close()
	if upResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on upload, got %d", upResp.StatusCode)
	}

	got, err := os.ReadFile(filepath.Join(saveDir, "evil.txt"))
	if err != nil || !strings.Contains(string(got), "uploaded via browser") {
		t.Fatalf("uploaded file mismatch: err=%v got=%q", err, string(got))
	}
}
