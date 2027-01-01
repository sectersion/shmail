package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sectersion/shmail/internal/mail"
)

func TestRemoveKeyRenameAndLastUsed(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0)
	u, err := s.CreateUser("maya", false, now)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := s.AddKey(u.ID, testKey("SHA256:one"), now); err != nil {
		t.Fatalf("AddKey one: %v", err)
	}
	keys, err := s.ListKeys(u.ID)
	if err != nil || len(keys) != 1 {
		t.Fatalf("ListKeys = %+v, %v", keys, err)
	}
	oneID := keys[0].ID

	if err := s.RemoveKey(u.ID, oneID); !errors.Is(err, ErrLastKey) {
		t.Fatalf("RemoveKey(last) = %v, want ErrLastKey", err)
	}
	if err := s.RemoveKey(u.ID+99, oneID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RemoveKey(other user) = %v, want ErrNotFound", err)
	}

	if err := s.AddKey(u.ID, testKey("SHA256:two"), now.Add(time.Minute)); err != nil {
		t.Fatalf("AddKey two: %v", err)
	}
	if err := s.UpdateKeyComment(u.ID, oneID, "laptop"); err != nil {
		t.Fatalf("UpdateKeyComment: %v", err)
	}
	if err := s.UpdateKeyComment(u.ID, 9999, "ghost"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateKeyComment missing = %v, want ErrNotFound", err)
	}
	usedAt := now.Add(2 * time.Minute)
	if err := s.TouchKeyLastUsed("maya", "SHA256:one", usedAt); err != nil {
		t.Fatalf("TouchKeyLastUsed: %v", err)
	}
	keys, err = s.ListKeys(u.ID)
	if err != nil || len(keys) != 2 {
		t.Fatalf("ListKeys after add = %+v, %v", keys, err)
	}
	if keys[0].Comment != "laptop" {
		t.Fatalf("comment = %q, want laptop", keys[0].Comment)
	}
	if keys[0].LastUsedAt == nil || !keys[0].LastUsedAt.Equal(usedAt) {
		t.Fatalf("LastUsedAt = %v, want %v", keys[0].LastUsedAt, usedAt)
	}
	if keys[1].LastUsedAt != nil {
		t.Fatalf("unused key LastUsedAt = %v, want nil", keys[1].LastUsedAt)
	}

	if err := s.RemoveKey(u.ID, oneID); err != nil {
		t.Fatalf("RemoveKey with backup: %v", err)
	}
	keys, _ = s.ListKeys(u.ID)
	if len(keys) != 1 || keys[0].Fingerprint != "SHA256:two" {
		t.Fatalf("keys after remove = %+v", keys)
	}
	if err := s.RemoveKey(u.ID, oneID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RemoveKey gone = %v, want ErrNotFound", err)
	}
}

