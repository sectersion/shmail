package presence

import (
	"testing"
	"time"
)

func TestRegistryRevokeCallsCallbackAndRemovesSession(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	reg := NewWithClock(time.Minute, func() time.Time { return now })
	id := reg.Add("oliver", "SHA256:key", "203.0.113.1:2200")
	calls := 0
	reg.SetRevoke(id, func() {
		calls++
		reg.Remove(id)
	})
	if !reg.Revoke(id) {
		t.Fatal("Revoke existing session = false")
	}
	if calls != 1 {
		t.Fatalf("revoke callback calls = %d, want 1", calls)
	}
	if len(reg.List()) != 0 {
		t.Fatalf("sessions after revoke = %+v", reg.List())
	}
	if reg.Revoke(id) {
		t.Fatal("second Revoke should report false")
	}
	if calls != 1 {
		t.Fatalf("callback called twice: %d", calls)
	}
	reg.SetRevoke("missing", func() { t.Fatal("callback for missing session") })
}
