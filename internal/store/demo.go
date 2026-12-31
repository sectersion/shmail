package store

import (
	"database/sql"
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
