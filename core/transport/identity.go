// Package transport handles QUIC + mutual TLS 1.3 connections and SAS codes.
package transport

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base32"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"sort"
	"time"

	"github.com/mibatman1/crossharing/core/proto"
	"github.com/mibatman1/crossharing/core/store"
	"github.com/quic-go/quic-go"
	"golang.org/x/crypto/hkdf"
)

// Identity holds this device's Ed25519 keypair, self-signed cert, and fingerprint.
type Identity struct {
	PrivateKey  ed25519.PrivateKey
	PublicKey   ed25519.PublicKey
	Certificate tls.Certificate
	Fingerprint string
}

// PinVerifier checks whether a remote peer's fingerprint is allowed.
// Return an error to block the connection (e.g. when a pinned key changed).
type PinVerifier func(peerFingerprint string) error

// LoadOrCreateIdentity loads the Ed25519 seed from SQLite if present, or
// generates and saves a new one so this device's fingerprint stays stable.
func LoadOrCreateIdentity(st store.Store) (*Identity, error) {
	if st != nil {
		if seed, err := st.LoadIdentitySeed(); err == nil && len(seed) == ed25519.SeedSize {
			priv := ed25519.NewKeyFromSeed(seed)
			pub := priv.Public().(ed25519.PublicKey)
			return IdentityFromPrivateKey(priv, pub)
		}
	}
	id, err := NewIdentity()
	if err != nil {
		return nil, err
	}
	if st != nil {
		_ = st.SaveIdentitySeed(id.PrivateKey.Seed())
	}
	return id, nil
}

// NewIdentity generates a fresh Ed25519 identity and self-signed X.509 cert.
func NewIdentity() (*Identity, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ed25519 key: %w", err)
	}
	return IdentityFromPrivateKey(priv, pub)
}

// IdentityFromPrivateKey builds an Identity from an existing Ed25519 keypair.
func IdentityFromPrivateKey(priv ed25519.PrivateKey, pub ed25519.PublicKey) (*Identity, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		return nil, fmt.Errorf("create self-signed cert: %w", err)
	}
	fp, err := FingerprintFromCertDER(der)
	if err != nil {
		return nil, err
	}
	return &Identity{
		PrivateKey: priv,
		PublicKey:  pub,
		Certificate: tls.Certificate{
			Certificate: [][]byte{der},
			PrivateKey:  priv,
		},
		Fingerprint: fp,
	}, nil
}

// FingerprintFromCertDER computes base32(SHA-256(SPKI))[0..20] formatted as 4x5 chars.
func FingerprintFromCertDER(der []byte) (string, error) {
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return "", err
	}
	spki, err := x509.MarshalPKIXPublicKey(cert.PublicKey)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(spki)
	b32 := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:])
	return fmt.Sprintf("%s-%s-%s-%s", b32[0:5], b32[5:10], b32[10:15], b32[15:20]), nil
}

// ServerTLSConfig returns a TLS 1.3 config requiring mutual authentication.
func (id *Identity) ServerTLSConfig(pin PinVerifier) *tls.Config {
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		NextProtos:   []string{proto.ALPN},
		Certificates: []tls.Certificate{id.Certificate},
		ClientAuth:   tls.RequireAnyClientCert,
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			return verifyPeer(rawCerts, pin)
		},
	}
}

// ClientTLSConfig returns a TLS 1.3 config verifying the server's self-signed key.
func (id *Identity) ClientTLSConfig(pin PinVerifier) *tls.Config {
	return &tls.Config{
		MinVersion:         tls.VersionTLS13,
		NextProtos:         []string{proto.ALPN},
		Certificates:       []tls.Certificate{id.Certificate},
		InsecureSkipVerify: true, // We verify the peer's public key fingerprint directly below.
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			return verifyPeer(rawCerts, pin)
		},
	}
}

func verifyPeer(rawCerts [][]byte, pin PinVerifier) error {
	if len(rawCerts) == 0 {
		return errors.New("peer presented no certificate")
	}
	fp, err := FingerprintFromCertDER(rawCerts[0])
	if err != nil {
		return fmt.Errorf("invalid peer cert: %w", err)
	}
	if pin != nil {
		return pin(fp)
	}
	return nil
}

