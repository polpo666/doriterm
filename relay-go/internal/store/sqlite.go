package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite"

	"doriterm-relay/internal/wire"
)

const (
	// Signed pair slots expire 10 minutes after their signed expiresAt (matching client clock allowance).
	signedSlotGraceMs = int64(10 * time.Minute / time.Millisecond)
	// Unsigned slots have no explicit expiry; prune after 20 minutes of inactivity.
	unsignedSlotTTLMs = int64(20 * time.Minute / time.Millisecond)
)

type PairSlotRecord struct {
	Slot           string
	HostID         string
	SignPub        []byte
	NoiseStaticPub []byte
	HasSignature   bool
	ExpiresAt      uint64
	SlotSig        []byte
	UpdatedAtMs    int64
}

type AllowedHost struct {
	HostID      string
	Note        string
	CreatedAtMs int64
}

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", path, err)
	}
	// Single writer connection eliminates SQLITE_BUSY contention under WAL.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	pragmas := []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA synchronous = NORMAL;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA foreign_keys = ON;",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("sqlite pragma %q: %w", p, err)
		}
	}

	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func migrate(db *sql.DB) error {
	const schema = `
CREATE TABLE IF NOT EXISTS pair_slots (
	slot             TEXT PRIMARY KEY,
	host_id          TEXT NOT NULL UNIQUE,
	sign_pub         BLOB NOT NULL,
	noise_static_pub BLOB NOT NULL,
	has_sig          INTEGER NOT NULL DEFAULT 0,
	expires_at_ms    INTEGER NOT NULL DEFAULT 0,
	slot_sig         BLOB,
	updated_at_ms    INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS allowed_hosts (
	host_id       TEXT PRIMARY KEY,
	note          TEXT NOT NULL DEFAULT '',
	created_at_ms INTEGER NOT NULL
);
`
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("migrate sqlite schema: %w", err)
	}
	return nil
}

// RegisterPairSlot atomically claims a pairing slot for rec.HostID.
// If another host currently holds an unexpired slot, returns PairSlotAckTaken.
// Any previous slot held by the same host is replaced.
func (s *Store) RegisterPairSlot(ctx context.Context, rec PairSlotRecord, nowMs int64) (wire.PairSlotAckStatus, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	if _, err := pruneExpiredTx(ctx, tx, nowMs); err != nil {
		return 0, err
	}

	var existingHost string
	err = tx.QueryRowContext(ctx, `SELECT host_id FROM pair_slots WHERE slot = ?`, rec.Slot).Scan(&existingHost)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if err == nil && existingHost != rec.HostID {
		return wire.PairSlotAckTaken, nil
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM pair_slots WHERE host_id = ?`, rec.HostID); err != nil {
		return 0, err
	}

	hasSig := 0
	var expiresAt int64
	var slotSig []byte
	if rec.HasSignature {
		hasSig = 1
		expiresAt = int64(rec.ExpiresAt)
		slotSig = rec.SlotSig
	}
	_, err = tx.ExecContext(
		ctx,
		`INSERT INTO pair_slots (slot, host_id, sign_pub, noise_static_pub, has_sig, expires_at_ms, slot_sig, updated_at_ms)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.Slot, rec.HostID, rec.SignPub, rec.NoiseStaticPub, hasSig, expiresAt, slotSig, nowMs,
	)
	if err != nil {
		return 0, err
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return wire.PairSlotAckRegistered, nil
}

// ClearPairSlotByHost removes any slot registered by hostID and returns the released slot name.
func (s *Store) ClearPairSlotByHost(ctx context.Context, hostID string) (string, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()

	var slot string
	err = tx.QueryRowContext(ctx, `SELECT slot FROM pair_slots WHERE host_id = ?`, hostID).Scan(&slot)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM pair_slots WHERE host_id = ?`, hostID); err != nil {
		return "", false, err
	}
	if err := tx.Commit(); err != nil {
		return "", false, err
	}
	return slot, true, nil
}

// LookupPairSlot returns the active slot record or nil when absent/expired.
func (s *Store) LookupPairSlot(ctx context.Context, slot string, nowMs int64) (*PairSlotRecord, error) {
	var (
		rec    PairSlotRecord
		hasSig int
		expMs  int64
	)
	err := s.db.QueryRowContext(
		ctx,
		`SELECT slot, host_id, sign_pub, noise_static_pub, has_sig, expires_at_ms, slot_sig, updated_at_ms
		 FROM pair_slots WHERE slot = ?`,
		slot,
	).Scan(&rec.Slot, &rec.HostID, &rec.SignPub, &rec.NoiseStaticPub, &hasSig, &expMs, &rec.SlotSig, &rec.UpdatedAtMs)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.HasSignature = hasSig == 1
	if rec.HasSignature {
		rec.ExpiresAt = uint64(expMs)
		if expMs+signedSlotGraceMs < nowMs {
			_, _ = s.db.ExecContext(ctx, `DELETE FROM pair_slots WHERE slot = ?`, slot)
			return nil, nil
		}
	} else if rec.UpdatedAtMs+unsignedSlotTTLMs < nowMs {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM pair_slots WHERE slot = ?`, slot)
		return nil, nil
	}
	return &rec, nil
}

// PairSlotBelongsTo checks whether hostID currently holds slot.
func (s *Store) PairSlotBelongsTo(ctx context.Context, slot, hostID string, nowMs int64) (bool, error) {
	rec, err := s.LookupPairSlot(ctx, slot, nowMs)
	if err != nil || rec == nil {
		return false, err
	}
	return rec.HostID == hostID, nil
}

// PruneExpiredPairSlots deletes expired pairing slots.
func (s *Store) PruneExpiredPairSlots(ctx context.Context, nowMs int64) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	n, err := pruneExpiredTx(ctx, tx, nowMs)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

func pruneExpiredTx(ctx context.Context, tx *sql.Tx, nowMs int64) (int64, error) {
	res, err := tx.ExecContext(
		ctx,
		`DELETE FROM pair_slots
		 WHERE (has_sig = 1 AND expires_at_ms + ? < ?)
		    OR (has_sig = 0 AND updated_at_ms + ? < ?)`,
		signedSlotGraceMs, nowMs, unsignedSlotTTLMs, nowMs,
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) AddAllowedHost(ctx context.Context, hostID, note string, nowMs int64) error {
	_, err := s.db.ExecContext(
		ctx,
		`INSERT INTO allowed_hosts (host_id, note, created_at_ms)
		 VALUES (?, ?, ?)
		 ON CONFLICT(host_id) DO UPDATE SET note = excluded.note`,
		hostID, note, nowMs,
	)
	return err
}

func (s *Store) RemoveAllowedHost(ctx context.Context, hostID string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM allowed_hosts WHERE host_id = ?`, hostID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *Store) ListAllowedHosts(ctx context.Context) ([]AllowedHost, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT host_id, note, created_at_ms FROM allowed_hosts ORDER BY created_at_ms ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []AllowedHost
	for rows.Next() {
		var h AllowedHost
		if err := rows.Scan(&h.HostID, &h.Note, &h.CreatedAtMs); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) IsHostAllowed(ctx context.Context, hostID string) (bool, error) {
	var dummy int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM allowed_hosts WHERE host_id = ?`, hostID).Scan(&dummy)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}
