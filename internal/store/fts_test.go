package store

import (
	"strings"
	"testing"
	"time"
)

func TestFTSIndexTracksMessageChanges(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	base := time.Unix(1700000000, 0).UTC()
	th, err := s.InsertThread(uid, "searchable thread", []string{"oliver@x.dev", "maya@chen.dev"}, base)
	if err != nil {
		t.Fatalf("InsertThread: %v", err)
	}
	msg, err := s.InsertMessage(Message{
		ThreadID: th.ID, UserID: uid, Direction: "in", FromName: "Maya", FromAddr: "maya@chen.dev",
		ToAddrs: []string{"oliver@x.dev"}, Subject: "searchable thread",
		BodyText: "an original searchable phrase", CreatedAt: base,
	})
	if err != nil {
		t.Fatalf("InsertMessage: %v", err)
	}
	if got, err := s.SearchThreads(uid, "original"); err != nil || len(got) != 1 || got[0].ID != th.ID {
		t.Fatalf("search after insert = %+v, %v", got, err)
	} else if !strings.Contains(got[0].MatchSnippet, "original") {
		t.Fatalf("match snippet = %q, want original text", got[0].MatchSnippet)
	}

	if _, err := s.DB().Exec(`UPDATE messages SET body_text = ? WHERE id = ?`, "a replacement searchable phrase", msg.ID); err != nil {
		t.Fatalf("update message: %v", err)
	}
	if got, err := s.SearchThreads(uid, "original"); err != nil || len(got) != 0 {
		t.Fatalf("old body still searchable = %+v, %v", got, err)
	}
	if got, err := s.SearchThreads(uid, "replacement"); err != nil || len(got) != 1 || got[0].ID != th.ID {
		t.Fatalf("new body search = %+v, %v", got, err)
	}

	if _, err := s.DB().Exec(`DELETE FROM threads WHERE id = ?`, th.ID); err != nil {
		t.Fatalf("delete thread: %v", err)
	}
	if got, err := s.SearchThreads(uid, "replacement"); err != nil || len(got) != 0 {
		t.Fatalf("deleted message still searchable = %+v, %v", got, err)
	}
	var indexed int
	if err := s.DB().QueryRow(`SELECT COUNT(*) FROM message_fts WHERE message_fts MATCH ?`, `"replacement"`).Scan(&indexed); err != nil {
		t.Fatalf("count fts rows: %v", err)
	}
	if indexed != 0 {
		t.Fatalf("fts rows after delete = %d, want 0", indexed)
	}
}

func TestSearchRelevanceRankingAndOperators(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	base := time.Unix(1700000000, 0).UTC()

	old, err := s.InsertThread(uid, "older repeated needle", []string{"oliver@x.dev", "maya@chen.dev"}, base)
	if err != nil {
		t.Fatalf("InsertThread old: %v", err)
	}
	if _, err := s.InsertMessage(Message{
		ThreadID: old.ID, UserID: uid, Direction: "in", FromName: "Maya", FromAddr: "maya@chen.dev",
		ToAddrs: []string{"oliver@x.dev"}, Subject: "older repeated needle",
		BodyText: "needle needle needle needle", CreatedAt: base,
	}); err != nil {
		t.Fatalf("InsertMessage old: %v", err)
	}

	newer, err := s.InsertThread(uid, "newer sparse needle", []string{"oliver@x.dev", "arjun@x.dev"}, base.Add(time.Hour))
	if err != nil {
		t.Fatalf("InsertThread newer: %v", err)
	}
	if _, err := s.InsertMessage(Message{
		ThreadID: newer.ID, UserID: uid, Direction: "in", FromName: "Arjun", FromAddr: "arjun@x.dev",
		ToAddrs: []string{"oliver@x.dev"}, Subject: "newer sparse needle",
		BodyText: "needle " + strings.Repeat("filler words around the sparse match ", 40), CreatedAt: base.Add(time.Hour),
	}); err != nil {
		t.Fatalf("InsertMessage newer: %v", err)
	}

	got, err := s.SearchThreads(uid, "needle")
	if err != nil || len(got) != 2 {
		t.Fatalf("SearchThreads = %+v, %v", got, err)
	}
	if got[0].ID != old.ID || got[1].ID != newer.ID {
		t.Fatalf("relevance order = [%d, %d], want old %d before newer %d", got[0].ID, got[1].ID, old.ID, newer.ID)
	}
	for _, th := range got {
		if !strings.Contains(th.MatchSnippet, "needle") {
			t.Fatalf("thread %d snippet = %q, want needle", th.ID, th.MatchSnippet)
		}
	}

	// Free-text relevance combines with structured operators without dropping
	// either the sender filter or the body match.
	got, err = s.SearchThreads(uid, "from:maya needle")
	if err != nil || len(got) != 1 || got[0].ID != old.ID {
		t.Fatalf("from:maya needle = %+v, %v", got, err)
	}
	got, err = s.SearchThreads(uid, "from:arjun needle")
	if err != nil || len(got) != 1 || got[0].ID != newer.ID {
		t.Fatalf("from:arjun needle = %+v, %v", got, err)
	}
	// Operator-only searches keep newest-first ordering.
	got, err = s.SearchThreads(uid, "from:maya")
	if err != nil || len(got) != 1 || got[0].ID != old.ID {
		t.Fatalf("from:maya = %+v, %v", got, err)
	}
}

func TestFTSQueryEscapingAndPhrases(t *testing.T) {
	s := openTestStore(t)
	uid := insertUser(t, s.DB(), "oliver", true)
	base := time.Unix(1700000000, 0).UTC()
	th, err := s.InsertThread(uid, "quoted search", []string{"oliver@x.dev", "maya@chen.dev"}, base)
	if err != nil {
		t.Fatalf("InsertThread: %v", err)
	}
	if _, err := s.InsertMessage(Message{
		ThreadID: th.ID, UserID: uid, Direction: "in", FromName: "Maya", FromAddr: "maya@chen.dev",
		ToAddrs: []string{"oliver@x.dev"}, Subject: "quoted search",
		BodyText: `she said "hello world" and 100% finished at a café`, CreatedAt: base,
	}); err != nil {
		t.Fatalf("InsertMessage: %v", err)
	}

	for _, query := range []string{`"hello world"`, `hello`, `100`, `finished`, `said`, `cafe`, `CAFÉ`} {
		got, err := s.SearchThreads(uid, query)
		if err != nil || len(got) != 1 || got[0].ID != th.ID {
			t.Fatalf("SearchThreads(%q) = %+v, %v", query, got, err)
		}
	}
	if got, err := s.SearchThreads(uid, `%`); err != nil || len(got) != 1 {
		t.Fatalf("literal percent search = %+v, %v", got, err)
	}
	for _, query := range []string{`"; DROP TABLE messages; --`, `"unterminated`, `!`, `$`} {
		if got, err := s.SearchThreads(uid, query); err != nil || len(got) != 0 {
			t.Fatalf("SearchThreads(%q) = %+v, %v; want empty, nil", query, got, err)
		}
	}

	if _, err := s.DB().Exec(`INSERT INTO message_fts(message_fts) VALUES('rebuild')`); err != nil {
		t.Fatalf("rebuild fts: %v", err)
	}
	if got, err := s.SearchThreads(uid, `hello`); err != nil || len(got) != 1 || got[0].ID != th.ID {
		t.Fatalf("search after rebuild = %+v, %v", got, err)
	}
}
