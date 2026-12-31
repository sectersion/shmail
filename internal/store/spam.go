package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sectersion/shmail/internal/mail"
	"github.com/sectersion/shmail/internal/spam"
)

func normalizeAllowedAddr(addr string) (string, error) {
	addr = strings.ToLower(strings.TrimSpace(addr))
	if addr == "" {
		return "", errors.New("allow sender: empty address")
	}
	if strings.HasPrefix(addr, "@") {
		domain := strings.TrimPrefix(addr, "@")
		if err := mail.ValidateAddress("a@" + domain); err != nil {
			return "", fmt.Errorf("allow sender: %w", err)
		}
		return "@" + domain, nil
	}
	if !strings.Contains(addr, "@") && strings.Contains(addr, ".") {
		if err := mail.ValidateAddress("a@" + addr); err != nil {
			return "", fmt.Errorf("allow sender: %w", err)
		}
		return "@" + addr, nil
	}
	if err := mail.ValidateAddress(addr); err != nil {
		return "", fmt.Errorf("allow sender: %w", err)
	}
	return addr, nil
}

// AllowSender adds an address or "@domain" to a user's allowlist. Allowing an
// already allowed entry is a no-op.
func (s *Store) AllowSender(userID int64, addr string, now time.Time) error {
	addr, err := normalizeAllowedAddr(addr)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(
		`INSERT INTO allowed_senders (user_id, addr, created_at) VALUES (?, ?, ?)
		 ON CONFLICT(user_id, addr) DO NOTHING`,
		userID, addr, now.Unix(),
	); err != nil {
		if isForeignKeyErr(err) {
			return ErrNotFound
		}
		return fmt.Errorf("allow sender: %w", err)
	}
	return nil
}

