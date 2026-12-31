package store

import (
	"errors"
	"testing"
	"time"
)

func testKey(fp string) KeyInput {
	return KeyInput{
		Fingerprint: fp,
		PublicKey:   "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI" + fp,
		KeyType:     "ssh-ed25519",
		Comment:     "test@example",
	}
}

func TestUsers(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0)

	u, err := s.CreateUser("oliver", true, now)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if !u.IsOwner || u.Username != "oliver" || !u.CreatedAt.Equal(now) {
		t.Fatalf("created user = %+v", u)
	}
	if _, err := s.CreateUser("oliver", false, now); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("duplicate CreateUser = %v, want ErrUsernameTaken", err)
	}

	got, err := s.UserByUsername("oliver")
	if err != nil {
		t.Fatalf("UserByUsername: %v", err)
	}
	if got.ID != u.ID || !got.IsOwner {
		t.Fatalf("UserByUsername = %+v", got)
	}
	if _, err := s.UserByUsername("nobody"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing user = %v, want ErrNotFound", err)
	}

	if taken, err := s.UsernameTaken("oliver"); err != nil || !taken {
		t.Fatalf("UsernameTaken(oliver) = %v, %v", taken, err)
	}
	if taken, err := s.UsernameTaken("maya"); err != nil || taken {
		t.Fatalf("UsernameTaken(maya) = %v, %v", taken, err)
	}
	if n, err := s.CountUsers(); err != nil || n != 1 {
		t.Fatalf("CountUsers = %d, %v", n, err)
	}
}

func TestKeys(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0)
	oliver, err := s.CreateUser("oliver", true, now)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	maya, err := s.CreateUser("maya", false, now)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	if err := s.AddKey(oliver.ID, testKey("SHA256:oliver"), now); err != nil {
		t.Fatalf("AddKey: %v", err)
	}
	if err := s.AddKey(maya.ID, testKey("SHA256:oliver"), now); !errors.Is(err, ErrKeyExists) {
		t.Fatalf("duplicate AddKey = %v, want ErrKeyExists", err)
	}
	if err := s.AddKey(9999, testKey("SHA256:ghost"), now); err == nil {
		t.Fatal("AddKey for missing user should fail")
	}

	if ok, err := s.KeyBelongsTo("oliver", "SHA256:oliver"); err != nil || !ok {
		t.Fatalf("KeyBelongsTo(oliver) = %v, %v", ok, err)
	}
	if ok, err := s.KeyBelongsTo("maya", "SHA256:oliver"); err != nil || ok {
		t.Fatalf("KeyBelongsTo(maya) = %v, %v", ok, err)
	}
	if ok, err := s.KeyBelongsTo("oliver", "SHA256:nope"); err != nil || ok {
		t.Fatalf("KeyBelongsTo(unknown key) = %v, %v", ok, err)
	}

	if err := s.AddKey(maya.ID, testKey("SHA256:maya"), now.Add(time.Minute)); err != nil {
		t.Fatalf("AddKey maya: %v", err)
	}
	keys, err := s.ListKeys(maya.ID)
	if err != nil {
		t.Fatalf("ListKeys: %v", err)
	}
	if len(keys) != 1 || keys[0].Fingerprint != "SHA256:maya" || keys[0].KeyType != "ssh-ed25519" || keys[0].Comment != "test@example" {
		t.Fatalf("ListKeys = %+v", keys)
	}
	if owner, err := s.KeyOwner("SHA256:maya"); err != nil || owner != "maya" {
		t.Fatalf("KeyOwner = %q, %v", owner, err)
	}
	if _, err := s.KeyOwner("SHA256:nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("KeyOwner missing = %v, want ErrNotFound", err)
	}
}

