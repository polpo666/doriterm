package store

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	"doriterm-relay/internal/wire"
)

func TestPairSlotsAndAllowlist(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ctx := context.Background()
	now := int64(1_750_000_000_000)
	hostA := "aaaaaaaaaaaaaaaaaaaaaaaaaa"
	hostB := "bbbbbbbbbbbbbbbbbbbbbbbbba"

	rec := PairSlotRecord{
		Slot:           "AB3",
		HostID:         hostA,
		SignPub:        bytes.Repeat([]byte{1}, 32),
		NoiseStaticPub: bytes.Repeat([]byte{2}, 32),
		HasSignature:   true,
		ExpiresAt:      uint64(now + 600_000),
		SlotSig:        bytes.Repeat([]byte{3}, 64),
	}
	status, err := st.RegisterPairSlot(ctx, rec, now)
	if err != nil || status != wire.PairSlotAckRegistered {
		t.Fatalf("register hostA = (%v, %v), want Registered", status, err)
	}

	// Another host trying same slot gets Taken.
	recB := rec
	recB.HostID = hostB
	status, err = st.RegisterPairSlot(ctx, recB, now)
	if err != nil || status != wire.PairSlotAckTaken {
		t.Fatalf("register hostB same slot = (%v, %v), want Taken", status, err)
	}

	// Lookup returns exact signed fields.
	got, err := st.LookupPairSlot(ctx, "AB3", now)
	if err != nil || got == nil || got.HostID != hostA || !got.HasSignature || got.ExpiresAt != rec.ExpiresAt {
		t.Fatalf("unexpected lookup: %+v err=%v", got, err)
	}

	// Clear returns cleared slot name.
	clearedSlot, cleared, err := st.ClearPairSlotByHost(ctx, hostA)
	if err != nil || !cleared || clearedSlot != "AB3" {
		t.Fatalf("clear = (%q, %v, %v)", clearedSlot, cleared, err)
	}
	got, err = st.LookupPairSlot(ctx, "AB3", now)
	if err != nil || got != nil {
		t.Fatalf("slot should be gone after clear, got %+v err=%v", got, err)
	}

	// Allowlist CRUD
	if err := st.AddAllowedHost(ctx, hostA, "my-mac", now); err != nil {
		t.Fatal(err)
	}
	allowed, err := st.IsHostAllowed(ctx, hostA)
	if err != nil || !allowed {
		t.Fatalf("expected hostA allowed, got (%v, %v)", allowed, err)
	}
	allowed, err = st.IsHostAllowed(ctx, hostB)
	if err != nil || allowed {
		t.Fatalf("expected hostB denied, got (%v, %v)", allowed, err)
	}
	removed, err := st.RemoveAllowedHost(ctx, hostA)
	if err != nil || !removed {
		t.Fatalf("remove hostA failed: (%v, %v)", removed, err)
	}
}
