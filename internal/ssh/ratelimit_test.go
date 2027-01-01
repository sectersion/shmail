package sshserver

import (
	"net"
	"testing"
	"time"
)

func TestConnLimiterAllowConnWindowAndReset(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	cfg := ConnLimitConfig{
		MaxConns:        2,
		ConnWindow:      time.Minute,
		MaxAuthFailures: 3,
		AuthWindow:      5 * time.Minute,
		BlockFor:        10 * time.Minute,
	}
	l := NewConnLimiterWithClock(cfg, func() time.Time { return now })

	if !l.AllowConn("203.0.113.5:1111") {
		t.Fatal("first connection should be allowed")
	}
	if !l.AllowConn("203.0.113.5:2222") {
		t.Fatal("second connection should be allowed")
	}
	if l.AllowConn("203.0.113.5:3333") {
		t.Fatal("third connection in the same window should be denied")
	}
	if !l.AllowConn("203.0.113.6:1111") {
		t.Fatal("another address should have its own window")
	}

	now = now.Add(time.Minute)
	if !l.AllowConn("203.0.113.5:4444") {
		t.Fatal("connection after the window should be allowed")
	}
}

func TestConnLimiterAuthFailuresBlockAndExpire(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	cfg := ConnLimitConfig{
		MaxConns:        10,
		ConnWindow:      time.Minute,
		MaxAuthFailures: 3,
		AuthWindow:      5 * time.Minute,
		BlockFor:        10 * time.Minute,
	}
	l := NewConnLimiterWithClock(cfg, func() time.Time { return now })
	ip := "203.0.113.9:5555"

	if l.RecordAuthFailure(ip) {
		t.Fatal("first failure should not block")
	}
	if l.RecordAuthFailure(ip) {
		t.Fatal("second failure should not block")
	}
	if !l.RecordAuthFailure(ip) {
		t.Fatal("third failure should trigger a block")
	}
	if !l.Blocked(ip) || !l.Blocked("203.0.113.9:6666") {
		t.Fatal("address should be blocked regardless of port")
	}
	if l.AllowConn(ip) {
		t.Fatal("blocked address should not be allowed to connect")
	}
	if !l.AllowConn("203.0.113.10:5555") {
		t.Fatal("other addresses should not be blocked")
	}
	if l.RecordAuthFailure(ip) {
		t.Fatal("failure while blocked should not report a new block")
	}

	now = now.Add(10 * time.Minute)
	if l.Blocked(ip) {
		t.Fatal("block should expire after BlockFor")
	}
	if !l.AllowConn(ip) {
		t.Fatal("address should connect after the block expires")
	}
	if l.RecordAuthFailure(ip) {
		t.Fatal("failure counter should reset after the block")
	}
}

func TestConnLimiterAuthFailureWindowAndSuccessReset(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	cfg := ConnLimitConfig{
		MaxConns:        10,
		ConnWindow:      time.Minute,
		MaxAuthFailures: 3,
		AuthWindow:      5 * time.Minute,
		BlockFor:        10 * time.Minute,
	}
	l := NewConnLimiterWithClock(cfg, func() time.Time { return now })
	ip := "203.0.113.11:1234"

	l.RecordAuthFailure(ip)
	l.RecordAuthFailure(ip)
	now = now.Add(6 * time.Minute)
	if l.RecordAuthFailure(ip) {
		t.Fatal("failures outside AuthWindow should not accumulate")
	}

	l.RecordAuthFailure(ip)
	l.RecordAuthSuccess(ip)
	l.RecordAuthFailure(ip)
	if l.Blocked(ip) {
		t.Fatal("successful auth should reset accumulated failures")
	}
}

func TestNormalizeRemoteAndRemoteHost(t *testing.T) {
	cases := map[string]string{
		"203.0.113.5:1111":    "203.0.113.5",
		"[2001:db8::1]:2222":  "2001:db8::1",
		"2001:db8::1":         "2001:db8::1",
		" 203.0.113.5:1111  ": "203.0.113.5",
		"":                    "unknown",
	}
	for in, want := range cases {
		if got := normalizeRemote(in); got != want {
			t.Fatalf("normalizeRemote(%q) = %q, want %q", in, got, want)
		}
	}
	if got := remoteHost(nil); got != "unknown" {
		t.Fatalf("remoteHost(nil) = %q", got)
	}
	if got := remoteHost(&net.TCPAddr{IP: net.ParseIP("203.0.113.5"), Port: 2222}); got != "203.0.113.5" {
		t.Fatalf("remoteHost(TCPAddr) = %q", got)
	}
	if got := remoteHost(addrString("203.0.113.7:2222")); got != "203.0.113.7" {
		t.Fatalf("remoteHost(addrString) = %q", got)
	}
}

type addrString string

func (a addrString) Network() string { return "tcp" }
func (a addrString) String() string  { return string(a) }
