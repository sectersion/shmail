package store

import (
	"errors"
	"testing"
	"time"
)

func TestDeleteUserCascadesAndKeepsInvitesUsed(t *testing.T) {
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
	if err := s.AddRecoveryCode(maya.ID, owner.ID, "AAAA-2222-3333", now); err != nil {
		t.Fatalf("AddRecoveryCode: %v", err)
	}
	if err := s.UpdateUserSettings(maya.ID, UserSettings{DisplayName: "Maya", Signature: "sig"}); err != nil {
		t.Fatalf("UpdateUserSettings: %v", err)
	}
	if _, err := s.SaveDraft(Draft{UserID: maya.ID, Mode: "new", Subject: "draft", Body: "hi"}, now); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	if err := s.BlockSender(maya.ID, "spam@evil.test", now); err != nil {
		t.Fatalf("BlockSender: %v", err)
	}
	th, err := s.InsertThread(maya.ID, "hello", []string{"maya@x.dev", "a@b.dev"}, now)
	if err != nil {
		t.Fatalf("InsertThread: %v", err)
	}
	if _, err := s.InsertMessage(Message{
		ThreadID: th.ID, UserID: maya.ID, Direction: "in", FromAddr: "a@b.dev",
		Subject: "hello", BodyText: "hi", CreatedAt: now,
	}); err != nil {
		t.Fatalf("InsertMessage: %v", err)
	}
	// Even if a non-owner somehow created an invite or recovery code, deleting
	// the account must not trip foreign keys.
	if _, err := s.CreateInvite("SH-MAYA-2345", maya.ID, now, time.Hour); err != nil {
		t.Fatalf("CreateInvite by maya: %v", err)
	}
	if err := s.AddRecoveryCode(owner.ID, maya.ID, "BBBB-2222-3333", now); err != nil {
		t.Fatalf("AddRecoveryCode by maya: %v", err)
	}

	if err := s.DeleteUser(maya.ID); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	if _, err := s.UserByUsername("maya"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("maya after delete = %v, want ErrNotFound", err)
	}
	for _, q := range []struct {
		name  string
		query string
	}{
		{"ssh_keys", `SELECT COUNT(*) FROM ssh_keys WHERE user_id = ?`},
		{"threads", `SELECT COUNT(*) FROM threads WHERE user_id = ?`},
		{"messages", `SELECT COUNT(*) FROM messages WHERE user_id = ?`},
		{"drafts", `SELECT COUNT(*) FROM drafts WHERE user_id = ?`},
		{"blocked_senders", `SELECT COUNT(*) FROM blocked_senders WHERE user_id = ?`},
		{"recovery_codes", `SELECT COUNT(*) FROM recovery_codes WHERE user_id = ? OR created_by = ?`},
		{"account_events", `SELECT COUNT(*) FROM account_events WHERE user_id = ?`},
	} {
		var n int
		args := []any{maya.ID}
		if q.name == "recovery_codes" {
			args = append(args, maya.ID)
		}
		if err := s.DB().QueryRow(q.query, args...).Scan(&n); err != nil {
			t.Fatalf("%s count: %v", q.name, err)
		}
		if n != 0 {
			t.Errorf("%s rows after delete = %d, want 0", q.name, n)
		}
	}
	if _, err := s.UserByUsername("oliver"); err != nil {
		t.Fatalf("owner after delete: %v", err)
	}

	// The invite used by maya stays consumed even though used_by is cleared.
	var usedBy *int64
	var usedAt *int64
	if err := s.DB().QueryRow(`SELECT used_by, used_at FROM invites WHERE code = 'SH-7K2Q-9FMA'`).Scan(&usedBy, &usedAt); err != nil {
		t.Fatalf("lookup used invite: %v", err)
	}
	if usedBy != nil || usedAt == nil {
		t.Fatalf("used invite after delete = used_by %v, used_at %v", usedBy, usedAt)
	}
	if err := s.CheckInvite("SH-7K2Q-9FMA", now.Add(2*time.Minute)); !errors.Is(err, ErrInviteUsed) {
		t.Fatalf("CheckInvite after delete = %v, want ErrInviteUsed", err)
	}
	// The invite maya created is revoked.
	if err := s.CheckInvite("SH-MAYA-2345", now.Add(2*time.Minute)); !errors.Is(err, ErrInviteNotFound) {
		t.Fatalf("maya invite after delete = %v, want ErrInviteNotFound", err)
	}
}

func TestDeleteUserRefusesOwnerAndMissing(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	owner, err := s.RegisterOwner("oliver", "oliver", testKey("SHA256:oliver"), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	if err := s.DeleteUser(owner.ID); !errors.Is(err, ErrOwnerDelete) {
		t.Fatalf("DeleteUser(owner) = %v, want ErrOwnerDelete", err)
	}
	if _, err := s.UserByUsername("oliver"); err != nil {
		t.Fatalf("owner should remain after refused delete: %v", err)
	}
	if err := s.DeleteUser(9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteUser(missing) = %v, want ErrNotFound", err)
	}
}
