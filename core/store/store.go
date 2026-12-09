// Package store persists partial transfer bitmaps and local transfer history
// in SQLite so interrupted transfers can resume even after an app restart.
package store

import (
	"database/sql"
	"fmt"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// Bitmap tracks which 4 MiB blocks of a file have already been verified on disk.
type Bitmap struct {
	data []byte
}

// NewBitmap allocates a zeroed bitmap large enough for numBlocks blocks.
func NewBitmap(numBlocks int) *Bitmap {
	byteLen := (numBlocks + 7) / 8
	if byteLen < 1 {
		byteLen = 1
	}
	return &Bitmap{data: make([]byte, byteLen)}
}

// BitmapFromBytes wraps an existing bitmap byte slice.
func BitmapFromBytes(b []byte) *Bitmap {
	cp := make([]byte, len(b))
	copy(cp, b)
	return &Bitmap{data: cp}
}

// Bytes returns a copy of the raw bitmap bytes for storage or wire transfer.
func (b *Bitmap) Bytes() []byte {
	cp := make([]byte, len(b.data))
	copy(cp, b.data)
	return cp
}

// HasBlock returns true if block idx is marked complete.
func (b *Bitmap) HasBlock(idx int) bool {
	byteIdx := idx / 8
	if idx < 0 || byteIdx >= len(b.data) {
		return false
	}
	return (b.data[byteIdx] & (1 << uint(idx%8))) != 0
}

// SetBlock marks block idx as complete, growing the slice if needed.
func (b *Bitmap) SetBlock(idx int) {
	if idx < 0 {
		return
	}
	byteIdx := idx / 8
	if byteIdx >= len(b.data) {
		grown := make([]byte, byteIdx+1)
		copy(grown, b.data)
		b.data = grown
	}
	b.data[byteIdx] |= 1 << uint(idx%8)
}

// FirstMissing returns the index of the first incomplete block in [0, numBlocks).
// If all blocks are present, it returns numBlocks.
func (b *Bitmap) FirstMissing(numBlocks int) int {
	for i := 0; i < numBlocks; i++ {
		if !b.HasBlock(i) {
			return i
		}
	}
	return numBlocks
}

// ContiguousPrefixBytes returns how many bytes are complete from block 0 up to
// the first missing block.
func (b *Bitmap) ContiguousPrefixBytes(blockSize uint32, totalBytes int64) int64 {
	if totalBytes <= 0 || blockSize == 0 {
		return 0
	}
	numBlocks := int((totalBytes + int64(blockSize) - 1) / int64(blockSize))
	firstMissing := b.FirstMissing(numBlocks)
	done := int64(firstMissing) * int64(blockSize)
	if done > totalBytes {
		return totalBytes
	}
	return done
}

// PartialRecord describes an in-progress file saved on disk for resume.
type PartialRecord struct {
	TransferID     string
	FileID         uint32
	PartPath       string
	BlockSize      uint32
	TotalBytes     int64
	FirstBlockHash string
	Bitmap         []byte
	UpdatedAt      int64
}

// TransferRecord stores a summary row for local transfer history.
type TransferRecord struct {
	TransferID string
	Direction  string
	PeerName   string
	Status     string
	TotalBytes int64
	FileCount  int
	StartedAt  int64
	FinishedAt int64
}

// TrustedDevice represents a paired device whose public-key fingerprint is pinned.
type TrustedDevice struct {
	DeviceID    string `json:"device_id"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
	IsMine      bool   `json:"is_mine"`
	PairedAt    int64  `json:"paired_at"`
	LastSeenAt  int64  `json:"last_seen_at"`
	LastIP      string `json:"last_ip"`
}

// Store defines the persistence contract (Repository pattern).
type Store interface {
	GetSetting(key string) (string, error)
	SetSetting(key, value string) error

	LoadIdentitySeed() ([]byte, error)
	SaveIdentitySeed(seed []byte) error

	SaveTrustedDevice(dev TrustedDevice) error
	GetTrustedByDeviceID(deviceID string) (*TrustedDevice, error)
	GetTrustedByFingerprint(fingerprint string) (*TrustedDevice, error)
	ListTrustedDevices() ([]TrustedDevice, error)
	SetDeviceMine(deviceID string, isMine bool) error
	RemoveTrustedDevice(deviceID string) error

	SavePartial(rec PartialRecord) error
	GetPartial(transferID string, fileID uint32) (*PartialRecord, error)
	DeletePartial(transferID string, fileID uint32) error
	PruneExpiredPartials(maxAge time.Duration) error
	UpsertTransfer(rec TransferRecord) error
	ListTransfers(limit int) ([]TransferRecord, error)
	Close() error
}

// SQLiteStore implements Store backed by SQLite via mattn/go-sqlite3.
type SQLiteStore struct {
	db *sql.DB
}

// OpenSQLite opens (or creates) the SQLite database at dbPath (or ":memory:").
func OpenSQLite(dbPath string) (*SQLiteStore, error) {
	if dbPath == "" {
		dbPath = ":memory:"
	}
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL; PRAGMA busy_timeout=5000;`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("pragma sqlite: %w", err)
	}

	schema := `
	CREATE TABLE IF NOT EXISTS settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);
	CREATE TABLE IF NOT EXISTS identity (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		seed BLOB NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS trusted_devices (
		device_id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		type TEXT NOT NULL,
		fingerprint TEXT NOT NULL UNIQUE,
		is_mine INTEGER NOT NULL DEFAULT 0,
		paired_at INTEGER NOT NULL,
		last_seen_at INTEGER NOT NULL DEFAULT 0,
		last_ip TEXT NOT NULL DEFAULT ''
	);
	CREATE TABLE IF NOT EXISTS partials (
		transfer_id TEXT NOT NULL,
		file_id INTEGER NOT NULL,
		part_path TEXT NOT NULL,
		block_size INTEGER NOT NULL,
		total_bytes INTEGER NOT NULL,
		first_block_hash TEXT NOT NULL DEFAULT '',
		bitmap BLOB NOT NULL,
		updated_at INTEGER NOT NULL,
		PRIMARY KEY (transfer_id, file_id)
	);
	CREATE TABLE IF NOT EXISTS transfers (
		transfer_id TEXT PRIMARY KEY,
		direction TEXT NOT NULL,
		peer_name TEXT NOT NULL,
		status TEXT NOT NULL,
		total_bytes INTEGER NOT NULL,
		file_count INTEGER NOT NULL,
		started_at INTEGER NOT NULL,
		finished_at INTEGER NOT NULL DEFAULT 0
	);`
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("init schema: %w", err)
	}
	return &SQLiteStore{db: db}, nil
}

