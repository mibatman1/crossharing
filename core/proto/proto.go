// Package proto defines the wire messages and binary framing for crosharing/1.
// Everything here is plain data and framing so Go and future Rust cores match.
package proto

import (
	"encoding/binary"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/fxamacker/cbor/v2"
)

const (
	// ALPN identifies the CroSharing protocol during the TLS 1.3 handshake.
	ALPN = "crosharing/1"
	// ProtocolVersion is exchanged in HELLO so incompatible peers get a clear error.
	ProtocolVersion = "1.0.0"
	// MaxControlMessageBytes caps control frames at 4 MiB to stop memory abuse.
	MaxControlMessageBytes = 4 << 20
	// FileHeaderSize is 1B version + 16B transferId + 4B fileId + 4B startBlock.
	FileHeaderSize = 25
	// DefaultBlockSize is 4 MiB, the unit used for resume bitmaps and acks.
	DefaultBlockSize uint32 = 4 << 20
)

// Control message types sent on stream 0.
const (
	MsgHello    = "HELLO"
	MsgOffer    = "OFFER"
	MsgText     = "TEXT"
	MsgAccept   = "ACCEPT"
	MsgDecline  = "DECLINE"
	MsgBlockAck = "BLOCK_ACK"
	MsgFileDone = "FILE_DONE"
	MsgFileOK   = "FILE_OK"
	MsgFileFail = "FILE_FAIL"
	MsgCancel   = "CANCEL"
	MsgPairQR   = "PAIR_QR"
	MsgPairCode = "PAIR_CODE"
	MsgPairMsg   = "PAIR_MSG"
	MsgPairDone   = "PAIR_DONE"
	MsgPairFail   = "PAIR_FAIL"
	MsgTrustSync  = "TRUST_SYNC"
	MsgStripeJoin = "STRIPE_JOIN"
)

// Envelope wraps every CBOR control message on stream 0.
type Envelope struct {
	Type    string          `cbor:"t"`
	Payload cbor.RawMessage `cbor:"p,omitempty"`
}

// Hello introduces the peer's protocol version and friendly name.
type Hello struct {
	ProtocolVersion string `cbor:"v"`
	DeviceID        string `cbor:"id"`
	DeviceName      string `cbor:"name"`
	DeviceType      string `cbor:"type"`
}

// FileInfo describes one file inside an OFFER.
type FileInfo struct {
	FileID         uint32 `cbor:"fid"`
	Name           string `cbor:"name"`
	RelativePath   string `cbor:"rel,omitempty"` // e.g. "Photos/2026/img.jpg"
	Size           int64  `cbor:"size"`
	BlockSize      uint32 `cbor:"bs,omitempty"`
	FirstBlockHash string `cbor:"fbh,omitempty"` // BLAKE3 of block 0 for resume matching
}

// Offer asks the receiver whether they want to accept the listed files.
type Offer struct {
	TransferID string     `cbor:"tid"`
	Kind       string     `cbor:"kind"` // "files" | "text"
	Files      []FileInfo `cbor:"files"`
	TotalSize  int64      `cbor:"total"`
	SuperSpeed bool       `cbor:"ss,omitempty"`
}

// TextPayload carries clipboard/text content (up to 1 MB) over the control stream.
type TextPayload struct {
	TransferID string `cbor:"tid"`
	Text       string `cbor:"text"`
}

// Accept confirms which file IDs the receiver wants and any already-saved block bitmaps.
type Accept struct {
	TransferID string            `cbor:"tid"`
	FileIDs    []uint32          `cbor:"fids"`
	Resume     map[uint32][]byte `cbor:"resume,omitempty"`
	Stripes    int               `cbor:"st,omitempty"`
}

// StripeJoin attaches a secondary QUIC connection to an active Super Speed transfer.
type StripeJoin struct {
	TransferID   string `cbor:"tid"`
	FileID       uint32 `cbor:"fid"`
	StripeIndex  uint32 `cbor:"si"`
	TotalStripes uint32 `cbor:"ts"`
}

// Decline rejects an incoming offer.
type Decline struct {
	TransferID string `cbor:"tid"`
	Reason     string `cbor:"reason"`
}

// BlockAck tells the sender that one 4 MiB block was written safely to disk.
type BlockAck struct {
	FileID     uint32 `cbor:"fid"`
	BlockIndex uint32 `cbor:"blk"`
}

// FileDone carries the sender's whole-file BLAKE3 hex digest.
type FileDone struct {
	FileID uint32 `cbor:"fid"`
	Blake3 string `cbor:"blake3"`
}

// FileResult reports whether the receiver's hash check succeeded or failed.
type FileResult struct {
	FileID uint32 `cbor:"fid"`
	Reason string `cbor:"reason,omitempty"`
}

// TransferControl carries a CANCEL signal for a transfer.
type TransferControl struct {
	TransferID string `cbor:"tid"`
}

// PairQR asks the remote peer to complete QR-based mutual pinning.
type PairQR struct {
	IsMine bool `cbor:"mine"`
}

// PairCodeStart kicks off a SPAKE2 6-digit code pairing exchange.
type PairCodeStart struct {
	MsgA []byte `cbor:"msg"`
}

// PairCodeMsg carries the responder's SPAKE2 message and HMAC confirmation tag.
type PairCodeMsg struct {
	MsgB []byte `cbor:"msg,omitempty"`
	Tag  []byte `cbor:"tag"`
}

// PairResult reports whether pairing succeeded or failed.
type PairResult struct {
	OK     bool   `cbor:"ok"`
	Reason string `cbor:"reason,omitempty"`
}

