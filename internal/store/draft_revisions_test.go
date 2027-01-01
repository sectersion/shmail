package store

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestDraftRevisionsSnapshotRestoreDelete(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	other := insertUser(t, s.DB(), "maya", false)
	base := time.Unix(1700000000, 0).UTC()

	first, err := s.SaveDraft(Draft{UserID: uid, Mode: "new", To: "maya@chen.dev", Subject: "v1", Body: "first body"}, base)
	if err != nil {
		t.Fatalf("SaveDraft first: %v", err)
	}
	if revs, _ := s.ListDraftRevisions(uid, first.ID); len(revs) != 0 {
		t.Fatalf("new draft revisions = %+v", revs)
	}
	second, err := s.SaveDraft(Draft{ID: first.ID, UserID: uid, Mode: "new", To: "maya@chen.dev", Subject: "v2", Body: "second body"}, base.Add(time.Minute))
	if err != nil {
		t.Fatalf("SaveDraft second: %v", err)
	}
	revs, err := s.ListDraftRevisions(uid, first.ID)
	if err != nil || len(revs) != 1 || revs[0].Subject != "v1" || revs[0].Body != "first body" || revs[0].To != "maya@chen.dev" {
		t.Fatalf("revisions after v2 = %+v, %v", revs, err)
	}
	// Saving identical content does not create a duplicate revision.
	if _, err := s.SaveDraft(second, base.Add(2*time.Minute)); err != nil {
		t.Fatalf("SaveDraft identical: %v", err)
	}
	if revs, _ := s.ListDraftRevisions(uid, first.ID); len(revs) != 1 {
		t.Fatalf("identical save added revision: %+v", revs)
	}
	if _, err := s.SaveDraft(Draft{ID: first.ID, UserID: uid, Mode: "new", To: "maya@chen.dev", Subject: "v3", Body: "third body"}, base.Add(3*time.Minute)); err != nil {
		t.Fatalf("SaveDraft v3: %v", err)
	}
	revs, _ = s.ListDraftRevisions(uid, first.ID)
	if len(revs) != 2 || revs[0].Subject != "v2" || revs[1].Subject != "v1" {
		t.Fatalf("revisions after v3 = %+v", revs)
	}

	restored, err := s.RestoreDraftRevision(uid, first.ID, revs[1].ID, base.Add(4*time.Minute))
	if err != nil {
		t.Fatalf("RestoreDraftRevision: %v", err)
	}
	if restored.Subject != "v1" || restored.Body != "first body" || restored.UpdatedAt.Unix() != base.Add(4*time.Minute).Unix() {
		t.Fatalf("restored draft = %+v", restored)
	}
	current, err := s.GetDraft(uid, first.ID)
	if err != nil || current.Subject != "v1" || current.Body != "first body" {
		t.Fatalf("current draft after restore = %+v, %v", current, err)
	}
	revs, _ = s.ListDraftRevisions(uid, first.ID)
	if len(revs) != 3 || revs[0].Subject != "v3" {
		t.Fatalf("revisions after restore = %+v", revs)
	}

	if err := s.DeleteDraftRevision(uid, first.ID, revs[0].ID); err != nil {
		t.Fatalf("DeleteDraftRevision: %v", err)
	}
	if err := s.DeleteDraftRevision(uid, first.ID, revs[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete error = %v, want ErrNotFound", err)
	}
	if err := s.DeleteDraftRevision(other, first.ID, revs[1].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-user delete error = %v, want ErrNotFound", err)
	}
	if _, err := s.RestoreDraftRevision(other, first.ID, revs[1].ID, base.Add(5*time.Minute)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-user restore error = %v, want ErrNotFound", err)
	}
	if revs, _ := s.ListDraftRevisions(uid, first.ID); len(revs) != 2 {
		t.Fatalf("revisions after delete = %+v", revs)
	}

	// Prune to MaxDraftRevisions snapshots.
	for i := 0; i < MaxDraftRevisions+5; i++ {
		if _, err := s.SaveDraft(Draft{
			ID: first.ID, UserID: uid, Mode: "new", To: "maya@chen.dev",
			Subject: fmt.Sprintf("v-%02d", i), Body: fmt.Sprintf("body %d", i),
		}, base.Add(time.Duration(i+10)*time.Minute)); err != nil {
			t.Fatalf("SaveDraft loop %d: %v", i, err)
		}
	}
	revs, _ = s.ListDraftRevisions(uid, first.ID)
	if len(revs) != MaxDraftRevisions {
		t.Fatalf("revision count = %d, want %d", len(revs), MaxDraftRevisions)
	}

	if err := s.DeleteDraft(uid, first.ID); err != nil {
		t.Fatalf("DeleteDraft: %v", err)
	}
	var remaining int
	if err := s.DB().QueryRow(`SELECT COUNT(*) FROM draft_revisions WHERE draft_id = ?`, first.ID).Scan(&remaining); err != nil {
		t.Fatalf("count revisions: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("revisions after draft delete = %d, want 0", remaining)
	}
}