func (s *SQLiteStore) GetSetting(key string) (string, error) {
	var val string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&val)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return val, err
}

func (s *SQLiteStore) SetSetting(key, value string) error {
	_, err := s.db.Exec(`
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, value,
	)
	return err
}

func (s *SQLiteStore) LoadIdentitySeed() ([]byte, error) {
	var seed []byte
	err := s.db.QueryRow(`SELECT seed FROM identity WHERE id = 1`).Scan(&seed)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return seed, err
}

func (s *SQLiteStore) SaveIdentitySeed(seed []byte) error {
	_, err := s.db.Exec(`
		INSERT INTO identity (id, seed, created_at) VALUES (1, ?, ?)
		ON CONFLICT(id) DO UPDATE SET seed = excluded.seed`,
		seed, time.Now().Unix(),
	)
	return err
}

func (s *SQLiteStore) SaveTrustedDevice(dev TrustedDevice) error {
	now := dev.PairedAt
	if now == 0 {
		now = time.Now().Unix()
	}
	mineInt := 0
	if dev.IsMine {
		mineInt = 1
	}
	_, err := s.db.Exec(`
		INSERT INTO trusted_devices (device_id, name, type, fingerprint, is_mine, paired_at, last_seen_at, last_ip)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(device_id) DO UPDATE SET
			name = excluded.name,
			type = excluded.type,
			fingerprint = excluded.fingerprint,
			is_mine = excluded.is_mine,
			last_seen_at = excluded.last_seen_at,
			last_ip = excluded.last_ip`,
		dev.DeviceID, dev.Name, dev.Type, dev.Fingerprint, mineInt, now, dev.LastSeenAt, dev.LastIP,
	)
	return err
}

func (s *SQLiteStore) GetTrustedByDeviceID(deviceID string) (*TrustedDevice, error) {
	return s.scanTrusted(s.db.QueryRow(`
		SELECT device_id, name, type, fingerprint, is_mine, paired_at, last_seen_at, last_ip
		FROM trusted_devices WHERE device_id = ?`, deviceID))
}

func (s *SQLiteStore) GetTrustedByFingerprint(fingerprint string) (*TrustedDevice, error) {
	return s.scanTrusted(s.db.QueryRow(`
		SELECT device_id, name, type, fingerprint, is_mine, paired_at, last_seen_at, last_ip
		FROM trusted_devices WHERE fingerprint = ?`, fingerprint))
}

func (s *SQLiteStore) scanTrusted(row *sql.Row) (*TrustedDevice, error) {
	var dev TrustedDevice
	var mineInt int
	err := row.Scan(&dev.DeviceID, &dev.Name, &dev.Type, &dev.Fingerprint, &mineInt, &dev.PairedAt, &dev.LastSeenAt, &dev.LastIP)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	dev.IsMine = mineInt != 0
	return &dev, nil
}

func (s *SQLiteStore) ListTrustedDevices() ([]TrustedDevice, error) {
	rows, err := s.db.Query(`
		SELECT device_id, name, type, fingerprint, is_mine, paired_at, last_seen_at, last_ip
		FROM trusted_devices ORDER BY paired_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TrustedDevice
	for rows.Next() {
		var dev TrustedDevice
		var mineInt int
		if err := rows.Scan(&dev.DeviceID, &dev.Name, &dev.Type, &dev.Fingerprint, &mineInt, &dev.PairedAt, &dev.LastSeenAt, &dev.LastIP); err != nil {
			return nil, err
		}
		dev.IsMine = mineInt != 0
		out = append(out, dev)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) SetDeviceMine(deviceID string, isMine bool) error {
	mineInt := 0
	if isMine {
		mineInt = 1
	}
	_, err := s.db.Exec(`UPDATE trusted_devices SET is_mine = ? WHERE device_id = ?`, mineInt, deviceID)
	return err
}

func (s *SQLiteStore) RemoveTrustedDevice(deviceID string) error {
	_, err := s.db.Exec(`DELETE FROM trusted_devices WHERE device_id = ?`, deviceID)
	return err
}

func (s *SQLiteStore) SavePartial(rec PartialRecord) error {
	now := rec.UpdatedAt
	if now == 0 {
		now = time.Now().Unix()
	}
	_, err := s.db.Exec(`
		INSERT INTO partials (transfer_id, file_id, part_path, block_size, total_bytes, first_block_hash, bitmap, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(transfer_id, file_id) DO UPDATE SET
			part_path = excluded.part_path,
			block_size = excluded.block_size,
			total_bytes = excluded.total_bytes,
			first_block_hash = excluded.first_block_hash,
			bitmap = excluded.bitmap,
			updated_at = excluded.updated_at`,
		rec.TransferID, rec.FileID, rec.PartPath, rec.BlockSize, rec.TotalBytes, rec.FirstBlockHash, rec.Bitmap, now,
	)
	return err
}

func (s *SQLiteStore) GetPartial(transferID string, fileID uint32) (*PartialRecord, error) {
	row := s.db.QueryRow(`
		SELECT transfer_id, file_id, part_path, block_size, total_bytes, first_block_hash, bitmap, updated_at
		FROM partials WHERE transfer_id = ? AND file_id = ?`,
		transferID, fileID,
	)
	var rec PartialRecord
	err := row.Scan(
		&rec.TransferID, &rec.FileID, &rec.PartPath, &rec.BlockSize,
		&rec.TotalBytes, &rec.FirstBlockHash, &rec.Bitmap, &rec.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (s *SQLiteStore) DeletePartial(transferID string, fileID uint32) error {
	_, err := s.db.Exec(`DELETE FROM partials WHERE transfer_id = ? AND file_id = ?`, transferID, fileID)
	return err
}

func (s *SQLiteStore) PruneExpiredPartials(maxAge time.Duration) error {
	cutoff := time.Now().Add(-maxAge).Unix()
	_, err := s.db.Exec(`DELETE FROM partials WHERE updated_at < ?`, cutoff)
	return err
}

func (s *SQLiteStore) UpsertTransfer(rec TransferRecord) error {
	_, err := s.db.Exec(`
		INSERT INTO transfers (transfer_id, direction, peer_name, status, total_bytes, file_count, started_at, finished_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(transfer_id) DO UPDATE SET
			status = excluded.status,
			total_bytes = excluded.total_bytes,
			file_count = excluded.file_count,
			finished_at = excluded.finished_at`,
		rec.TransferID, rec.Direction, rec.PeerName, rec.Status,
		rec.TotalBytes, rec.FileCount, rec.StartedAt, rec.FinishedAt,
	)
	return err
}

func (s *SQLiteStore) ListTransfers(limit int) ([]TransferRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`
		SELECT transfer_id, direction, peer_name, status, total_bytes, file_count, started_at, finished_at
		FROM transfers ORDER BY started_at DESC LIMIT ?`, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TransferRecord
	for rows.Next() {
		var r TransferRecord
		if err := rows.Scan(&r.TransferID, &r.Direction, &r.PeerName, &r.Status, &r.TotalBytes, &r.FileCount, &r.StartedAt, &r.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) Close() error {
	return s.db.Close()
}