// TrustSyncEntry is one device record inside a signed trust-list import.
type TrustSyncEntry struct {
	DeviceID    string `cbor:"id"`
	Name        string `cbor:"name"`
	Type        string `cbor:"type"`
	Fingerprint string `cbor:"fp"`
	IsMine      bool   `cbor:"mine"`
}

// TrustSync carries an Ed25519-signed list of trusted devices from one "Mine"
// device to another during/after pairing.
type TrustSync struct {
	PayloadCBOR []byte `cbor:"data"`
	Signature   []byte `cbor:"sig"`
}

// WriteControl encodes a typed message as length-prefixed CBOR.
func WriteControl(w io.Writer, msgType string, payload any) error {
	var raw cbor.RawMessage
	if payload != nil {
		b, err := cbor.Marshal(payload)
		if err != nil {
			return fmt.Errorf("marshal payload: %w", err)
		}
		raw = b
	}
	frame, err := cbor.Marshal(Envelope{Type: msgType, Payload: raw})
	if err != nil {
		return fmt.Errorf("marshal envelope: %w", err)
	}
	if len(frame) > MaxControlMessageBytes {
		return fmt.Errorf("control frame too large: %d", len(frame))
	}
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(frame)))
	if _, err := w.Write(lenBuf[:]); err != nil {
		return err
	}
	_, err = w.Write(frame)
	return err
}

// ReadControl reads one length-prefixed CBOR message from stream 0.
func ReadControl(r io.Reader) (Envelope, error) {
	var lenBuf [4]byte
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		return Envelope{}, err
	}
	size := binary.BigEndian.Uint32(lenBuf[:])
	if size == 0 || size > MaxControlMessageBytes {
		return Envelope{}, fmt.Errorf("invalid control frame size: %d", size)
	}
	buf := make([]byte, size)
	if _, err := io.ReadFull(r, buf); err != nil {
		return Envelope{}, err
	}
	var env Envelope
	if err := cbor.Unmarshal(buf, &env); err != nil {
		return Envelope{}, fmt.Errorf("unmarshal envelope: %w", err)
	}
	return env, nil
}

// WriteFileHeader writes the 25-byte header at the start of a file stream.
func WriteFileHeader(w io.Writer, transferID [16]byte, fileID, startBlock uint32) error {
	var hdr [FileHeaderSize]byte
	hdr[0] = 1
	copy(hdr[1:17], transferID[:])
	binary.BigEndian.PutUint32(hdr[17:21], fileID)
	binary.BigEndian.PutUint32(hdr[21:25], startBlock)
	_, err := w.Write(hdr[:])
	return err
}

// ReadFileHeader parses the 25-byte header from a file stream.
func ReadFileHeader(r io.Reader) (version uint8, transferID [16]byte, fileID, startBlock uint32, err error) {
	var hdr [FileHeaderSize]byte
	if _, err = io.ReadFull(r, hdr[:]); err != nil {
		return 0, transferID, 0, 0, err
	}
	version = hdr[0]
	copy(transferID[:], hdr[1:17])
	fileID = binary.BigEndian.Uint32(hdr[17:21])
	startBlock = binary.BigEndian.Uint32(hdr[21:25])
	return version, transferID, fileID, startBlock, nil
}

// WriteStripeBlockHeader writes an 8-byte header (blockIndex + dataLen) before a striped block.
func WriteStripeBlockHeader(w io.Writer, blockIdx, dataLen uint32) error {
	var hdr [8]byte
	binary.BigEndian.PutUint32(hdr[0:4], blockIdx)
	binary.BigEndian.PutUint32(hdr[4:8], dataLen)
	_, err := w.Write(hdr[:])
	return err
}

// ReadStripeBlockHeader reads an 8-byte striped block header.
func ReadStripeBlockHeader(r io.Reader) (blockIdx, dataLen uint32, err error) {
	var hdr [8]byte
	if _, err = io.ReadFull(r, hdr[:]); err != nil {
		return 0, 0, err
	}
	return binary.BigEndian.Uint32(hdr[0:4]), binary.BigEndian.Uint32(hdr[4:8]), nil
}

var windowsReserved = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
	"COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
	"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// SanitizeFilename strips directory traversal, control chars, and OS-unsafe names.
func SanitizeFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = filepath.Base(name)

	var b strings.Builder
	for _, r := range name {
		if unicode.IsControl(r) || r == '/' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' {
			b.WriteByte('_')
		} else {
			b.WriteRune(r)
		}
	}
	clean := strings.TrimSpace(b.String())
	clean = strings.Trim(clean, ".")
	if clean == "" || clean == "." || clean == ".." {
		return "file"
	}

	upper := strings.ToUpper(strings.TrimSuffix(clean, filepath.Ext(clean)))
	if windowsReserved[upper] {
		clean = "_" + clean
	}
	return clean
}

// SanitizeRelativePath cleans a folder-relative path (e.g. "Docs/2026/a.pdf")
// so every segment is safe and nothing can escape the destination folder.
func SanitizeRelativePath(rel string) string {
	rel = strings.ReplaceAll(rel, "\\", "/")
	parts := strings.Split(rel, "/")
	var clean []string
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || part == "." || part == ".." {
			continue
		}
		// Strip Windows drive letters like "C:".
		if len(part) == 2 && part[1] == ':' {
			continue
		}
		clean = append(clean, SanitizeFilename(part))
	}
	if len(clean) == 0 {
		return "file"
	}
	return strings.Join(clean, "/")
}
