package proto

import (
	"bytes"
	"testing"

	"github.com/fxamacker/cbor/v2"
)

func TestControlRoundtripAndFileHeader(t *testing.T) {
	var buf bytes.Buffer
	offer := Offer{
		TransferID: "00112233445566778899aabbccddeeff",
		Kind:       "files",
		Files:      []FileInfo{{FileID: 1, Name: "photo.jpg", Size: 12345}},
		TotalSize:  12345,
	}
	if err := WriteControl(&buf, MsgOffer, offer); err != nil {
		t.Fatalf("WriteControl: %v", err)
	}
	env, err := ReadControl(&buf)
	if err != nil {
		t.Fatalf("ReadControl: %v", err)
	}
	if env.Type != MsgOffer {
		t.Fatalf("expected OFFER, got %s", env.Type)
	}
	var got Offer
	if err := cbor.Unmarshal(env.Payload, &got); err != nil {
		t.Fatalf("unmarshal offer: %v", err)
	}
	if got.TotalSize != 12345 || len(got.Files) != 1 || got.Files[0].Name != "photo.jpg" {
		t.Fatalf("unexpected offer: %+v", got)
	}

	var hdrBuf bytes.Buffer
	tid := [16]byte{1, 2, 3, 4}
	if err := WriteFileHeader(&hdrBuf, tid, 7, 3); err != nil {
		t.Fatalf("WriteFileHeader: %v", err)
	}
	ver, gotTid, fid, blk, err := ReadFileHeader(&hdrBuf)
	if err != nil {
		t.Fatalf("ReadFileHeader: %v", err)
	}
	if ver != 1 || gotTid != tid || fid != 7 || blk != 3 {
		t.Fatalf("unexpected header: v=%d fid=%d blk=%d", ver, fid, blk)
	}
}

func TestSanitizeFilename(t *testing.T) {
	cases := map[string]string{
		"../../etc/passwd": "passwd",
		`C:\Windows\CON`:   "_CON",
		"hello\x00world":   "hello_world",
		"..":               "file",
		"report (1).pdf":   "report (1).pdf",
	}
	for in, want := range cases {
		if got := SanitizeFilename(in); got != want {
			t.Errorf("SanitizeFilename(%q) = %q, want %q", in, got, want)
		}
	}

	relCases := map[string]string{
		"../../etc/passwd":         "etc/passwd",
		`C:\Photos\2026\CON.jpg`:   "Photos/2026/_CON.jpg",
		"folder/../sub/report.pdf": "folder/sub/report.pdf",
		"":                         "file",
	}
	for in, want := range relCases {
		if got := SanitizeRelativePath(in); got != want {
			t.Errorf("SanitizeRelativePath(%q) = %q, want %q", in, got, want)
		}
	}
}
