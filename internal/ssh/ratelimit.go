package sshserver

import (
	"net"
	"strings"
	"sync"
	"time"
)

// ConnLimitConfig controls the per-IP SSH connection and auth-failure limits.
type ConnLimitConfig struct {
	MaxConns        int
	ConnWindow      time.Duration
	MaxAuthFailures int
	AuthWindow      time.Duration
	BlockFor        time.Duration
}

// DefaultConnLimitConfig returns conservative per-IP defaults for the public
// SSH endpoint: 30 connections per minute, and a 10-minute block after 8
// failed authentication attempts within 5 minutes.
func DefaultConnLimitConfig() ConnLimitConfig {
	return ConnLimitConfig{
		MaxConns:        30,
		ConnWindow:      time.Minute,
		MaxAuthFailures: 8,
		AuthWindow:      5 * time.Minute,
		BlockFor:        10 * time.Minute,
	}
}

type connWindow struct {
	start time.Time
	count int
}

type authWindow struct {
	start        time.Time
	fails        int
	blockedUntil time.Time
}

// ConnLimiter tracks per-IP connection rates and failed authentication
// attempts in memory. It is safe for concurrent use.
type ConnLimiter struct {
	cfg       ConnLimitConfig
	now       func() time.Time
	mu        sync.Mutex
	conns     map[string]*connWindow
	auths     map[string]*authWindow
	lastPrune time.Time
}

// NewConnLimiter builds a limiter using the wall clock.
func NewConnLimiter(cfg ConnLimitConfig) *ConnLimiter {
	return NewConnLimiterWithClock(cfg, time.Now)
}

// NewConnLimiterWithClock builds a limiter with an injectable clock for tests.
func NewConnLimiterWithClock(cfg ConnLimitConfig, now func() time.Time) *ConnLimiter {
	defaults := DefaultConnLimitConfig()
	if cfg.MaxConns <= 0 {
		cfg.MaxConns = defaults.MaxConns
	}
	if cfg.ConnWindow <= 0 {
		cfg.ConnWindow = defaults.ConnWindow
	}
	if cfg.MaxAuthFailures <= 0 {
		cfg.MaxAuthFailures = defaults.MaxAuthFailures
	}
	if cfg.AuthWindow <= 0 {
		cfg.AuthWindow = defaults.AuthWindow
	}
	if cfg.BlockFor <= 0 {
		cfg.BlockFor = defaults.BlockFor
	}
	if now == nil {
		now = time.Now
	}
	return &ConnLimiter{
		cfg:   cfg,
		now:   now,
		conns: make(map[string]*connWindow),
		auths: make(map[string]*authWindow),
	}
}

// AllowConn records a new connection from remote and reports whether it may
// proceed. Blocked IPs and IPs over the connection window are refused.
func (l *ConnLimiter) AllowConn(remote string) bool {
	ip := normalizeRemote(remote)
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneLocked(now)
	if a, ok := l.auths[ip]; ok && now.Before(a.blockedUntil) {
		return false
	}
	w, ok := l.conns[ip]
	if !ok || now.Sub(w.start) >= l.cfg.ConnWindow || now.Before(w.start) {
		w = &connWindow{start: now}
		l.conns[ip] = w
	}
	if w.count >= l.cfg.MaxConns {
		return false
	}
	w.count++
	return true
}

// Blocked reports whether remote is currently blocked for failed auth.
func (l *ConnLimiter) Blocked(remote string) bool {
	ip := normalizeRemote(remote)
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.auths[ip]
	if !ok {
		return false
	}
	if now.Before(a.blockedUntil) {
		return true
	}
	if !a.blockedUntil.IsZero() && !now.Before(a.blockedUntil) {
		delete(l.auths, ip)
	}
	return false
}

// RecordAuthFailure records one failed authentication attempt from remote.
// It reports true when this failure triggered a new temporary block.
func (l *ConnLimiter) RecordAuthFailure(remote string) bool {
	ip := normalizeRemote(remote)
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneLocked(now)
	a, ok := l.auths[ip]
	if !ok {
		a = &authWindow{start: now}
		l.auths[ip] = a
	}
	if now.Before(a.blockedUntil) {
		return false
	}
	if now.Sub(a.start) >= l.cfg.AuthWindow || now.Before(a.start) {
		a.start = now
		a.fails = 0
	}
	a.fails++
	if a.fails >= l.cfg.MaxAuthFailures {
		a.fails = 0
		a.start = now
		a.blockedUntil = now.Add(l.cfg.BlockFor)
		return true
	}
	return false
}

// RecordAuthSuccess clears accumulated failures for remote after a
// successful authentication.
func (l *ConnLimiter) RecordAuthSuccess(remote string) {
	ip := normalizeRemote(remote)
	l.mu.Lock()
	delete(l.auths, ip)
	l.mu.Unlock()
}

func (l *ConnLimiter) pruneLocked(now time.Time) {
	if len(l.conns)+len(l.auths) < 1024 && now.Sub(l.lastPrune) < time.Minute && !now.Before(l.lastPrune) {
		return
	}
	for ip, w := range l.conns {
		if now.Sub(w.start) >= l.cfg.ConnWindow || now.Before(w.start) {
			delete(l.conns, ip)
		}
	}
	for ip, a := range l.auths {
		if !a.blockedUntil.IsZero() {
			if now.Before(a.blockedUntil) {
				continue
			}
			delete(l.auths, ip)
			continue
		}
		if now.Sub(a.start) >= l.cfg.AuthWindow || now.Before(a.start) {
			delete(l.auths, ip)
		}
	}
	l.lastPrune = now
}

func normalizeRemote(remote string) string {
	remote = strings.TrimSpace(remote)
	if remote == "" {
		return "unknown"
	}
	if host, _, err := net.SplitHostPort(remote); err == nil && host != "" {
		return host
	}
	return remote
}

func remoteHost(addr net.Addr) string {
	if addr == nil {
		return "unknown"
	}
	if tcp, ok := addr.(*net.TCPAddr); ok && tcp != nil && tcp.IP != nil {
		return tcp.IP.String()
	}
	return normalizeRemote(addr.String())
}