func TestInviteChecks(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0)
	oliver, _ := s.CreateUser("oliver", true, now)
	maya, _ := s.CreateUser("maya", false, now)

	inv, err := s.CreateInvite("SH-7K2Q-9FMA", oliver.ID, now, 15*time.Minute)
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	if !inv.ExpiresAt.Equal(now.Add(15 * time.Minute)) {
		t.Fatalf("ExpiresAt = %v", inv.ExpiresAt)
	}

	if err := s.CheckInvite("SH-7K2Q-9FMA", now); err != nil {
		t.Fatalf("fresh invite = %v", err)
	}
	if err := s.CheckInvite("SH-7K2Q-9FMA", now.Add(15*time.Minute)); !errors.Is(err, ErrInviteExpired) {
		t.Fatalf("at expiry = %v, want ErrInviteExpired", err)
	}
	if err := s.CheckInvite("SH-7K2Q-9FMA", now.Add(14*time.Minute+59*time.Second)); err != nil {
		t.Fatalf("just before expiry = %v", err)
	}
	if err := s.CheckInvite("SH-AAAA-BBBB", now); !errors.Is(err, ErrInviteNotFound) {
		t.Fatalf("missing code = %v, want ErrInviteNotFound", err)
	}

	if _, err := s.CreateInvite("SH-MAYA-2222", maya.ID, now, 15*time.Minute); err != nil {
		t.Fatalf("CreateInvite by maya: %v", err)
	}
	if err := s.CheckInvite("SH-MAYA-2222", now); !errors.Is(err, ErrInviteNotOwner) {
		t.Fatalf("non-owner invite = %v, want ErrInviteNotOwner", err)
	}
}

func TestRegisterWithInvite(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0)
	oliver, _ := s.CreateUser("oliver", true, now)
	if err := s.AddKey(oliver.ID, testKey("SHA256:oliver"), now); err != nil {
		t.Fatalf("AddKey: %v", err)
	}

	newInvite := func(code string, ttl time.Duration) {
		t.Helper()
		if _, err := s.CreateInvite(code, oliver.ID, now, ttl); err != nil {
			t.Fatalf("CreateInvite: %v", err)
		}
	}

	newInvite("SH-7K2Q-9FMA", 15*time.Minute)
	u, err := s.RegisterWithInvite("SH-7K2Q-9FMA", "maya", testKey("SHA256:maya"), now)
	if err != nil {
		t.Fatalf("RegisterWithInvite: %v", err)
	}
	if u.Username != "maya" || u.IsOwner || u.ID == 0 {
		t.Fatalf("user = %+v", u)
	}
	if ok, _ := s.KeyBelongsTo("maya", "SHA256:maya"); !ok {
		t.Fatal("key was not enrolled")
	}
	if err := s.CheckInvite("SH-7K2Q-9FMA", now); !errors.Is(err, ErrInviteUsed) {
		t.Fatalf("used invite = %v, want ErrInviteUsed", err)
	}
	var (
		usedBy *int64
		usedAt *int64
	)
	if err := s.DB().QueryRow(`SELECT used_by, used_at FROM invites WHERE code = 'SH-7K2Q-9FMA'`).Scan(&usedBy, &usedAt); err != nil {
		t.Fatalf("read invite: %v", err)
	}
	if usedBy == nil || *usedBy != u.ID || usedAt == nil || *usedAt != now.Unix() {
		t.Fatalf("invite redemption = used_by %v used_at %v", usedBy, usedAt)
	}

	// Reusing a code fails and creates nothing.
	if _, err := s.RegisterWithInvite("SH-7K2Q-9FMA", "arjun", testKey("SHA256:arjun"), now); !errors.Is(err, ErrInviteUsed) {
		t.Fatalf("reuse = %v, want ErrInviteUsed", err)
	}
	if taken, _ := s.UsernameTaken("arjun"); taken {
		t.Fatal("reuse should not create a user")
	}

	// Expired invite.
	newInvite("SH-EXPD-2345", 15*time.Minute)
	if _, err := s.RegisterWithInvite("SH-EXPD-2345", "arjun", testKey("SHA256:arjun"), now.Add(16*time.Minute)); !errors.Is(err, ErrInviteExpired) {
		t.Fatalf("expired = %v, want ErrInviteExpired", err)
	}
	if taken, _ := s.UsernameTaken("arjun"); taken {
		t.Fatal("expired invite should not create a user")
	}

	// Taken username leaves the invite untouched.
	newInvite("SH-TAKN-2345", 15*time.Minute)
	if _, err := s.RegisterWithInvite("SH-TAKN-2345", "maya", testKey("SHA256:other"), now); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("taken username = %v, want ErrUsernameTaken", err)
	}
	if err := s.CheckInvite("SH-TAKN-2345", now); err != nil {
		t.Fatalf("invite should survive failed registration: %v", err)
	}

	// Duplicate key fingerprint rolls back the whole registration.
	if _, err := s.RegisterWithInvite("SH-TAKN-2345", "arjun", testKey("SHA256:oliver"), now); !errors.Is(err, ErrKeyExists) {
		t.Fatalf("duplicate key = %v, want ErrKeyExists", err)
	}
	if taken, _ := s.UsernameTaken("arjun"); taken {
		t.Fatal("duplicate key should not create a user")
	}
	if err := s.CheckInvite("SH-TAKN-2345", now); err != nil {
		t.Fatalf("invite should survive duplicate key: %v", err)
	}

	// After the rollback the same invite still works for a clean attempt.
	if _, err := s.RegisterWithInvite("SH-TAKN-2345", "arjun", testKey("SHA256:arjun"), now); err != nil {
		t.Fatalf("clean retry: %v", err)
	}
}

