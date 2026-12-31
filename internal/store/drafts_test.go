package store

import (
	"errors"
	"testing"
	"time"
)

func TestDrafts(t *testing.T) {
	s := openTestStore(t)
	oliver := insertUser(t, s.DB(), "oliver", true)
	maya := insertUser(t, s.DB(), "maya", false)
	now := time.Unix(1700000000, 0).UTC()

	d1, err := s.SaveDraft(Draft{
		UserID: oliver, Mode: "new", To: "maya@chen.dev, arjun@patel.codes",
		Subject: "hello", Body: "half written",
	}, now)
	if err != nil {
		t.Fatalf("SaveDraft insert: %v", err)
	}
	if d1.ID == 0 || d1.UpdatedAt.Unix() != now.Unix() {
		t.Fatalf("draft after insert = %+v", d1)
	}
	d1.Body = "finished thought"
	d1.ThreadID = 42
	d2, err := s.SaveDraft(d1, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("SaveDraft update: %v", err)
	}
	if d2.ID != d1.ID || d2.Body != "finished thought" || d2.ThreadID != 42 || !d2.UpdatedAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("draft after update = %+v", d2)
	}

	other, err := s.SaveDraft(Draft{UserID: maya, Subject: "mine"}, now.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("SaveDraft other: %v", err)
	}
	list, err := s.ListDrafts(oliver)
	if err != nil || len(list) != 1 || list[0].ID != d1.ID || list[0].Body != "finished thought" {
		t.Fatalf("ListDrafts oliver = %+v, %v", list, err)
	}
	if _, err := s.SaveDraft(Draft{ID: d1.ID, UserID: maya, Body: "hijack"}, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign update = %v, want ErrNotFound", err)
	}
	if err := s.DeleteDraft(maya, d1.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign delete = %v, want ErrNotFound", err)
	}
	if err := s.DeleteDraft(oliver, d1.ID); err != nil {
		t.Fatalf("DeleteDraft: %v", err)
	}
	list, err = s.ListDrafts(oliver)
	if err != nil || len(list) != 0 {
		t.Fatalf("ListDrafts after delete = %+v, %v", list, err)
	}
	if got, err := s.GetDraft(maya, other.ID); err != nil || got.Subject != "mine" {
		t.Fatalf("GetDraft other = %+v, %v", got, err)
	}
}
