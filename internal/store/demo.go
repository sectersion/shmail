package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

type demoMessage struct {
	direction string
	fromName  string
	fromAddr  string
	to        []string
	ago       time.Duration
	body      string
}

type demoThread struct {
	subject  string
	read     bool
	messages []demoMessage
}

// SeedDemoMail fills an empty mailbox with a small demo timeline for
// SHMAIL_SEED_DEMO local development. It returns false and changes nothing
// when the user already has threads.
func (s *Store) SeedDemoMail(userID int64, email string, now time.Time) (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM threads WHERE user_id = ?`, userID).Scan(&n); err != nil {
		return false, fmt.Errorf("count threads: %w", err)
	}
	if n > 0 {
		return false, nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return false, fmt.Errorf("begin demo mail: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := seedDemoThreads(tx, userID, email, now); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit demo mail: %w", err)
	}
	return true, nil
}

func seedDemoThreads(tx *sql.Tx, userID int64, email string, now time.Time) error {
	const (
		clankerBody = `Hey Oliver!

You're in. Clanker is live, and you have 16 days to ship shmail — your
project is 0.0 hours in, with 4.0 to go.

How it works:
  1. Build for 4 hours on something you want to exist
  2. Put it online so anyone can try it
  3. We'll pay for a month of the AI plan you picked

A few things to remember:
  · Log your time with Hackatime — your editor plugin does it for you
  · Keep the repo open source and add a live link when you ship
  · Ship by January 15

Stuck? Ask in #clankers. Someone's always around.

— Clanker, Hack Club`
		githubBody = `sectersion opened a pull request in sectersion/shmail

  #1  Add wish SSH server and register wizard
  +412 −0 · 3 commits · 1 file changed

  "Serves the register@ wizard over SSH. Stores the public key
   fingerprint in SQLite. No password auth."

Review and merge: https://github.com/sectersion/shmail/pull/1

You are receiving this because you are subscribed to this repository.`
		resendBody = `Hi Oliver,

Good news — shmail.vaultless.dev is verified and ready to send.

  Domain:  shmail.vaultless.dev
  DKIM:    verified
  SPF:     verified
  DMARC:   verified

You can now send from any address at shmail.vaultless.dev. To receive
mail, add the MX record shown on the Receiving page, then point an
email.received webhook at your server.

— Resend`
		charmBody = `Hi Charm folks,

I'm building shmail — email over SSH with Wish and Bubble Tea. Register
happens at register@ and the inbox lives at <user>@.

Two quick questions:
  1. Does wish v2 middleware play nicely with a dynamic per-user
     Bubble Tea program (different model for register@ vs user@)?
  2. Any gotchas with lipgloss v2 in a shared session?

Thanks!
Oliver`
	)

	threads := []demoThread{
		{
			subject: "Re: ssh email demo — can I try it?",
			messages: []demoMessage{
				{
					direction: "in", fromName: "Maya Chen", fromAddr: "maya@chen.dev", to: []string{email},
					ago:  2 * time.Hour,
					body: "okay this is the coolest thing I've seen all week. you ssh in and your\ninbox is just... there?\n\ncan I try it? I have a key ready.",
				},
				{
					direction: "out", fromName: "oliver", fromAddr: email, to: []string{"maya@chen.dev"},
					ago:  50 * time.Minute,
					body: "haha yes! it's still rough — I'm wiring up real delivery through Resend\nright now.\n\nregister@shmail.vaultless.dev is open once I deploy. I'll send you an\ninvite code.",
				},
				{
					direction: "in", fromName: "Maya Chen", fromAddr: "maya@chen.dev", to: []string{email},
					ago:  20 * time.Minute,
					body: "perfect. sending you a test email from my gmail as soon as you're live.\n\n> register@shmail.vaultless.dev is open once I deploy.\n\nis the TUI the same colors as charm? it looked purple in the screenshot",
				},
			},
		},
		{
			subject: "invite code for shmail",
			read:    true,
			messages: []demoMessage{
				{
					direction: "out", fromName: "oliver", fromAddr: email, to: []string{"arjun@patel.codes"},
					ago:  18 * time.Minute,
					body: "got you covered — SH-7K2Q-9FMA.\n\ntry it once the link goes up on Jan 15. tell me if ssh refuses the key.",
				},
			},
		},
		{
			subject: "Welcome to Clanker — your 4 hours start now",
			messages: []demoMessage{
				{
					direction: "in", fromName: "Clanker", fromAddr: "clanker@hackclub.com", to: []string{email},
					ago:  3 * time.Hour,
					body: clankerBody,
				},
			},
		},
		{
			subject: "[sectersion/shmail] Your first pull request is ready",
			read:    true,
			messages: []demoMessage{
				{
					direction: "in", fromName: "GitHub", fromAddr: "notifications@github.com", to: []string{email},
					ago:  5 * time.Hour,
					body: githubBody,
				},
			},
		},
		{
			subject: "shmail.vaultless.dev is verified — you can send now",
			read:    true,
			messages: []demoMessage{
				{
					direction: "in", fromName: "Resend", fromAddr: "team@resend.dev", to: []string{email},
					ago:  26 * time.Hour,
					body: resendBody,
				},
			},
		},
		{
			subject: "Bubble Tea over SSH — wish v2 + webhook question",
			read:    true,
			messages: []demoMessage{
				{
					direction: "out", fromName: "oliver", fromAddr: email, to: []string{"hello@charm.sh"},
					ago:  48 * time.Hour,
					body: charmBody,
				},
			},
		},
	}

	for _, dt := range threads {
		participants := []string{email}
		seen := map[string]bool{email: true}
		for _, dm := range dt.messages {
			for _, addr := range append([]string{dm.fromAddr}, dm.to...) {
				if addr != "" && !seen[addr] {
					seen[addr] = true
					participants = append(participants, addr)
				}
			}
		}
		lastAt := now.Add(-dt.messages[len(dt.messages)-1].ago)
		th, err := insertThread(tx, userID, dt.subject, participants, lastAt)
		if err != nil {
			return err
		}
		for _, dm := range dt.messages {
			if _, err := insertMessage(tx, Message{
				ThreadID:  th.ID,
				UserID:    userID,
				Direction: dm.direction,
				FromName:  dm.fromName,
				FromAddr:  dm.fromAddr,
				ToAddrs:   dm.to,
				Subject:   dt.subject,
				BodyText:  dm.body,
				CreatedAt: now.Add(-dm.ago),
			}); err != nil {
				return err
			}
		}
		if dt.read {
			if _, err := tx.Exec(`UPDATE threads SET unread_count = 0 WHERE id = ?`, th.ID); err != nil {
				return fmt.Errorf("mark demo thread read: %w", err)
			}
		}
	}
	return nil
}

// SeedDemoChat fills an empty chat workspace with demo channels and messages
// for SHMAIL_SEED_DEMO local development. It returns false and changes
// nothing when any chat channel already exists.
func (s *Store) SeedDemoChat(ownerID int64, now time.Time) (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM chat_channels`).Scan(&n); err != nil {
		return false, fmt.Errorf("count chat channels: %w", err)
	}
	if n > 0 {
		return false, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return false, fmt.Errorf("begin demo chat: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var ownerName string
	if err := tx.QueryRow(`SELECT username FROM users WHERE id = ?`, ownerID).Scan(&ownerName); err != nil {
		return false, fmt.Errorf("find demo owner: %w", err)
	}
	ensureUser := func(username string) (int64, error) {
		var id int64
		err := tx.QueryRow(`SELECT id FROM users WHERE username = ?`, username).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
		res, err := tx.Exec(`INSERT INTO users (username, is_owner, created_at) VALUES (?, 0, ?)`, username, now.Unix())
		if err != nil {
			return 0, fmt.Errorf("insert demo user %s: %w", username, err)
		}
		return res.LastInsertId()
	}
	maya, err := ensureUser("maya")
	if err != nil {
		return false, err
	}
	arjun, err := ensureUser("arjun")
	if err != nil {
		return false, err
	}

	createChannel := func(name, topic string, creator int64, at time.Time) (int64, error) {
		res, err := tx.Exec(
			`INSERT INTO chat_channels (name, topic, topic_by, topic_at, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			name, topic, ownerName, at.Unix(), creator, at.Unix(),
		)
		if err != nil {
			return 0, fmt.Errorf("insert demo channel %s: %w", name, err)
		}
		return res.LastInsertId()
	}
	addMember := func(channelID, userID int64, rank int, at time.Time) error {
		_, err := tx.Exec(
			`INSERT INTO chat_members (channel_id, user_id, rank, joined_at, last_read_id) VALUES (?, ?, ?, ?, 0)`,
			channelID, userID, rank, at.Unix(),
		)
		return err
	}
	post := func(channelID, userID int64, kind, body string, at time.Time) error {
		_, err := tx.Exec(
			`INSERT INTO chat_messages (channel_id, user_id, kind, body, created_at) VALUES (?, ?, ?, ?, ?)`,
			channelID, userID, kind, body, at.Unix(),
		)
		return err
	}

	general, err := createChannel("#general", "shmail lounge", ownerID, now.Add(-3*time.Hour))
	if err != nil {
		return false, err
	}
	for _, member := range []struct {
		id   int64
		rank int
	}{{ownerID, ChatRankFounder}, {maya, ChatRankOp}, {arjun, ChatRankVoice}} {
		if err := addMember(general, member.id, member.rank, now.Add(-3*time.Hour)); err != nil {
			return false, fmt.Errorf("add demo channel member: %w", err)
		}
	}
	for _, msg := range []struct {
		user int64
		kind string
		body string
		ago  time.Duration
	}{
		{ownerID, "system", "* " + ownerName + " created #general", 3 * time.Hour},
		{maya, "msg", "morning! welcome to shmail chat", 170 * time.Minute},
		{arjun, "msg", "this is email over SSH and IRC over SSH", 160 * time.Minute},
		{maya, "msg", "@" + ownerName + " the TUI looks great in here", 150 * time.Minute},
		{ownerID, "msg", "thanks! try /list and /search", 140 * time.Minute},
	} {
		if err := post(general, msg.user, msg.kind, msg.body, now.Add(-msg.ago)); err != nil {
			return false, fmt.Errorf("insert demo chat message: %w", err)
		}
	}

	dev, err := createChannel("#dev", "build chat", maya, now.Add(-2*time.Hour))
	if err != nil {
		return false, err
	}
	for _, member := range []struct {
		id   int64
		rank int
	}{{ownerID, ChatRankFounder}, {maya, ChatRankFounder}, {arjun, ChatRankVoice}} {
		if err := addMember(dev, member.id, member.rank, now.Add(-2*time.Hour)); err != nil {
			return false, fmt.Errorf("add demo channel member: %w", err)
		}
	}
	for _, msg := range []struct {
		user int64
		kind string
		body string
		ago  time.Duration
	}{
		{maya, "system", "* maya created #dev", 2 * time.Hour},
		{maya, "msg", "shipping chat export next", 110 * time.Minute},
		{arjun, "msg", "FTS search works on messages too", 100 * time.Minute},
	} {
		if err := post(dev, msg.user, msg.kind, msg.body, now.Add(-msg.ago)); err != nil {
			return false, fmt.Errorf("insert demo chat message: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit demo chat: %w", err)
	}
	return true, nil
}