func TestRegisterOwner(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0)

	if _, err := s.RegisterOwner("oliver", "maya", testKey("SHA256:maya"), now); !errors.Is(err, ErrOwnerName) {
		t.Fatalf("wrong owner name = %v, want ErrOwnerName", err)
	}
	if n, _ := s.CountUsers(); n != 0 {
		t.Fatalf("failed bootstrap created %d users", n)
	}

	u, err := s.RegisterOwner("oliver", "oliver", testKey("SHA256:oliver"), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	if !u.IsOwner || u.Username != "oliver" {
		t.Fatalf("owner = %+v", u)
	}
	if ok, _ := s.KeyBelongsTo("oliver", "SHA256:oliver"); !ok {
		t.Fatal("owner key not enrolled")
	}
	if _, err := s.RegisterOwner("oliver", "oliver", testKey("SHA256:other"), now); !errors.Is(err, ErrOwnerExists) {
		t.Fatalf("second bootstrap = %v, want ErrOwnerExists", err)
	}
}

func TestSeedDemoInvite(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0)

	ok, err := s.SeedDemoInvite("oliver", "SH-7K2Q-9FMA", now, 24*time.Hour)
	if err != nil || ok {
		t.Fatalf("without owner = %v, %v; want false, nil", ok, err)
	}

	owner, err := s.RegisterOwner("oliver", "oliver", testKey("SHA256:oliver"), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	ok, err = s.SeedDemoInvite("oliver", "SH-7K2Q-9FMA", now, 24*time.Hour)
	if err != nil || !ok {
		t.Fatalf("SeedDemoInvite = %v, %v", ok, err)
	}
	if err := s.CheckInvite("SH-7K2Q-9FMA", now); err != nil {
		t.Fatalf("seeded invite: %v", err)
	}
	if _, err := s.RegisterWithInvite("SH-7K2Q-9FMA", "maya", testKey("SHA256:maya"), now); err != nil {
		t.Fatalf("redeem seeded invite: %v", err)
	}
	if err := s.CheckInvite("SH-7K2Q-9FMA", now); !errors.Is(err, ErrInviteUsed) {
		t.Fatalf("seeded invite after use = %v", err)
	}

	// Re-seeding refreshes the demo code for another try.
	later := now.Add(time.Hour)
	ok, err = s.SeedDemoInvite(owner.Username, "SH-7K2Q-9FMA", later, 24*time.Hour)
	if err != nil || !ok {
		t.Fatalf("re-seed = %v, %v", ok, err)
	}
	if err := s.CheckInvite("SH-7K2Q-9FMA", later); err != nil {
		t.Fatalf("refreshed invite: %v", err)
	}
}
