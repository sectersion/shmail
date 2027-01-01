package main

import (
	"testing"

	"github.com/sectersion/shmail/internal/tui"
)

func TestBackendSettingsNotificationsPreference(t *testing.T) {
	_, _, b := newOutboundBackend(t, nil, "")
	if err := b.SaveSettings(tui.SettingsInfo{NotificationsOff: true}); err != nil {
		t.Fatalf("SaveSettings notifications off: %v", err)
	}
	got, err := b.Settings()
	if err != nil || !got.NotificationsOff {
		t.Fatalf("Settings notifications off = %+v, %v", got, err)
	}
	if err := b.SaveSettings(tui.SettingsInfo{}); err != nil {
		t.Fatalf("SaveSettings notifications on: %v", err)
	}
	got, err = b.Settings()
	if err != nil || got.NotificationsOff {
		t.Fatalf("Settings notifications on = %+v, %v", got, err)
	}
}
