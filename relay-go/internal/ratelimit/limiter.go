package ratelimit

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const (
	upgradesPerMin        = 60
	pairLookupsPerMin     = 20
	pairSlotLookupCap     = 10
	pairSourceLookupCap   = 3
	pairSlotSessionCap    = 10
	pairSourceSessionCap  = 3
	restorePerMin         = 5
	restorePerDay         = 30
	pairBudgetWindow      = 10 * time.Minute
	minuteWindow          = time.Minute
	dayWindow             = 24 * time.Hour
)

// SourceKey extracts and canonicalizes the client source address per transport contract:
//   - IPv4 (including IPv4-mapped IPv6 ::ffff:a.b.c.d) -> canonical IPv4 string
//   - IPv6 -> /64 prefix
//   - Unparseable non-empty string -> kept as-is
//   - Missing -> "unknown"
func SourceKey(r *http.Request, trustProxy bool) string {
	raw := ""
	if v := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); v != "" {
		raw = v
	} else if trustProxy {
		if v := strings.TrimSpace(r.Header.Get("X-Real-IP")); v != "" {
			raw = v
		} else if v := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); v != "" {
			if idx := strings.IndexByte(v, ','); idx >= 0 {
				raw = strings.TrimSpace(v[:idx])
			} else {
				raw = v
			}
		}
	}
	if raw == "" && r.RemoteAddr != "" {
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			raw = host
		} else {
			raw = r.RemoteAddr
		}
	}
	return CanonicalizeIP(raw)
}

// CanonicalizeIP normalizes IPv4, IPv4-mapped IPv6, and IPv6 /64 prefixes.
func CanonicalizeIP(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "unknown"
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return raw
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}
	prefix := netip.PrefixFrom(addr, 64).Masked()
	return prefix.String()
}

type windowCounter struct {
	mu      sync.Mutex
	buckets map[string][]time.Time
}

func newWindowCounter() *windowCounter {
	return &windowCounter{buckets: make(map[string][]time.Time)}
}

func (w *windowCounter) countLocked(key string, now time.Time, window time.Duration) int {
	cutoff := now.Add(-window)
	ts := w.buckets[key]
	keep := ts[:0]
	for _, t := range ts {
		if t.After(cutoff) {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(w.buckets, key)
		return 0
	}
	w.buckets[key] = keep
	return len(keep)
}

func (w *windowCounter) allow(key string, limit int, window time.Duration, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.countLocked(key, now, window) >= limit {
		return false
	}
	w.buckets[key] = append(w.buckets[key], now)
	return true
}

func (w *windowCounter) count(key string, window time.Duration, now time.Time) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.countLocked(key, now, window)
}

func (w *windowCounter) record(key string, window time.Duration, now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.countLocked(key, now, window)
	w.buckets[key] = append(w.buckets[key], now)
}

func (w *windowCounter) gc(now time.Time, maxWindow time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for k := range w.buckets {
		_ = w.countLocked(k, now, maxWindow)
	}
}

type Limiter struct {
	disabled bool
	now      func() time.Time

	upgrades            *windowCounter
	pairLookupsBySource *windowCounter
	pairLookupsBySlot   *windowCounter
	pairLookupsByPair   *windowCounter
	pairSessBySlot      *windowCounter
	pairSessByPair      *windowCounter
	restoreMin          *windowCounter
	restoreDay          *windowCounter
}

func New(disabled bool) *Limiter {
	return &Limiter{
		disabled:            disabled,
		now:                 time.Now,
		upgrades:            newWindowCounter(),
		pairLookupsBySource: newWindowCounter(),
		pairLookupsBySlot:   newWindowCounter(),
		pairLookupsByPair:   newWindowCounter(),
		pairSessBySlot:      newWindowCounter(),
		pairSessByPair:      newWindowCounter(),
		restoreMin:          newWindowCounter(),
		restoreDay:          newWindowCounter(),
	}
}

// AllowUpgrade enforces 60 WS upgrades per source per minute.
func (l *Limiter) AllowUpgrade(source string) bool {
	if l.disabled {
		return true
	}
	return l.upgrades.allow(source, upgradesPerMin, minuteWindow, l.now())
}

// AllowPairLookup enforces per-source (20/min), per-slot (10/10min), and per-source-per-slot (3/10min) lookup caps.
func (l *Limiter) AllowPairLookup(source, slot string) bool {
	if l.disabled {
		return true
	}
	now := l.now()
	pairKey := source + "|" + slot
	if l.pairLookupsBySource.count(source, minuteWindow, now) >= pairLookupsPerMin {
		return false
	}
	if l.pairLookupsBySlot.count(slot, pairBudgetWindow, now) >= pairSlotLookupCap {
		return false
	}
	if l.pairLookupsByPair.count(pairKey, pairBudgetWindow, now) >= pairSourceLookupCap {
		return false
	}
	l.pairLookupsBySource.record(source, minuteWindow, now)
	l.pairLookupsBySlot.record(slot, pairBudgetWindow, now)
	l.pairLookupsByPair.record(pairKey, pairBudgetWindow, now)
	return true
}

// AllowPairSession checks whether source/slot still has pairing session budget and charges the per-source quota.
// Per contract, the shared per-slot budget (10/10m) is charged only when the host answers (see RecordPairSessionAnswered).
func (l *Limiter) AllowPairSession(source, slot string) bool {
	if l.disabled {
		return true
	}
	now := l.now()
	pairKey := source + "|" + slot
	if l.pairSessBySlot.count(slot, pairBudgetWindow, now) >= pairSlotSessionCap {
		return false
	}
	if l.pairSessByPair.count(pairKey, pairBudgetWindow, now) >= pairSourceSessionCap {
		return false
	}
	l.pairSessByPair.record(pairKey, pairBudgetWindow, now)
	return true
}

// RecordPairSessionAnswered charges the per-slot 10-attempt budget when the host sends its first DATA on a pairing session.
func (l *Limiter) RecordPairSessionAnswered(slot string) {
	if l.disabled || slot == "" {
		return
	}
	l.pairSessBySlot.record(slot, pairBudgetWindow, l.now())
}

// AllowRestore enforces 5 requests/min and 30 requests/day per source on `/v1/restore/<hostId>`.
func (l *Limiter) AllowRestore(source string) bool {
	if l.disabled {
		return true
	}
	now := l.now()
	if l.restoreMin.count(source, minuteWindow, now) >= restorePerMin {
		return false
	}
	if l.restoreDay.count(source, dayWindow, now) >= restorePerDay {
		return false
	}
	l.restoreMin.record(source, minuteWindow, now)
	l.restoreDay.record(source, dayWindow, now)
	return true
}

// GC removes expired timestamps from all buckets.
func (l *Limiter) GC() {
	if l.disabled {
		return
	}
	now := l.now()
	l.upgrades.gc(now, minuteWindow)
	l.pairLookupsBySource.gc(now, minuteWindow)
	l.pairLookupsBySlot.gc(now, pairBudgetWindow)
	l.pairLookupsByPair.gc(now, pairBudgetWindow)
	l.pairSessBySlot.gc(now, pairBudgetWindow)
	l.pairSessByPair.gc(now, pairBudgetWindow)
	l.restoreMin.gc(now, minuteWindow)
	l.restoreDay.gc(now, dayWindow)
}