func TestRecoveryCodesLifecycle(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0)
	owner, err := s.CreateUser("oliver", true, now)
	if err != nil {
		t.Fatalf("CreateUser owner: %v", err)
	}
	maya, err := s.CreateUser("maya", false, now)
	if err != nil {
		t.Fatalf("CreateUser maya: %v", err)
	}
	if err := s.AddKey(maya.ID, testKey("SHA256:maya-old"), now); err != nil {
		t.Fatalf("AddKey: %v", err)
	}

	codes := []string{
		"AAAA-2222-3333", "BBBB-2222-3333", "CCCC-2222-3333", "DDDD-2222-3333",
		"EEEE-2222-3333", "FFFF-2222-3333", "GGGG-2222-3333", "HHHH-2222-3333",
	}
	if err := s.ReplaceRecoveryCodes(maya.ID, maya.ID, codes, now); err != nil {
		t.Fatalf("ReplaceRecoveryCodes: %v", err)
	}
	if n, err := s.RecoveryCodeCount(maya.ID); err != nil || n != len(codes) {
		t.Fatalf("RecoveryCodeCount = %d, %v", n, err)
	}
	var plain int
	if err := s.DB().QueryRow(`SELECT COUNT(*) FROM recovery_codes WHERE code_hash = ?`, codes[0]).Scan(&plain); err != nil {
		t.Fatalf("query plaintext: %v", err)
	}
	if plain != 0 {
		t.Fatal("plaintext recovery code must never be stored")
	}
	var hash string
	if err := s.DB().QueryRow(`SELECT code_hash FROM recovery_codes WHERE code_hash = ?`, mail.HashRecoveryCode(codes[0])).Scan(&hash); err != nil {
		t.Fatalf("stored hash missing: %v", err)
	}
	if hash != mail.HashRecoveryCode(codes[0]) || len(hash) != 64 {
		t.Fatalf("stored hash = %q", hash)
	}

	if _, err := s.RedeemRecoveryCode("maya", "ZZZZ-2222-3333", testKey("SHA256:maya-new"), now); !errors.Is(err, ErrRecoveryInvalid) {
		t.Fatalf("invalid code = %v, want ErrRecoveryInvalid", err)
	}
	// Redeeming with an already-enrolled key fails without burning the code.
	if _, err := s.RedeemRecoveryCode("maya", codes[0], testKey("SHA256:maya-old"), now); !errors.Is(err, ErrKeyExists) {
		t.Fatalf("existing key redeem = %v, want ErrKeyExists", err)
	}
	if n, _ := s.RecoveryCodeCount(maya.ID); n != len(codes) {
		t.Fatalf("failed redeem burned a code: count=%d", n)
	}

	u, err := s.RedeemRecoveryCode("maya", codes[0], testKey("SHA256:maya-new"), now.Add(time.Minute))
	if err != nil {
		t.Fatalf("RedeemRecoveryCode: %v", err)
	}
	if u.Username != "maya" {
		t.Fatalf("recovered user = %+v", u)
	}
	if ok, _ := s.KeyBelongsTo("maya", "SHA256:maya-new"); !ok {
		t.Fatal("recovery key was not enrolled")
	}
	if n, _ := s.RecoveryCodeCount(maya.ID); n != len(codes)-1 {
		t.Fatalf("count after redeem = %d, want %d", n, len(codes)-1)
	}
	if _, err := s.RedeemRecoveryCode("maya", codes[0], testKey("SHA256:maya-third"), now.Add(2*time.Minute)); !errors.Is(err, ErrRecoveryUsed) {
		t.Fatalf("reused code = %v, want ErrRecoveryUsed", err)
	}
	if _, err := s.RedeemRecoveryCode("nobody", codes[1], testKey("SHA256:ghost"), now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing user = %v, want ErrNotFound", err)
	}
	var usedKey string
	if err := s.DB().QueryRow(`SELECT used_key_fp FROM recovery_codes WHERE code_hash = ?`, mail.HashRecoveryCode(codes[0])).Scan(&usedKey); err != nil {
		t.Fatalf("used_key_fp: %v", err)
	}
	if usedKey != "SHA256:maya-new" {
		t.Fatalf("used_key_fp = %q", usedKey)
	}

	// Replacing codes revokes the unused ones but keeps used rows.
	fresh := []string{"JJJJ-2222-3333", "KKKK-2222-3333"}
	if err := s.ReplaceRecoveryCodes(maya.ID, owner.ID, fresh, now.Add(3*time.Minute)); err != nil {
		t.Fatalf("ReplaceRecoveryCodes fresh: %v", err)
	}
	if n, _ := s.RecoveryCodeCount(maya.ID); n != len(fresh) {
		t.Fatalf("count after replace = %d, want %d", n, len(fresh))
	}
	if _, err := s.RedeemRecoveryCode("maya", codes[1], testKey("SHA256:maya-revoked"), now.Add(4*time.Minute)); !errors.Is(err, ErrRecoveryInvalid) {
		t.Fatalf("revoked code = %v, want ErrRecoveryInvalid", err)
	}
	if _, err := s.RedeemRecoveryCode("maya", fresh[0], testKey("SHA256:maya-fresh"), now.Add(4*time.Minute)); err != nil {
		t.Fatalf("fresh code redeem: %v", err)
	}
	var total int
	if err := s.DB().QueryRow(`SELECT COUNT(*) FROM recovery_codes WHERE user_id = ?`, maya.ID).Scan(&total); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if total != 3 {
		t.Fatalf("recovery rows = %d, want 3 (1 used old + 1 unused fresh + 1 used fresh)", total)
	}

	// Owner-minted codes are stored as additional one-time codes.
	if err := s.AddRecoveryCode(maya.ID, owner.ID, "LLLL-2222-3333", now.Add(5*time.Minute)); err != nil {
		t.Fatalf("AddRecoveryCode: %v", err)
	}
	if _, err := s.RedeemRecoveryCode("maya", "LLLL-2222-3333", testKey("SHA256:maya-admin"), now.Add(6*time.Minute)); err != nil {
		t.Fatalf("admin code redeem: %v", err)
	}
	var createdBy int64
	if err := s.DB().QueryRow(`SELECT created_by FROM recovery_codes WHERE code_hash = ?`, mail.HashRecoveryCode("LLLL-2222-3333")).Scan(&createdBy); err != nil {
		t.Fatalf("created_by: %v", err)
	}
	if createdBy != owner.ID {
		t.Fatalf("created_by = %d, want owner %d", createdBy, owner.ID)
	}
}

func TestListUsersSummaries(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0)
	owner, _ := s.CreateUser("oliver", true, now)
	maya, _ := s.CreateUser("maya", false, now.Add(time.Minute))
	if err := s.AddKey(owner.ID, testKey("SHA256:oliver"), now); err != nil {
		t.Fatalf("AddKey: %v", err)
	}
	if err := s.AddKey(maya.ID, testKey("SHA256:maya"), now); err != nil {
		t.Fatalf("AddKey: %v", err)
	}
	if err := s.ReplaceRecoveryCodes(maya.ID, maya.ID, []string{"AAAA-2222-3333", "BBBB-2222-3333"}, now); err != nil {
		t.Fatalf("ReplaceRecoveryCodes: %v", err)
	}
	users, err := s.ListUsers()
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	if len(users) != 2 {
		t.Fatalf("ListUsers = %+v", users)
	}
	if users[0].Username != "oliver" || !users[0].IsOwner || users[0].KeyCount != 1 || users[0].RecoveryCount != 0 {
		t.Fatalf("owner summary = %+v", users[0])
	}
	if users[1].Username != "maya" || users[1].IsOwner || users[1].KeyCount != 1 || users[1].RecoveryCount != 2 {
		t.Fatalf("maya summary = %+v", users[1])
	}
	if !strings.EqualFold(users[1].CreatedAt.Format(time.RFC3339), now.Add(time.Minute).UTC().Format(time.RFC3339)) {
		t.Fatalf("maya created = %v", users[1].CreatedAt)
	}
}
