package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shmail.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func insertUser(t *testing.T, db *sql.DB, username string, owner bool) int64 {
	t.Helper()
	o := 0
	if owner {
		o = 1
	}
	res, err := db.Exec(`INSERT INTO users (username, is_owner, created_at) VALUES (?, ?, ?)`, username, o, 1700000000)
	if err != nil {
		t.Fatalf("insert user %q: %v", username, err)
	}
	id, _ := res.LastInsertId()
	return id
}

func TestOpenAppliesMigrations(t *testing.T) {
	s := openTestStore(t)
	db := s.DB()

	for _, table := range []string{"users", "ssh_keys", "invites", "threads", "messages", "blocked_senders", "allowed_senders", "spam_tokens", "spam_feedback", "drafts", "recovery_codes", "chat_channels", "chat_members", "chat_messages", "chat_bans", "chat_invites", "chat_message_fts", "chat_message_audit", "search_history", "saved_searches", "compose_templates", "draft_revisions", "schema_migrations"} {
		var name string
		err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&name)
		if err != nil {
			t.Errorf("table %q missing: %v", table, err)
		}
	}
	for _, idx := range []string{"idx_ssh_keys_user", "idx_invites_created_by", "idx_threads_user_last", "idx_threads_user_norm", "idx_messages_thread", "idx_messages_user_created", "idx_messages_resend_id"} {
		var name string
		err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'index' AND name = ?`, idx).Scan(&name)
		if err != nil {
			t.Errorf("index %q missing: %v", idx, err)
		}
	}

	var applied int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&applied); err != nil {
		t.Fatalf("count migrations: %v", err)
	}
	if applied != 24 {
		t.Fatalf("applied migrations = %d, want 24", applied)
	}

	var fk, journal string
	if err := db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil {
		t.Fatalf("pragma foreign_keys: %v", err)
	}
	if fk != "1" {
		t.Errorf("foreign_keys = %q, want 1", fk)
	}
	if err := db.QueryRow(`PRAGMA journal_mode`).Scan(&journal); err != nil {
		t.Fatalf("pragma journal_mode: %v", err)
	}
	if journal != "wal" {
		t.Errorf("journal_mode = %q, want wal", journal)
	}
}

func TestOpenReusesExistingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shmail.db")
	s1, err := Open(path)
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	uid := insertUser(t, s1.DB(), "oliver", true)
	if err := s1.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	s2, err := Open(path)
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	defer s2.Close()

	var count int
	if err := s2.DB().QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatalf("count migrations: %v", err)
	}
	if count != 24 {
		t.Errorf("migrations after reopen = %d, want 24", count)
	}
	var username string
	if err := s2.DB().QueryRow(`SELECT username FROM users WHERE id = ?`, uid).Scan(&username); err != nil {
		t.Fatalf("user after reopen: %v", err)
	}
	if username != "oliver" {
		t.Errorf("username = %q, want oliver", username)
	}
}

func TestConstraints(t *testing.T) {
	s := openTestStore(t)
	db := s.DB()
	owner := insertUser(t, db, "oliver", true)
	maya := insertUser(t, db, "maya", false)

	mustFail := func(name, query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err == nil {
			t.Errorf("%s: expected error, got nil", name)
		}
	}

	// Unique username.
	mustFail("duplicate username", `INSERT INTO users (username, created_at) VALUES ('oliver', 1)`)

	// SSH keys: unique fingerprint, valid user, cascade on user delete.
	_, err := db.Exec(`INSERT INTO ssh_keys (user_id, fingerprint, public_key, key_type, created_at) VALUES (?, 'SHA256:aaa', 'ssh-ed25519 AAAA', 'ssh-ed25519', 1)`, owner)
	if err != nil {
		t.Fatalf("insert key: %v", err)
	}
	mustFail("duplicate fingerprint", `INSERT INTO ssh_keys (user_id, fingerprint, public_key, key_type, created_at) VALUES (?, 'SHA256:aaa', 'ssh-ed25519 BBBB', 'ssh-ed25519', 1)`, maya)
	mustFail("key for missing user", `INSERT INTO ssh_keys (user_id, fingerprint, public_key, key_type, created_at) VALUES (9999, 'SHA256:bbb', 'ssh-ed25519 CCCC', 'ssh-ed25519', 1)`)

	// Invites: code is the primary key; used_by must be a real user.
	if _, err := db.Exec(`INSERT INTO invites (code, created_by, expires_at, created_at) VALUES ('SH-7K2Q-9FMA', ?, 1000, 100)`, owner); err != nil {
		t.Fatalf("insert invite: %v", err)
	}
	mustFail("duplicate invite code", `INSERT INTO invites (code, created_by, expires_at, created_at) VALUES ('SH-7K2Q-9FMA', ?, 2000, 200)`, owner)
	mustFail("invite by missing user", `INSERT INTO invites (code, created_by, expires_at, created_at) VALUES ('SH-AAAA-BBBB', 9999, 2000, 200)`)

	// Threads + messages.
	res, err := db.Exec(`INSERT INTO threads (user_id, subject, norm_subject, last_message_at) VALUES (?, 'Hello', 'hello', 500)`, maya)
	if err != nil {
		t.Fatalf("insert thread: %v", err)
	}
	threadID, _ := res.LastInsertId()
	mustFail("thread for missing user", `INSERT INTO threads (user_id, subject, norm_subject, last_message_at) VALUES (9999, 'x', 'x', 1)`)

	insertMsg := func(direction, status, resendID string) error {
		_, err := db.Exec(`INSERT INTO messages (thread_id, user_id, direction, from_addr, created_at, status, resend_id) VALUES (?, ?, ?, 'a@example.com', 600, ?, ?)`, threadID, maya, direction, status, resendID)
		return err
	}
	if err := insertMsg("in", "received", "em_1"); err != nil {
		t.Fatalf("insert message: %v", err)
	}
	if err := insertMsg("out", "sent", "em_2"); err != nil {
		t.Fatalf("insert second message: %v", err)
	}
	// Two outbound messages without a Resend id yet are allowed.
	if err := insertMsg("out", "queued", ""); err != nil {
		t.Fatalf("insert queued message: %v", err)
	}
	if err := insertMsg("out", "queued", ""); err != nil {
		t.Fatalf("insert second queued message: %v", err)
	}
	mustFail("duplicate resend id", `INSERT INTO messages (thread_id, user_id, direction, from_addr, created_at, status, resend_id) VALUES (?, ?, 'in', 'a@example.com', 600, 'received', 'em_1')`, threadID, maya)
	mustFail("bad direction", `INSERT INTO messages (thread_id, user_id, direction, from_addr, created_at, status) VALUES (?, ?, 'sideways', 'a@example.com', 600, 'sent')`, threadID, maya)
	mustFail("bad status", `INSERT INTO messages (thread_id, user_id, direction, from_addr, created_at, status) VALUES (?, ?, 'in', 'a@example.com', 600, 'draft')`, threadID, maya)
	mustFail("message for missing thread", `INSERT INTO messages (thread_id, user_id, direction, from_addr, created_at, status) VALUES (9999, ?, 'in', 'a@example.com', 600, 'received')`, maya)

	// Deleting a user removes their keys, threads, and messages.
	if _, err := db.Exec(`DELETE FROM users WHERE id = ?`, maya); err != nil {
		t.Fatalf("delete user: %v", err)
	}
	for _, q := range []string{
		`SELECT COUNT(*) FROM ssh_keys WHERE user_id = ?`,
		`SELECT COUNT(*) FROM threads WHERE user_id = ?`,
		`SELECT COUNT(*) FROM messages WHERE user_id = ?`,
	} {
		var n int
		if err := db.QueryRow(q, maya).Scan(&n); err != nil {
			t.Fatalf("count after delete: %v", err)
		}
		if n != 0 {
			t.Errorf("%s = %d after deleting user, want 0", q, n)
		}
	}
}

func TestOpenEmptyPath(t *testing.T) {
	if _, err := Open("  "); err == nil {
		t.Fatal("expected error for empty path")
	}
}
