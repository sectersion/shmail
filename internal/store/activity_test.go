package store

import (
	"strings"
	"testing"
	"time"
)

func TestAccountEvents(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	owner, err := s.RegisterOwner("oliver", "oliver", testKey("SHA256:oliver"), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}

	events, err := s.ListAccountEvents(owner.ID, 0)
	if err != nil {
		t.Fatalf("ListAccountEvents: %v", err)
	}
	if len(events) != 1 || events[0].Kind != "account_created" || events[0].Actor != "oliver" {
		t.Fatalf("registration events = %+v", events)
	}

	if err := s.AddAccountEvent(owner.ID, "key_added", "  added\nkey\x1b[31m  ", "oliver\r\n", now.Add(time.Second)); err != nil {
		t.Fatalf("AddAccountEvent: %v", err)
	}
	events, err = s.ListAccountEvents(owner.ID, 0)
	if err != nil {
		t.Fatalf("ListAccountEvents: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("events = %d, want 2", len(events))
	}
	if events[0].Kind != "key_added" || events[0].Detail != "added key" || events[0].Actor != "oliver" {
		t.Fatalf("newest event = %+v", events[0])
	}
	if events[0].CreatedAt != fromUnix(now.Add(time.Second).Unix()) {
		t.Fatalf("created_at = %v", events[0].CreatedAt)
	}

	for i, kind := range []string{"login", "settings_changed", "recovery_generated"} {
		if err := s.AddAccountEvent(owner.ID, kind, strings.Repeat("x", 400), "oliver", now.Add(time.Duration(i+2)*time.Second)); err != nil {
			t.Fatalf("AddAccountEvent %s: %v", kind, err)
		}
	}
	events, err = s.ListAccountEvents(owner.ID, 2)
	if err != nil {
		t.Fatalf("ListAccountEvents limited: %v", err)
	}
	if len(events) != 2 || events[0].Kind != "recovery_generated" || events[1].Kind != "settings_changed" {
		t.Fatalf("limited events = %+v", events)
	}
	if got := len([]rune(events[0].Detail)); got != maxAccountEventDetailRunes {
		t.Fatalf("detail runes = %d, want %d", got, maxAccountEventDetailRunes)
	}

	if err := s.AddAccountEvent(owner.ID, "  ", "no kind", "oliver", now); err == nil {
		t.Fatal("empty event kind should fail")
	}
	if err := s.AddAccountEvent(9999, "login", "ghost", "ghost", now); err == nil {
		t.Fatal("event for missing user should fail")
	}
}

func TestListRecentAccountEvents(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	owner, err := s.RegisterOwner("oliver", "oliver", testKey("SHA256:oliver"), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	maya, err := s.CreateUser("maya", false, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := s.AddAccountEvent(maya.ID, "login", "signed in with ed25519", "maya", now.Add(2*time.Minute)); err != nil {
		t.Fatalf("AddAccountEvent maya: %v", err)
	}
	if err := s.AddAccountEvent(owner.ID, "key_added", "added key laptop", "oliver", now.Add(3*time.Minute)); err != nil {
		t.Fatalf("AddAccountEvent owner: %v", err)
	}
	events, err := s.ListRecentAccountEvents(0)
	if err != nil {
		t.Fatalf("ListRecentAccountEvents: %v", err)
	}
	if len(events) != 3 {
		t.Fatalf("events = %+v, want 3", events)
	}
	if events[0].Username != "oliver" || events[0].Kind != "key_added" || events[1].Username != "maya" || events[1].Kind != "login" || events[2].Username != "oliver" || events[2].Kind != "account_created" {
		t.Fatalf("ordered events = %+v", events)
	}
	limited, err := s.ListRecentAccountEvents(1)
	if err != nil || len(limited) != 1 || limited[0].Kind != "key_added" {
		t.Fatalf("limited events = %+v, %v", limited, err)
	}
}

func TestRegisterWithInviteRecordsEvent(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	owner, err := s.RegisterOwner("oliver", "oliver", testKey("SHA256:oliver"), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	if _, err := s.CreateInvite("SH-7K2Q-9FMA", owner.ID, now, time.Hour); err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	maya, err := s.RegisterWithInvite("SH-7K2Q-9FMA", "maya", testKey("SHA256:maya"), now.Add(time.Minute))
	if err != nil {
		t.Fatalf("RegisterWithInvite: %v", err)
	}
	events, err := s.ListAccountEvents(maya.ID, 0)
	if err != nil || len(events) != 1 {
		t.Fatalf("maya events = %+v, %v", events, err)
	}
	if events[0].Kind != "account_created" || events[0].Actor != "maya" {
		t.Fatalf("maya event = %+v", events[0])
	}
}

func TestRedeemRecoveryCodeRecordsEvent(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	owner, err := s.RegisterOwner("oliver", "oliver", testKey("SHA256:oliver"), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	codes := []string{"AAAA-2222-3333", "BBBB-2222-3333"}
	if err := s.ReplaceRecoveryCodes(owner.ID, owner.ID, codes, now); err != nil {
		t.Fatalf("ReplaceRecoveryCodes: %v", err)
	}
	before, _ := s.ListAccountEvents(owner.ID, 0)

	if _, err := s.RedeemRecoveryCode("oliver", "ZZZZ-2222-3333", testKey("SHA256:bad"), now); err == nil {
		t.Fatal("invalid recovery code should fail")
	}
	afterFail, _ := s.ListAccountEvents(owner.ID, 0)
	if len(afterFail) != len(before) {
		t.Fatalf("failed redeem added an event: before=%d after=%d", len(before), len(afterFail))
	}

	if _, err := s.RedeemRecoveryCode("oliver", codes[0], testKey("SHA256:newkey"), now.Add(time.Minute)); err != nil {
		t.Fatalf("RedeemRecoveryCode: %v", err)
	}
	events, err := s.ListAccountEvents(owner.ID, 1)
	if err != nil || len(events) != 1 {
		t.Fatalf("events after redeem = %+v, %v", events, err)
	}
	if events[0].Kind != "recovery_used" || !strings.Contains(events[0].Detail, "SHA256:newkey") || events[0].Actor != "oliver" {
		t.Fatalf("recovery event = %+v", events[0])
	}

	if _, err := s.RedeemRecoveryCode("oliver", codes[0], testKey("SHA256:again"), now.Add(2*time.Minute)); err == nil {
		t.Fatal("reused recovery code should fail")
	}
	again, _ := s.ListAccountEvents(owner.ID, 0)
	if len(again) != len(events)+len(before) {
		t.Fatalf("used code added an event: got %d, want %d", len(again), len(events)+len(before))
	}
}