// UnallowSender removes an address or "@domain" from a user's allowlist. It
// returns ErrNotFound when the entry was not present.
func (s *Store) UnallowSender(userID int64, addr string) error {
	addr, err := normalizeAllowedAddr(addr)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(`DELETE FROM allowed_senders WHERE user_id = ? AND addr = ?`, userID, addr)
	if err != nil {
		return fmt.Errorf("unallow sender: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("unallow sender: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// IsSenderAllowed reports whether addr or its domain is on the allowlist.
func (s *Store) IsSenderAllowed(userID int64, addr string) (bool, error) {
	addr = mail.NormalizeAddress(addr)
	if addr == "" {
		return false, nil
	}
	keys := []string{addr}
	if at := strings.LastIndex(addr, "@"); at >= 0 && at+1 < len(addr) {
		keys = append(keys, "@"+addr[at+1:])
	}
	var n int
	if err := s.db.QueryRow(
		`SELECT COUNT(*) FROM allowed_senders WHERE user_id = ? AND addr IN (?, ?)`,
		userID, keys[0], keys[len(keys)-1],
	).Scan(&n); err != nil {
		return false, fmt.Errorf("check allowed sender: %w", err)
	}
	return n > 0, nil
}

// ListAllowedSenders returns the entries on the user's allowlist.
func (s *Store) ListAllowedSenders(userID int64) ([]string, error) {
	rows, err := s.db.Query(`SELECT addr FROM allowed_senders WHERE user_id = ? ORDER BY addr`, userID)
	if err != nil {
		return nil, fmt.Errorf("list allowed senders: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var addr string
		if err := rows.Scan(&addr); err != nil {
			return nil, fmt.Errorf("scan allowed sender: %w", err)
		}
		out = append(out, addr)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate allowed senders: %w", err)
	}
	return out, nil
}

// IsTrustedSender reports whether addr is explicitly allowed or is someone
// the user has already sent mail to (a contact). Merely receiving mail from an
// address does not make it trusted.
func (s *Store) IsTrustedSender(userID int64, addr string) (bool, error) {
	addr = mail.NormalizeAddress(addr)
	if addr == "" {
		return false, nil
	}
	allowed, err := s.IsSenderAllowed(userID, addr)
	if err != nil || allowed {
		return allowed, err
	}
	like := `%"` + escapeLike(addr) + `"%`
	var n int
	if err := s.db.QueryRow(
		`SELECT COUNT(*) FROM messages
		 WHERE user_id = ? AND direction = 'out' AND (
		   LOWER(to_addrs) LIKE ? ESCAPE '\' OR
		   LOWER(cc_addrs) LIKE ? ESCAPE '\' OR
		   LOWER(bcc_addrs) LIKE ? ESCAPE '\'
		 )`,
		userID, like, like, like,
	).Scan(&n); err != nil {
		return false, fmt.Errorf("check trusted sender: %w", err)
	}
	return n > 0, nil
}

// SpamCount returns how many hidden spam threads a user has.
func (s *Store) SpamCount(userID int64) (int, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM threads WHERE user_id = ? AND is_spam = 1`, userID).Scan(&n); err != nil {
		return 0, fmt.Errorf("count spam threads: %w", err)
	}
	return n, nil
}

// RecentInboundCount counts messages from addr received since the given time.
func (s *Store) RecentInboundCount(userID int64, addr string, since time.Time) (int, error) {
	addr = mail.NormalizeAddress(addr)
	if addr == "" {
		return 0, nil
	}
	var n int
	if err := s.db.QueryRow(
		`SELECT COUNT(*) FROM messages WHERE user_id = ? AND direction = 'in' AND from_addr = ? AND created_at >= ?`,
		userID, addr, since.Unix(),
	).Scan(&n); err != nil {
		return 0, fmt.Errorf("count recent inbound: %w", err)
	}
	return n, nil
}

// TrainSpamTokens increments token counts for a user's classifier. spam=true
// records a spam example; false records a ham example.
func (s *Store) TrainSpamTokens(userID int64, tokens []string, spamExample bool) error {
	if len(tokens) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin train tokens: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	spamInc, hamInc := 0, 1
	if spamExample {
		spamInc, hamInc = 1, 0
	}
	seen := map[string]bool{}
	for _, tok := range tokens {
		tok = strings.TrimSpace(tok)
		if tok == "" || seen[tok] {
			continue
		}
		seen[tok] = true
		if _, err := tx.Exec(
			`INSERT INTO spam_tokens (user_id, token, spam_count, ham_count) VALUES (?, ?, ?, ?)
			 ON CONFLICT(user_id, token) DO UPDATE SET
			   spam_count = spam_count + excluded.spam_count,
			   ham_count = ham_count + excluded.ham_count`,
			userID, tok, spamInc, hamInc,
		); err != nil {
			if isForeignKeyErr(err) {
				return ErrNotFound
			}
			return fmt.Errorf("train token: %w", err)
		}
	}
	spamExamples, hamExamples := 0, 1
	if spamExample {
		spamExamples, hamExamples = 1, 0
	}
	if _, err := tx.Exec(
		`INSERT INTO spam_feedback (user_id, spam_examples, ham_examples) VALUES (?, ?, ?)
		 ON CONFLICT(user_id) DO UPDATE SET
		   spam_examples = spam_examples + excluded.spam_examples,
		   ham_examples = ham_examples + excluded.ham_examples`,
		userID, spamExamples, hamExamples,
	); err != nil {
		if isForeignKeyErr(err) {
			return ErrNotFound
		}
		return fmt.Errorf("record spam feedback: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit train tokens: %w", err)
	}
	return nil
}

// SpamModel loads the user's token counts into a classifier model.
func (s *Store) SpamModel(userID int64) (*spam.Model, error) {
	m := &spam.Model{Tokens: map[string]spam.TokenCount{}}
	if err := s.db.QueryRow(
		`SELECT spam_examples, ham_examples FROM spam_feedback WHERE user_id = ?`, userID,
	).Scan(&m.SpamExamples, &m.HamExamples); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("load spam feedback: %w", err)
	}
	rows, err := s.db.Query(`SELECT token, spam_count, ham_count FROM spam_tokens WHERE user_id = ?`, userID)
	if err != nil {
		return nil, fmt.Errorf("load spam tokens: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			tok    string
			sc, hc int
		)
		if err := rows.Scan(&tok, &sc, &hc); err != nil {
			return nil, fmt.Errorf("scan spam token: %w", err)
		}
		m.Tokens[tok] = spam.TokenCount{Spam: sc, Ham: hc}
		m.SpamTotal += sc
		m.HamTotal += hc
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate spam tokens: %w", err)
	}
	return m, nil
}