// PeerFingerprint extracts the fingerprint from an active QUIC connection.
func PeerFingerprint(conn *quic.Conn) (string, error) {
	certs := conn.ConnectionState().TLS.PeerCertificates
	if len(certs) == 0 {
		return "", errors.New("missing peer certificate")
	}
	return FingerprintFromCertDER(certs[0].Raw)
}

// DefaultQUICConfig returns high-throughput QUIC settings tuned for LAN / Wi-Fi 6 transfers.
func DefaultQUICConfig() *quic.Config {
	return &quic.Config{
		MaxIdleTimeout:                 30 * time.Second,
		KeepAlivePeriod:                10 * time.Second,
		InitialStreamReceiveWindow:     4 * 1024 * 1024,  // 4 MiB
		MaxStreamReceiveWindow:         32 * 1024 * 1024, // 32 MiB
		InitialConnectionReceiveWindow: 8 * 1024 * 1024,  // 8 MiB
		MaxConnectionReceiveWindow:     64 * 1024 * 1024, // 64 MiB
		MaxIncomingUniStreams:          32,
	}
}

// ListenQUIC binds the preferred port, or falls back to an OS-chosen free port.
func ListenQUIC(preferredPort int, tlsCfg *tls.Config) (*quic.Listener, int, error) {
	quicCfg := DefaultQUICConfig()
	addr := fmt.Sprintf(":%d", preferredPort)
	ln, err := quic.ListenAddr(addr, tlsCfg, quicCfg)
	if err != nil {
		// Port busy (e.g. Mac + iOS Simulator on same machine): pick a free port.
		ln, err = quic.ListenAddr(":0", tlsCfg, quicCfg)
		if err != nil {
			return nil, 0, err
		}
	}
	udpAddr, ok := ln.Addr().(*net.UDPAddr)
	if !ok {
		return ln, preferredPort, nil
	}
	return ln, udpAddr.Port, nil
}

// 64 distinct emojis used for Short Authentication Strings (SAS).
var sasEmojis = [64]string{
	"🦊", "🐶", "🐱", "🐼", "🦁", "🐸", "🐙", "🦋",
	"🐝", "🐢", "🐬", "🐳", "🦉", "🦅", "🦆", "🐧",
	"🍎", "🍋", "🍉", "🍇", "🍓", "🍒", "🍑", "🍍",
	"🥑", "🌽", "🥕", "🍄", "🌻", "🌵", "🌲", "🍁",
	"🔥", "💧", "⚡", "❄️", "🌈", "☀️", "🌙", "⭐",
	"🚀", "✈️", "🚲", "⛵", "🚂", "🚗", "🎈", "🎁",
	"🎸", "🎹", "🥁", "🎺", "🎨", "📚", "🔑", "🔒",
	"💎", "🧭", "⏰", "💡", "📷", "🔔", "🧩", "🏆",
}

// DeriveSAS derives a 4-emoji verification code bound to the TLS 1.3 session
// and both peers' fingerprints, so any MITM shows different emojis.
func DeriveSAS(conn *quic.Conn, fpA, fpB string) ([4]string, error) {
	var out [4]string
	state := conn.ConnectionState().TLS
	ekm, err := state.ExportKeyingMaterial("crosharing-sas-v1", nil, 32)
	if err != nil {
		return out, err
	}
	// Sort fingerprints so both sender and receiver pass the same HKDF salt.
	fps := []string{fpA, fpB}
	sort.Strings(fps)
	salt := []byte(fps[0] + "|" + fps[1])

	r := hkdf.New(sha256.New, ekm, salt, []byte("sas-emojis"))
	var idx [4]byte
	if _, err := io.ReadFull(r, idx[:]); err != nil {
		return out, err
	}
	for i := 0; i < 4; i++ {
		out[i] = sasEmojis[idx[i]&63]
	}
	return out, nil
}
