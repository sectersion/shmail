package main

import (
	"strings"
	"testing"

	"github.com/sectersion/shmail/internal/tui"
)

func TestBackendDraftHistory(t *testing.T) {
	_, _, b := newOutboundBackend(t, nil, "")
	first, err := b.SaveDraft(tui.DraftInfo{Mode: "new", To: "maya@chen.dev", Subject: "v1", Body: "first body"})
	if err != nil {
		t.Fatalf("SaveDraft first: %v", err)
	}
	second, err := b.SaveDraft(tui.DraftInfo{ID: first.ID, Mode: "new", To: "maya@chen.dev", Subject: "v2", Body: "second body"})
	if err != nil {
		t.Fatalf("SaveDraft second: %v", err)
	}
	revs, err := b.DraftRevisions(second.ID)
	if err != nil || len(revs) != 1 || revs[0].Subject != "v1" || revs[0].Body != "first body" || revs[0].DraftID != second.ID {
		t.Fatalf("DraftRevisions = %+v, %v", revs, err)
	}
	restored, err := b.RestoreDraftRevision(second.ID, revs[0].ID)
	if err != nil || restored.ID != second.ID || restored.Subject != "v1" || restored.Body != "first body" {
		t.Fatalf("RestoreDraftRevision = %+v, %v", restored, err)
	}
	revs, err = b.DraftRevisions(second.ID)
	if err != nil || len(revs) != 2 || revs[0].Subject != "v2" {
		t.Fatalf("revisions after restore = %+v, %v", revs, err)
	}
	if err := b.DeleteDraftRevision(second.ID, revs[0].ID); err != nil {
		t.Fatalf("DeleteDraftRevision: %v", err)
	}
	remaining, _ := b.DraftRevisions(second.ID)
	if len(remaining) != 1 {
		t.Fatalf("revisions after delete = %+v", remaining)
	}
	if err := b.DeleteDraftRevision(second.ID, remaining[0].ID); err != nil {
		t.Fatalf("delete last revision: %v", err)
	}
	if err := b.DeleteDraftRevision(second.ID, remaining[0].ID); err == nil || !strings.Contains(err.Error(), "already gone") {
		t.Fatalf("missing delete error = %v", err)
	}
	if _, err := b.RestoreDraftRevision(second.ID, "999999"); err == nil || !strings.Contains(err.Error(), "already gone") {
		t.Fatalf("missing restore error = %v", err)
	}
	if _, err := b.DraftRevisions("not-a-number"); err == nil || !strings.Contains(err.Error(), "already gone") {
		t.Fatalf("bad draft id error = %v", err)
	}
	if err := b.DeleteDraftRevision("bad", "bad"); err == nil || !strings.Contains(err.Error(), "already gone") {
		t.Fatalf("bad revision ids error = %v", err)
	}
	if _, err := b.DraftRevisions("999999"); err == nil || !strings.Contains(err.Error(), "already gone") {
		t.Fatalf("missing draft error = %v", err)
	}
}
