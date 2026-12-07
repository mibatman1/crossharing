package store

import (
	"testing"
	"time"
)

func TestBitmapAndSQLiteStore(t *testing.T) {
	bm := NewBitmap(10)
	if bm.FirstMissing(10) != 0 {
		t.Fatalf("expected 0, got %d", bm.FirstMissing(10))
	}
	bm.SetBlock(0)
	bm.SetBlock(1)
	bm.SetBlock(3)
	if bm.FirstMissing(10) != 2 {
		t.Fatalf("expected first missing 2, got %d", bm.FirstMissing(10))
	}
	if !bm.HasBlock(3) || bm.HasBlock(2) {
		t.Fatalf("unexpected HasBlock values")
	}

	s, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer s.Close()

	err = s.SavePartial(PartialRecord{
		TransferID: "t1",
		FileID:     1,
		PartPath:   "/tmp/a.part",
		BlockSize:  4 << 20,
		TotalBytes: 12 << 20,
		Bitmap:     bm.Bytes(),
		UpdatedAt:  time.Now().Add(-8 * 24 * time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("SavePartial: %v", err)
	}

	got, err := s.GetPartial("t1", 1)
	if err != nil || got == nil {
		t.Fatalf("GetPartial: %v", err)
	}
	if BitmapFromBytes(got.Bitmap).FirstMissing(10) != 2 {
		t.Fatalf("persisted bitmap mismatch")
	}

	if err := s.PruneExpiredPartials(7 * 24 * time.Hour); err != nil {
		t.Fatalf("PruneExpiredPartials: %v", err)
	}
	afterPrune, err := s.GetPartial("t1", 1)
	if err != nil || afterPrune != nil {
		t.Fatalf("expected expired partial to be pruned, got %+v", afterPrune)
	}

	// Identity seed & trusted devices persistence.
	seed := make([]byte, 32)
	seed[0] = 7
	if err := s.SaveIdentitySeed(seed); err != nil {
		t.Fatalf("SaveIdentitySeed: %v", err)
	}
	gotSeed, err := s.LoadIdentitySeed()
	if err != nil || len(gotSeed) != 32 || gotSeed[0] != 7 {
		t.Fatalf("LoadIdentitySeed mismatch")
	}

	err = s.SaveTrustedDevice(TrustedDevice{
		DeviceID:    "dev-1",
		Name:        "iPhone",
		Type:        "phone",
		Fingerprint: "AAAAA-BBBBB-CCCCC-DDDDD",
		IsMine:      false,
	})
	if err != nil {
		t.Fatalf("SaveTrustedDevice: %v", err)
	}
	if err := s.SetDeviceMine("dev-1", true); err != nil {
		t.Fatalf("SetDeviceMine: %v", err)
	}
	byFP, err := s.GetTrustedByFingerprint("AAAAA-BBBBB-CCCCC-DDDDD")
	if err != nil || byFP == nil || !byFP.IsMine {
		t.Fatalf("expected trusted Mine device, got %+v err=%v", byFP, err)
	}
	if err := s.RemoveTrustedDevice("dev-1"); err != nil {
		t.Fatalf("RemoveTrustedDevice: %v", err)
	}
	list, err := s.ListTrustedDevices()
	if err != nil || len(list) != 0 {
		t.Fatalf("expected 0 trusted devices after remove, got %d", len(list))
	}

	if err := s.SetSetting("biometric_lock", "true"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if val, err := s.GetSetting("biometric_lock"); err != nil || val != "true" {
		t.Fatalf("GetSetting mismatch: val=%q err=%v", val, err)
	}
}
