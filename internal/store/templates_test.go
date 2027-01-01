package store

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestComposeTemplatesLifecycle(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	other := insertUser(t, s.DB(), "maya", false)
	base := time.Unix(1700000000, 0).UTC()

	if err := s.SaveComposeTemplate(uid, "intro", "Hi there,\nThanks for writing!", base); err != nil {
		t.Fatalf("SaveComposeTemplate: %v", err)
	}
	if err := s.SaveComposeTemplate(uid, "Signature", "— Oliver", base.Add(time.Minute)); err != nil {
		t.Fatalf("SaveComposeTemplate second: %v", err)
	}
	if err := s.SaveComposeTemplate(other, "intro", "Maya intro", base); err != nil {
		t.Fatalf("SaveComposeTemplate other: %v", err)
	}
	for _, bad := range [][2]string{{"", "body"}, {"name", ""}, {strings.Repeat("n", 41), "body"}, {"name", strings.Repeat("b", 8001)}} {
		if err := s.SaveComposeTemplate(uid, bad[0], bad[1], base); err == nil {
			t.Fatalf("SaveComposeTemplate(%q, %d bytes) should fail", bad[0], len(bad[1]))
		}
	}
	got, err := s.ListComposeTemplates(uid)
	if err != nil {
		t.Fatalf("ListComposeTemplates: %v", err)
	}
	if len(got) != 2 || got[0].Name != "intro" || got[0].Body != "Hi there,\nThanks for writing!" || got[1].Name != "Signature" {
		t.Fatalf("templates = %+v", got)
	}
	if got[0].UpdatedAt.IsZero() || got[0].CreatedAt.IsZero() {
		t.Fatalf("template timestamps = %+v", got[0])
	}
	if err := s.SaveComposeTemplate(uid, "intro", "Updated intro", base.Add(2*time.Minute)); err != nil {
		t.Fatalf("update template: %v", err)
	}
	got, _ = s.ListComposeTemplates(uid)
	if len(got) != 2 || got[0].Body != "Updated intro" {
		t.Fatalf("updated templates = %+v", got)
	}
	if otherTemplates, _ := s.ListComposeTemplates(other); len(otherTemplates) != 1 || otherTemplates[0].Body != "Maya intro" {
		t.Fatalf("other templates = %+v", otherTemplates)
	}

	if err := s.DeleteComposeTemplate(uid, "intro"); err != nil {
		t.Fatalf("DeleteComposeTemplate: %v", err)
	}
	if err := s.DeleteComposeTemplate(uid, "intro"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete error = %v, want ErrNotFound", err)
	}
	if err := s.DeleteComposeTemplate(other, "Signature"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-user delete error = %v, want ErrNotFound", err)
	}
	if got, _ := s.ListComposeTemplates(uid); len(got) != 1 || got[0].Name != "Signature" {
		t.Fatalf("templates after delete = %+v", got)
	}
}
