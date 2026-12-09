package api

import (
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"strings"
	"sync"
	"time"
)

// DefaultTicketTTL is the 30-second validity window for single-use download tickets (SEC-NET-02, Q07).
const DefaultTicketTTL = 30 * time.Second

type ticketEntry struct {
	route     string
	expiresAt time.Time
}

// TicketManager issues and atomically consumes single-use 30-second opaque download tickets
// bound to a specific download route (SEC-NET-02).
type TicketManager struct {
	mu      sync.Mutex
	ttl     time.Duration
	now     func() time.Time
	entries map[string]ticketEntry
}

// TicketStore is an alias for TicketManager matching DashboardPlan.md Task 10 naming.
type TicketStore = TicketManager

// NewTicketManager constructs a TicketManager with the given TTL (defaults to DefaultTicketTTL).
func NewTicketManager(ttl time.Duration, clock func() time.Time) *TicketManager {
	if ttl <= 0 {
		ttl = DefaultTicketTTL
	}
	if clock == nil {
		clock = time.Now
	}
	return &TicketManager{
		ttl:     ttl,
		now:     clock,
		entries: make(map[string]ticketEntry),
	}
}

// Issue creates a single-use opaque ticket bound strictly to route.
func (m *TicketManager) Issue(route string) (ticket string, expiresInSec int) {
	norm := normalizeTicketRoute(route)
	buf := make([]byte, 32)
	_, _ = rand.Read(buf)
	tok := hex.EncodeToString(buf)

	now := m.now()
	m.mu.Lock()
	m.pruneLocked(now)
	m.entries[tok] = ticketEntry{
		route:     norm,
		expiresAt: now.Add(m.ttl),
	}
	m.mu.Unlock()

	return tok, int(m.ttl.Seconds())
}

// Consume atomically validates and deletes ticket if unexpired and bound to route.
func (m *TicketManager) Consume(ticket, route string) bool {
	if ticket == "" || route == "" {
		return false
	}
	norm := normalizeTicketRoute(route)
	now := m.now()

	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneLocked(now)

	entry, ok := m.entries[ticket]
	if !ok {
		return false
	}
	if now.After(entry.expiresAt) {
		delete(m.entries, ticket)
		return false
	}
	if entry.route != norm {
		return false
	}
	delete(m.entries, ticket)
	return true
}

func (m *TicketManager) pruneLocked(now time.Time) {
	for tok, e := range m.entries {
		if now.After(e.expiresAt) {
			delete(m.entries, tok)
		}
	}
}

func normalizeTicketRoute(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return raw
	}
	q := u.Query()
	q.Del("ticket")
	encoded := q.Encode()
	if encoded == "" {
		return u.Path
	}
	return u.Path + "?" + encoded
}

// IsAllowedDownloadRoute checks that route targets one of the 4 [ticket]-enabled download endpoints.
func IsAllowedDownloadRoute(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "" || u.Host != "" {
		return false
	}
	if strings.Contains(u.Path, "..") {
		return false
	}
	return isTicketProtectedRoute(u.Path)
}

func isTicketProtectedRoute(path string) bool {
	if strings.HasPrefix(path, "/api/v1/fibc/exports/") && len(path) > len("/api/v1/fibc/exports/") {
		return true
	}
	if strings.HasPrefix(path, "/api/v1/fibcpu/profiles/") && len(path) > len("/api/v1/fibcpu/profiles/") {
		return true
	}
	if strings.HasPrefix(path, "/api/v1/jobs/") && strings.HasSuffix(path, "/report") {
		return true
	}
	if path == "/api/v1/history/export" {
		return true
	}
	return false
}
