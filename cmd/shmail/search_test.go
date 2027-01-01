package main

import (
	"strings"
	"testing"
)

func TestBackendSavedSearchesAndHistory(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	if err := b.RecordSearch("from:maya"); err != nil {
		t.Fatalf("RecordSearch: %v", err)
	}
	if err := b.RecordSearch("is:unread"); err != nil {
		t.Fatalf("RecordSearch second: %v", err)
	}
	history, err := b.SearchHistory()
	if err != nil || len(history) != 2 || history[0] != "is:unread" || history[1] != "from:maya" {
		t.Fatalf("SearchHistory = %v, %v", history, err)
	}
	if err := b.SaveSearch("Unread", "is:unread"); err != nil {
		t.Fatalf("SaveSearch: %v", err)
	}
	if err := b.SaveSearch("Maya", "from:maya"); err != nil {
		t.Fatalf("SaveSearch second: %v", err)
	}
	saved, err := b.SavedSearches()
	if err != nil || len(saved) != 2 || saved[0].Name != "Maya" || saved[0].Query != "from:maya" || saved[1].Name != "Unread" {
		t.Fatalf("SavedSearches = %+v, %v", saved, err)
	}
	if err := b.SaveSearch("Maya", "from:maya is:unread"); err != nil {
		t.Fatalf("SaveSearch replace: %v", err)
	}
	if saved, _ := b.SavedSearches(); saved[0].Query != "from:maya is:unread" {
		t.Fatalf("replaced saved = %+v", saved)
	}
	if err := b.SaveSearch("", "needle"); err == nil || !strings.Contains(err.Error(), "name") {
		t.Fatalf("empty name error = %v", err)
	}
	if err := b.SaveSearch("x", ""); err == nil || !strings.Contains(err.Error(), "search for something") {
		t.Fatalf("empty query error = %v", err)
	}
	if err := b.SaveSearch(strings.Repeat("n", 41), "needle"); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Fatalf("long name error = %v", err)
	}
	if err := b.DeleteSavedSearch("Unread"); err != nil {
		t.Fatalf("DeleteSavedSearch: %v", err)
	}
	if saved, _ := b.SavedSearches(); len(saved) != 1 || saved[0].Name != "Maya" {
		t.Fatalf("saved after delete = %+v", saved)
	}
	if err := b.DeleteSavedSearch("Unread"); err == nil || !strings.Contains(err.Error(), "already gone") {
		t.Fatalf("missing delete error = %v", err)
	}
	_ = st
}
