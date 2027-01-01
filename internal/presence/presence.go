// Package presence tracks live SSH sessions in memory so `who@`, chat
// member markers, and idle/away state can reflect who is actually connected.
package presence

import (
	"crypto/rand"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sectersion/shmail/internal/mail"
)

// DefaultIdleAfter is how long a session must go without input before it is
// reported as idle.
const DefaultIdleAfter = 2 * time.Minute

// Info is one live session snapshot.
type Info struct {
	ID          string
	Username    string
	Fingerprint string
	RemoteAddr  string
	ConnectedAt time.Time
	LastActive  time.Time
	ChatChannel string
	Away        string
	Idle        bool
	IdleFor     time.Duration
}

// User is an aggregated presence view for one account.
type User struct {
	Username    string
	Sessions    int
	ConnectedAt time.Time
	Idle        bool
	IdleFor     time.Duration
	Away        string
	Channels    []string
}

type entry struct {
	id          string
	username    string
	fingerprint string
	remote      string
	connectedAt time.Time
	lastActive  time.Time
	chatChannel string
	away        string
	revoke      func()
}

// Registry is a concurrency-safe in-memory session registry.
type Registry struct {
	mu        sync.RWMutex
	idleAfter time.Duration
	now       func() time.Time
	nextID    atomic.Uint64
	sessions  map[string]*entry
}

// New builds a registry using the wall clock.
func New(idleAfter time.Duration) *Registry {
	return NewWithClock(idleAfter, time.Now)
}

// NewWithClock builds a registry with an injectable clock for tests.
func NewWithClock(idleAfter time.Duration, now func() time.Time) *Registry {
	if idleAfter <= 0 {
		idleAfter = DefaultIdleAfter
	}
	if now == nil {
		now = time.Now
	}
	return &Registry{
		idleAfter: idleAfter,
		now:       now,
		sessions:  make(map[string]*entry),
	}
}

// Add registers a live session and returns its ID.
func (r *Registry) Add(username, fingerprint, remote string) string {
	now := r.now()
	id := newSessionID(r.nextID.Add(1))
	r.mu.Lock()
	r.sessions[id] = &entry{
		id:          id,
		username:    strings.TrimSpace(username),
		fingerprint: strings.TrimSpace(fingerprint),
		remote:      strings.TrimSpace(remote),
		connectedAt: now,
		lastActive:  now,
	}
	r.mu.Unlock()
	return id
}

func newSessionID(n uint64) string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return time.Now().Format("20060102150405") + "-" + strconv.FormatUint(n, 10)
}

// Remove drops a session. Removing an unknown ID is a no-op.
func (r *Registry) Remove(id string) {
	r.mu.Lock()
	delete(r.sessions, id)
	r.mu.Unlock()
}

// SetRevoke installs the callback used to disconnect a live session. It is a
// no-op if the session already ended.
func (r *Registry) SetRevoke(id string, fn func()) {
	r.mu.Lock()
	if e, ok := r.sessions[id]; ok {
		e.revoke = fn
	}
	r.mu.Unlock()
}

// Revoke disconnects a live session by removing it from the registry and
// invoking its revoke callback outside the lock. It reports whether the
// session was present.
func (r *Registry) Revoke(id string) bool {
	r.mu.Lock()
	e, ok := r.sessions[id]
	if !ok {
		r.mu.Unlock()
		return false
	}
	delete(r.sessions, id)
	fn := e.revoke
	r.mu.Unlock()
	if fn != nil {
		fn()
	}
	return true
}

// RevokeByFingerprintExcept disconnects live sessions authenticated with fp,
// skipping exceptID (the session performing the action). It returns how many
// sessions were removed.
func (r *Registry) RevokeByFingerprintExcept(fp, exceptID string) int {
	fp = strings.TrimSpace(fp)
	if fp == "" {
		return 0
	}
	return r.revokeMatching(func(e *entry) bool {
		return e.id != exceptID && e.fingerprint == fp
	})
}

// RevokeUserExcept disconnects every live session for username except
// exceptID. It returns how many sessions were removed.
func (r *Registry) RevokeUserExcept(username, exceptID string) int {
	username = strings.TrimSpace(username)
	if username == "" {
		return 0
	}
	return r.revokeMatching(func(e *entry) bool {
		return e.id != exceptID && e.username == username
	})
}

func (r *Registry) revokeMatching(match func(*entry) bool) int {
	r.mu.Lock()
	var fns []func()
	count := 0
	for id, e := range r.sessions {
		if !match(e) {
			continue
		}
		delete(r.sessions, id)
		count++
		if e.revoke != nil {
			fns = append(fns, e.revoke)
		}
	}
	r.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
	return count
}

// Touch records activity for a session.
func (r *Registry) Touch(id string) {
	if id == "" {
		return
	}
	now := r.now()
	r.mu.Lock()
	if e, ok := r.sessions[id]; ok {
		e.lastActive = now
	}
	r.mu.Unlock()
}

