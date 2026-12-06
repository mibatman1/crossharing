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
}
