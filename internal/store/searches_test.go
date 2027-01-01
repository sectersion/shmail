package store

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestSearchHistoryPersistsAndPrunes(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	other := insertUser(t, s.DB(), "maya", false)
	base := time.Unix(1700000000, 0).UTC()

	if err := s.RecordSearch(uid, "  from:maya  ", base); err != nil {
		t.Fatalf("RecordSearch: %v", err)
	}
	if err := s.RecordSearch(uid, "needle", base.Add(time.Minute)); err != nil {
		t.Fatalf("RecordSearch second: %v", err)
	}
	if err := s.RecordSearch(uid, "from:maya", base.Add(2*time.Minute)); err != nil {
		t.Fatalf("RecordSearch refresh: %v", err)
	}
	if err := s.RecordSearch(uid, "   ", base); err != nil {
		t.Fatalf("empty RecordSearch: %v", err)
	}
	if err := s.RecordSearch(other, "other user", base); err != nil {
		t.Fatalf("other RecordSearch: %v", err)
	}
	got, err := s.SearchHistory(uid, 10)
	if err != nil {
		t.Fatalf("SearchHistory: %v", err)
	}
	if len(got) != 2 || got[0] != "from:maya" || got[1] != "needle" {
		t.Fatalf("history = %v, want refreshed from:maya first", got)
	}
	if otherHistory, _ := s.SearchHistory(other, 10); len(otherHistory) != 1 || otherHistory[0] != "other user" {
		t.Fatalf("other history = %v", otherHistory)
	}

	for i := 0; i < MaxSearchHistory+5; i++ {
		if err := s.RecordSearch(uid, fmt.Sprintf("query-%02d", i), base.Add(time.Duration(i+3)*time.Minute)); err != nil {
			t.Fatalf("RecordSearch %d: %v", i, err)
		}
	}
	got, err = s.SearchHistory(uid, 100)
	if err != nil {
		t.Fatalf("SearchHistory after prune: %v", err)
	}
	if len(got) != MaxSearchHistory {
		t.Fatalf("history length = %d, want %d", len(got), MaxSearchHistory)
	}
	if got[0] != fmt.Sprintf("query-%02d", MaxSearchHistory+4) {
		t.Fatalf("newest history = %q", got[0])
	}
}

func TestSavedSearchesLifecycle(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	other := insertUser(t, s.DB(), "maya", false)
	base := time.Unix(1700000000, 0).UTC()

	if err := s.SaveSearch(uid, "unread from maya", "from:maya is:unread", base); err != nil {
		t.Fatalf("SaveSearch: %v", err)
	}
	if err := s.SaveSearch(uid, "Invoices", "subject:invoice", base.Add(time.Minute)); err != nil {
		t.Fatalf("SaveSearch second: %v", err)
	}
	if err := s.SaveSearch(uid, "invoices", "subject:invoice newer", base.Add(2*time.Minute)); err != nil {
		t.Fatalf("SaveSearch case variant: %v", err)
	}
	if err := s.SaveSearch(uid, "unread from maya", "from:maya is:unread", base.Add(3*time.Minute)); err != nil {
		t.Fatalf("SaveSearch replace: %v", err)
	}
	if err := s.SaveSearch(other, "maya saved", "needle", base); err != nil {
		t.Fatalf("SaveSearch other: %v", err)
	}
	for _, bad := range [][2]string{{"", "needle"}, {"name", ""}, {string(make([]byte, 41)), "x"}, {"name", string(make([]byte, 301))}} {
		if err := s.SaveSearch(uid, bad[0], bad[1], base); err == nil {
			t.Fatalf("SaveSearch(%q, %q) should fail", bad[0], bad[1])
		}
	}
	got, err := s.ListSavedSearches(uid)
	if err != nil {
		t.Fatalf("ListSavedSearches: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("saved searches = %+v, want 3", got)
	}
	if got[0].Name != "Invoices" || got[0].Query != "subject:invoice" || got[1].Name != "invoices" || got[1].Query != "subject:invoice newer" {
		t.Fatalf("saved ordering = %+v", got)
	}
	if got[2].Name != "unread from maya" || got[2].Query != "from:maya is:unread" {
		t.Fatalf("saved entry = %+v", got[2])
	}
	if err := s.SaveSearch(uid, "Invoices", "subject:invoice updated", base.Add(4*time.Minute)); err != nil {
		t.Fatalf("SaveSearch update: %v", err)
	}
	if got, _ := s.ListSavedSearches(uid); got[0].Query != "subject:invoice updated" {
		t.Fatalf("updated saved = %+v", got)
	}
	if otherSaved, _ := s.ListSavedSearches(other); len(otherSaved) != 1 || otherSaved[0].Name != "maya saved" {
		t.Fatalf("other saved = %+v", otherSaved)
	}

	if err := s.DeleteSavedSearch(uid, "invoices"); err != nil {
		t.Fatalf("DeleteSavedSearch: %v", err)
	}
	if err := s.DeleteSavedSearch(uid, "invoices"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete error = %v, want ErrNotFound", err)
	}
	if err := s.DeleteSavedSearch(other, "invoices"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-user delete error = %v, want ErrNotFound", err)
	}
	if got, _ := s.ListSavedSearches(uid); len(got) != 2 {
		t.Fatalf("saved after delete = %+v", got)
	}
}
