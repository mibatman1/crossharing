package transport

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/quic-go/quic-go"
)

func TestMutualTLSQUICAndMatchingSAS(t *testing.T) {
	idA, err := NewIdentity()
	if err != nil {
		t.Fatalf("NewIdentity A: %v", err)
	}
	idB, err := NewIdentity()
	if err != nil {
		t.Fatalf("NewIdentity B: %v", err)
	}

	ln, port, err := ListenQUIC(0, idB.ServerTLSConfig(nil))
	if err != nil {
		t.Fatalf("ListenQUIC: %v", err)
	}
	defer ln.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	serverSASCh := make(chan [4]string, 1)
	go func() {
		conn, err := ln.Accept(ctx)
		if err != nil {
			return
		}
		peerFP, err := PeerFingerprint(conn)
		if err != nil {
			return
		}
		sas, err := DeriveSAS(conn, idB.Fingerprint, peerFP)
		if err != nil {
			return
		}
		serverSASCh <- sas
	}()

	addr := (&net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: port}).String()
	clientConn, err := quic.DialAddr(ctx, addr, idA.ClientTLSConfig(nil), nil)
	if err != nil {
		t.Fatalf("DialAddr: %v", err)
	}
	defer clientConn.CloseWithError(0, "done")

	peerFP, err := PeerFingerprint(clientConn)
	if err != nil {
		t.Fatalf("PeerFingerprint: %v", err)
	}
	if peerFP != idB.Fingerprint {
		t.Fatalf("expected peer fp %s, got %s", idB.Fingerprint, peerFP)
	}

	clientSAS, err := DeriveSAS(clientConn, idA.Fingerprint, peerFP)
	if err != nil {
		t.Fatalf("DeriveSAS: %v", err)
	}

	serverSAS := <-serverSASCh
	if clientSAS != serverSAS {
		t.Fatalf("SAS mismatch: client=%v server=%v", clientSAS, serverSAS)
	}

	// Verify pinned-key rejection works when fingerprint does not match.
	_, err = quic.DialAddr(ctx, addr, idA.ClientTLSConfig(func(fp string) error {
		if fp != "WRONG-FINGERPRINT" {
			return errors.New("pinned key mismatch")
		}
		return nil
	}), nil)
	if err == nil {
		t.Fatalf("expected pinned key mismatch to reject connection")
	}
}
