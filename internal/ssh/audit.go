package sshserver

import (
	"strings"
	"sync"
	"time"

	"github.com/sectersion/shmail/internal/mail"
)

const maxAuthIncidents = 100

// AuthIncident is one suspicious SSH authentication or connection event kept
// in memory for the owner's read-only audit console.
type AuthIncident struct {
	Remote      string
	User        string
	Fingerprint string
	Reason      string
	At          time.Time
	Blocked     bool
}

var authAudit = struct {
	mu    sync.Mutex
	items []AuthIncident
}{}

// RecordAuthIncident appends one suspicious auth event to the bounded
// in-memory ring. Values are sanitized and capped before display.
func RecordAuthIncident(remote, user, fingerprint, reason string, blocked bool) {
	clean := func(s string, max int) string {
		s = strings.TrimSpace(mail.SanitizeHeader(s))
		if r := []rune(s); len(r) > max {
			s = strings.TrimSpace(string(r[:max]))
		}
		return s
	}
	ev := AuthIncident{
		Remote:      clean(remote, 80),
		User:        clean(user, 64),
		Fingerprint: clean(fingerprint, 120),
		Reason:      clean(reason, 80),
		At:          time.Now(),
		Blocked:     blocked,
	}
	if ev.Remote == "" {
		ev.Remote = "unknown"
	}
	authAudit.mu.Lock()
	authAudit.items = append(authAudit.items, ev)
	if len(authAudit.items) > maxAuthIncidents {
		authAudit.items = authAudit.items[len(authAudit.items)-maxAuthIncidents:]
	}
	authAudit.mu.Unlock()
}

// RecentAuthIncidents returns suspicious auth events newest first, up to limit
// rows (default 20, capped at 100).
func RecentAuthIncidents(limit int) []AuthIncident {
	if limit <= 0 {
		limit = 20
	}
	if limit > maxAuthIncidents {
		limit = maxAuthIncidents
	}
	authAudit.mu.Lock()
	defer authAudit.mu.Unlock()
	n := len(authAudit.items)
	if n > limit {
		n = limit
	}
	out := make([]AuthIncident, 0, n)
	for i := len(authAudit.items) - 1; i >= 0 && len(out) < n; i-- {
		out = append(out, authAudit.items[i])
	}
	return out
}

// ResetAuthIncidents clears the in-memory ring. Intended for tests and local
// demos that need a deterministic audit view.
func ResetAuthIncidents() {
	authAudit.mu.Lock()
	authAudit.items = nil
	authAudit.mu.Unlock()
}