// SetAway sets or clears a session's away message. Away text is sanitized and
// capped so it is safe to render in every TUI and public endpoint.
func (r *Registry) SetAway(id, message string) {
	message = strings.TrimSpace(mail.SanitizeHeader(message))
	if runes := []rune(message); len(runes) > 120 {
		message = strings.TrimSpace(string(runes[:120]))
	}
	r.mu.Lock()
	if e, ok := r.sessions[id]; ok {
		e.away = message
	}
	r.mu.Unlock()
}

// SetChatChannel records the channel a session is currently viewing.
func (r *Registry) SetChatChannel(id, channel string) {
	r.mu.Lock()
	if e, ok := r.sessions[id]; ok {
		e.chatChannel = strings.TrimSpace(channel)
	}
	r.mu.Unlock()
}

// List returns every live session sorted by username then connection time.
func (r *Registry) List() []Info {
	now := r.now()
	r.mu.RLock()
	out := make([]Info, 0, len(r.sessions))
	for _, e := range r.sessions {
		out = append(out, r.infoLocked(e, now))
	}
	r.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Username != out[j].Username {
			return out[i].Username < out[j].Username
		}
		if !out[i].ConnectedAt.Equal(out[j].ConnectedAt) {
			return out[i].ConnectedAt.Before(out[j].ConnectedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (r *Registry) infoLocked(e *entry, now time.Time) Info {
	idleFor := now.Sub(e.lastActive)
	if idleFor < 0 {
		idleFor = 0
	}
	return Info{
		ID:          e.id,
		Username:    e.username,
		Fingerprint: e.fingerprint,
		RemoteAddr:  e.remote,
		ConnectedAt: e.connectedAt,
		LastActive:  e.lastActive,
		ChatChannel: e.chatChannel,
		Away:        e.away,
		Idle:        idleFor >= r.idleAfter,
		IdleFor:     idleFor,
	}
}

// UserStatus returns the aggregated presence view for a username.
func (r *Registry) UserStatus(username string) User {
	username = strings.TrimSpace(username)
	now := r.now()
	r.mu.RLock()
	defer r.mu.RUnlock()
	u := User{Username: username}
	channels := make(map[string]struct{})
	allIdle := true
	maxLast := time.Time{}
	for _, e := range r.sessions {
		if e.username != username {
			continue
		}
		u.Sessions++
		if u.ConnectedAt.IsZero() || e.connectedAt.Before(u.ConnectedAt) {
			u.ConnectedAt = e.connectedAt
		}
		if e.away != "" && u.Away == "" {
			u.Away = e.away
		}
		if e.chatChannel != "" {
			channels[e.chatChannel] = struct{}{}
		}
		if e.lastActive.After(maxLast) {
			maxLast = e.lastActive
		}
		idleFor := now.Sub(e.lastActive)
		if idleFor < r.idleAfter {
			allIdle = false
		}
	}
	if u.Sessions == 0 {
		return u
	}
	u.Idle = allIdle
	if allIdle {
		u.IdleFor = now.Sub(maxLast)
		if u.IdleFor < 0 {
			u.IdleFor = 0
		}
	}
	u.Channels = make([]string, 0, len(channels))
	for ch := range channels {
		u.Channels = append(u.Channels, ch)
	}
	sort.Strings(u.Channels)
	return u
}

// Users returns aggregated presence for every connected account, sorted by
// username.
func (r *Registry) Users() []User {
	now := r.now()
	r.mu.RLock()
	byUser := make(map[string]*User)
	channels := make(map[string]map[string]struct{})
	allIdle := make(map[string]bool)
	maxLast := make(map[string]time.Time)
	for _, e := range r.sessions {
		u, ok := byUser[e.username]
		if !ok {
			u = &User{Username: e.username}
			byUser[e.username] = u
			channels[e.username] = make(map[string]struct{})
			allIdle[e.username] = true
		}
		u.Sessions++
		if u.ConnectedAt.IsZero() || e.connectedAt.Before(u.ConnectedAt) {
			u.ConnectedAt = e.connectedAt
		}
		if e.away != "" && u.Away == "" {
			u.Away = e.away
		}
		if e.chatChannel != "" {
			channels[e.username][e.chatChannel] = struct{}{}
		}
		if e.lastActive.After(maxLast[e.username]) {
			maxLast[e.username] = e.lastActive
		}
		if now.Sub(e.lastActive) < r.idleAfter {
			allIdle[e.username] = false
		}
	}
	r.mu.RUnlock()

	out := make([]User, 0, len(byUser))
	for name, u := range byUser {
		u.Idle = allIdle[name]
		if u.Idle {
			u.IdleFor = now.Sub(maxLast[name])
			if u.IdleFor < 0 {
				u.IdleFor = 0
			}
		}
		for ch := range channels[name] {
			u.Channels = append(u.Channels, ch)
		}
		sort.Strings(u.Channels)
		out = append(out, *u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return out
}
