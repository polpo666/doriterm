package ratelimit

import (
	"testing"
	"time"
)

func TestCanonicalizeIP(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "unknown"},
		{"  ", "unknown"},
		{"203.0.113.9", "203.0.113.9"},
		{"::ffff:203.0.113.9", "203.0.113.9"},
		{"2001:db8:abcd:0012:1111:2222:3333:4444", "2001:db8:abcd:12::/64"},
		{"2001:0db8:abcd:0012::1", "2001:db8:abcd:12::/64"},
		{"not-an-ip", "not-an-ip"},
	}
	for _, tc := range cases {
		if got := CanonicalizeIP(tc.in); got != tc.want {
			t.Errorf("CanonicalizeIP(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestPairAndRestoreLimits(t *testing.T) {
	lim := New(false)
	now := time.Unix(1_700_000_000, 0)
	lim.now = func() time.Time { return now }

	// Single source gets at most 3 lookups on one slot per 10m.
	for i := 0; i < 3; i++ {
		if !lim.AllowPairLookup("1.1.1.1", "AB3") {
			t.Fatalf("lookup %d should be allowed", i)
		}
	}
	if lim.AllowPairLookup("1.1.1.1", "AB3") {
		t.Fatal("4th lookup from same source on same slot must be blocked")
	}

	// Restore: 5/min per source.
	for i := 0; i < 5; i++ {
		if !lim.AllowRestore("2.2.2.2") {
			t.Fatalf("restore %d should be allowed", i)
		}
	}
	if lim.AllowRestore("2.2.2.2") {
		t.Fatal("6th restore in 1 min must be blocked")
	}
	now = now.Add(61 * time.Second)
	if !lim.AllowRestore("2.2.2.2") {
		t.Fatal("restore after 1 min window should be allowed again")
	}
}
