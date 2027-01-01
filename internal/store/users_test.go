package store

import (
	"errors"
	"testing"
	"time"
)

func TestUserByKeyFingerprint(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	if _, err := s.RegisterOwner("oliver", "oliver", testKey("SHA256:oliver"), now); err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	maya, err := s.CreateUser("maya", false, now)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := s.AddKey(maya.ID, testKey("SHA256:maya"), now); err != nil {
		t.Fatalf("AddKey: %v", err)
	}
	if u, err := s.UserByKeyFingerprint("SHA256:oliver"); err != nil || u.Username != "oliver" || !u.IsOwner {
		t.Fatalf("owner lookup = %+v, %v", u, err)
	}
	if u, err := s.UserByKeyFingerprint("SHA256:maya"); err != nil || u.Username != "maya" || u.IsOwner {
		t.Fatalf("maya lookup = %+v, %v", u, err)
	}
	for _, fp := range []string{"SHA256:unknown", "", "  "} {
		if _, err := s.UserByKeyFingerprint(fp); !errors.Is(err, ErrNotFound) {
			t.Fatalf("lookup(%q) error = %v, want ErrNotFound", fp, err)
		}
	}
}
