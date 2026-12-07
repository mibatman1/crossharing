package pairing

import (
	"context"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/mibatman1/crossharing/core/proto"
	"github.com/mibatman1/crossharing/core/store"
	"github.com/mibatman1/crossharing/core/transport"
)

func TestQRURIAndSPAKE2Pairing(t *testing.T) {
	uri := BuildQRURI("192.168.1.40", 47771, "ABCDE-FGHIJ-KLMNO-PQRST", "MacBook", "laptop")
	parsed, err := ParseQRURI(uri)
	if err != nil {
		t.Fatalf("ParseQRURI: %v", err)
	}
	if parsed.IP != "192.168.1.40" || parsed.Port != 47771 || parsed.Fingerprint != "ABCDE-FGHIJ-KLMNO-PQRST" {
		t.Fatalf("unexpected parsed QR: %+v", parsed)
	}

	idA, _ := transport.NewIdentity()
	idB, _ := transport.NewIdentity()
	stA, _ := store.OpenSQLite(":memory:")
	stB, _ := store.OpenSQLite(":memory:")
	defer stA.Close()
	defer stB.Close()

	mgrA := NewManager("dev-a", "Mac A", "laptop", idA, stA, nil)
	mgrB := NewManager("dev-b", "iPhone B", "phone", idB, stB, nil)

	ln, portB, err := transport.ListenQUIC(0, idB.ServerTLSConfig(nil))
	if err != nil {
		t.Fatalf("ListenQUIC: %v", err)
	}
	defer ln.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Accept pairing connections on B.
	go func() {
		for {
			conn, err := ln.Accept(ctx)
			if err != nil {
				return
			}
			go func() {
				ctrl, err := conn.AcceptStream(ctx)
				if err != nil {
					return
				}
				env, err := proto.ReadControl(ctrl)
				if err != nil || env.Type != proto.MsgHello {
					return
				}
				var peerHello proto.Hello
				_ = cbor.Unmarshal(env.Payload, &peerHello)
				_ = proto.WriteControl(ctrl, proto.MsgHello, proto.Hello{
					ProtocolVersion: proto.ProtocolVersion,
					DeviceID:        "dev-b",
					DeviceName:      "iPhone B",
					DeviceType:      "phone",
				})
				next, err := proto.ReadControl(ctrl)
				if err != nil {
					return
				}
				mgrB.HandleIncomingPair(conn, ctrl, peerHello, next)
			}()
		}
	}()

	// 1. Wrong 6-digit code must fail.
	sess, err := mgrB.StartCodeSession()
	if err != nil {
		t.Fatalf("StartCodeSession: %v", err)
	}
	badCode := "000000"
	if sess.Code == badCode {
		badCode = "111111"
	}
	if _, err := mgrA.PairWithCode(ctx, "127.0.0.1", portB, badCode, false); err == nil {
		t.Fatalf("expected wrong code to fail")
	}

	// 2. Correct 6-digit code succeeds and pins both devices.
	dev, err := mgrA.PairWithCode(ctx, "127.0.0.1", portB, sess.Code, true)
	if err != nil {
		t.Fatalf("PairWithCode: %v", err)
	}
	if dev.Fingerprint != idB.Fingerprint || !dev.IsMine {
		t.Fatalf("unexpected paired device: %+v", dev)
	}

	// 3. QR pairing also works and pins exact fingerprint.
	qrURI := BuildQRURI("127.0.0.1", portB, idB.Fingerprint, "iPhone B", "phone")
	if _, err := mgrA.PairByQR(ctx, qrURI, false); err != nil {
		t.Fatalf("PairByQR: %v", err)
	}

	// 4. Signed trust-list sync: A has dev-c trusted, syncs it to B.
	if err := stA.SaveTrustedDevice(store.TrustedDevice{
		DeviceID:    "dev-c",
		Name:        "Windows C",
		Type:        "desktop",
		Fingerprint: "CCCCC-DDDDD-EEEEE-FFFFF",
		IsMine:      true,
	}); err != nil {
		t.Fatalf("SaveTrustedDevice C: %v", err)
	}
	synced, err := mgrA.SyncTrustToPeer(ctx, "127.0.0.1", portB, idB.Fingerprint)
	if err != nil || synced == 0 {
		t.Fatalf("SyncTrustToPeer: synced=%d err=%v", synced, err)
	}
	gotC, err := stB.GetTrustedByDeviceID("dev-c")
	if err != nil || gotC == nil || !gotC.IsMine {
		t.Fatalf("expected dev-c imported on B, got %+v err=%v", gotC, err)
	}
}
