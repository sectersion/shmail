package tui

import (
	"strings"
	"time"
)

const (
	Domain   = "shmail.vaultless.dev"
	SSHPort  = "2222"
	KeyFP    = "SHA256:8Kd2…q9Xa"
	KeyType  = "ed25519"
	KeyLabel = "oliver@DESKTOP-OKF8SI2"
)

// Account is the signed-in user shown in the account widget.
type Account struct {
	Username         string
	Email            string
	IsOwner          bool
	KeyType          string
	KeyFP            string
	Timezone         string
	Theme            string
	NotificationsOff bool
	DirectoryHidden  bool
}

// Message is one email inside a thread. Status is empty for received/lab
// mail and "queued", "sent", or "failed" for outbound mail.
type Message struct {
	ID            string
	FromName      string
	FromEmail     string
	To            string
	CC            string
	BCC           string
	Date          string
	Body          string
	Status        string
	Error         string
	Delivery      string // delivered, bounced, complained, delayed, failed
	DeliveryError string
	Raw           string
	SpamScore     int
	SpamReason    string
	ScheduledAt   time.Time
	Unread        bool
}

// Thread is a conversation. Sent threads have To set; incoming threads do not.
type Thread struct {
	ID           string
	FromName     string
	FromEmail    string
	To           string
	Subject      string
	Time         string
	Unread       bool
	UnreadCount  int
	IsSpam       bool
	MatchSnippet string
	Messages     []Message
}

// IsSent reports whether this thread is outgoing (shown with "to:").
func (t Thread) IsSent() bool { return t.To != "" }

// Snippet returns a one-line preview of the latest message.
func (t Thread) Snippet() string {
	if len(t.Messages) == 0 {
		return ""
	}
	body := t.Messages[len(t.Messages)-1].Body
	var parts []string
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, ">") {
			continue
		}
		parts = append(parts, line)
	}
	s := strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
	if runes := []rune(s); len(runes) > 92 {
		s = strings.TrimSpace(string(runes[:92])) + "…"
	}
	return s
}

// SeedAccount is the demo account used by the UI lab.
func SeedAccount() Account {
	return Account{
		Username: "oliver",
		Email:    "oliver@" + Domain,
		IsOwner:  true,
		KeyType:  KeyType,
		KeyFP:    KeyFP,
	}
}

// SeedThreads returns the fake timeline used by the UI lab. Order is newest
// first, mixing incoming and outgoing threads in one timeline.
func SeedThreads() []Thread {
	m := func(fromName, fromEmail, to, date, body string) Message {
		return Message{FromName: fromName, FromEmail: fromEmail, To: to, Date: date, Body: body}
	}
	return []Thread{
		{
			ID: "t2", FromName: "Maya Chen", FromEmail: "maya@chen.dev",
			Subject: "Re: ssh email demo — can I try it?", Time: "20m", Unread: true,
			Messages: []Message{
				m("Maya Chen", "maya@chen.dev", "oliver@shmail.vaultless.dev", "Dec 30, 2026 · 20:12",
					"okay this is the coolest thing I've seen all week. you ssh in and your\ninbox is just... there?\n\ncan I try it? I have a key ready."),
				m("oliver", "oliver@shmail.vaultless.dev", "maya@chen.dev", "Dec 30, 2026 · 20:31",
					"haha yes! it's still rough — I'm wiring up real delivery through Resend\nright now.\n\nregister@shmail.vaultless.dev is open once I deploy. I'll send you an\ninvite code."),
				m("Maya Chen", "maya@chen.dev", "oliver@shmail.vaultless.dev", "Dec 30, 2026 · 20:44",
					"perfect. sending you a test email from my gmail as soon as you're live.\n\n> register@shmail.vaultless.dev is open once I deploy.\n\nis the TUI the same colors as charm? it looked purple in the screenshot"),
			},
		},
		{
			ID: "s1", FromName: "oliver", FromEmail: "oliver@shmail.vaultless.dev", To: "arjun@patel.codes",
			Subject: "invite code for shmail", Time: "18m",
			Messages: []Message{
				m("oliver", "oliver@shmail.vaultless.dev", "arjun@patel.codes", "Dec 30, 2026 · 20:46",
					"got you covered — SH-7K2Q-9FMA.\n\ntry it once the link goes up on Jan 15. tell me if ssh refuses the key."),
			},
		},
		{
			ID: "t1", FromName: "Clanker", FromEmail: "clanker@hackclub.com",
			Subject: "Welcome to Clanker — your 4 hours start now", Time: "2h", Unread: true,
			Messages: []Message{
				m("Clanker", "clanker@hackclub.com", "oliver@shmail.vaultless.dev", "Dec 30, 2026 · 19:04",
					"Hey Oliver!\n\nYou're in. Clanker is live, and you have 16 days to ship shmail — your\nproject is 0.0 hours in, with 4.0 to go.\n\nHow it works:\n  1. Build for 4 hours on something you want to exist\n  2. Put it online so anyone can try it\n  3. We'll pay for a month of the AI plan you picked\n\nA few things to remember:\n  · Log your time with Hackatime — your editor plugin does it for you\n  · Keep the repo open source and add a live link when you ship\n  · Ship by January 15\n\nStuck? Ask in #clankers. Someone's always around.\n\n— Clanker, Hack Club"),
			},
		},
		{
			ID: "t4", FromName: "GitHub", FromEmail: "notifications@github.com",
			Subject: "[sectersion/shmail] Your first pull request is ready", Time: "5h",
			Messages: []Message{
				m("GitHub", "notifications@github.com", "oliver@shmail.vaultless.dev", "Dec 30, 2026 · 16:10",
					"sectersion opened a pull request in sectersion/shmail\n\n  #1  Add wish SSH server and register wizard\n  +412 −0 · 3 commits · 1 file changed\n\n  \"Serves the register@ wizard over SSH. Stores the public key\n   fingerprint in SQLite. No password auth.\"\n\nReview and merge: https://github.com/sectersion/shmail/pull/1\n\nYou are receiving this because you are subscribed to this repository."),
			},
		},
		{
			ID: "t3", FromName: "Resend", FromEmail: "team@resend.dev",
			Subject: "shmail.vaultless.dev is verified — you can send now", Time: "yesterday",
			Messages: []Message{
				m("Resend", "team@resend.dev", "oliver@shmail.vaultless.dev", "Dec 29, 2026 · 16:20",
					"Hi Oliver,\n\nGood news — shmail.vaultless.dev is verified and ready to send.\n\n  Domain:  shmail.vaultless.dev\n  DKIM:    verified\n  SPF:     verified\n  DMARC:   verified\n\nYou can now send from any address at shmail.vaultless.dev. To receive\nmail, add the MX record shown on the Receiving page, then point an\nemail.received webhook at your server.\n\n— Resend"),
			},
		},
		{
			ID: "t5", FromName: "Hack Club", FromEmail: "bank@hackclub.com",
			Subject: "Hackatime hours: you’re 1.2h from shipping", Time: "yesterday",
			Messages: []Message{
				m("Hack Club", "bank@hackclub.com", "oliver@shmail.vaultless.dev", "Dec 29, 2026 · 21:02",
					"Hi Oliver,\n\nYou've logged 2.8 hours on shmail this week. That's 1.2 hours away from\nyour 4-hour goal.\n\nKeep going — you're close.\n\n  Project:   shmail\n  Hours:     2.8 / 4.0\n  Deadline:  January 15\n\n— Hack Club Bank"),
			},
		},
		{
			ID: "t6", FromName: "Vercel", FromEmail: "notifications@vercel.com",
			Subject: "Deployment failed for shmail-webhook — build exited with code 1 (see logs)", Time: "2d",
			Messages: []Message{
				m("Vercel", "notifications@vercel.com", "oliver@shmail.vaultless.dev", "Dec 28, 2026 · 23:41",
					"Deployment failed\n\n  Project:  shmail-webhook\n  Branch:   main\n  Commit:   8edc839  Initial commit\n  Error:    build command exited with code 1\n\nLogs: https://vercel.com/sectersion/shmail-webhook/deployments\n\nThis deployment was triggered by a push to main."),
			},
		},
		{
			ID: "s2", FromName: "oliver", FromEmail: "oliver@shmail.vaultless.dev", To: "hello@charm.sh",
			Subject: "Bubble Tea over SSH — wish v2 + webhook question", Time: "2d",
			Messages: []Message{
				m("oliver", "oliver@shmail.vaultless.dev", "hello@charm.sh", "Dec 28, 2026 · 18:12",
					"Hi Charm folks,\n\nI'm building shmail — email over SSH with Wish and Bubble Tea. Register\nhappens at register@ and the inbox lives at <user>@.\n\nTwo quick questions:\n  1. Does wish v2 middleware play nicely with a dynamic per-user\n     Bubble Tea program (different model for register@ vs user@)?\n  2. Any gotchas with lipgloss v2 in a shared session?\n\nThanks!\nOliver"),
			},
		},
		{
			ID: "t7", FromName: "Arjun Patel", FromEmail: "arjun@patel.codes",
			Subject: "the TUI at the hack night looked sick", Time: "3d",
			Messages: []Message{
				m("Arjun Patel", "arjun@patel.codes", "oliver@shmail.vaultless.dev", "Dec 27, 2026 · 19:55",
					"dude the ssh email thing you showed at hack night was so good\n\nyou should actually ship it for clanker. imagine people ssh-ing in\nfrom the school chromebooks lol\n\nlet me know when there's a link and I'll post it in the club chat"),
			},
		},
		{
			ID: "s3", FromName: "oliver", FromEmail: "oliver@shmail.vaultless.dev", To: "clanker@hackclub.com",
			Subject: "Clanker submission — shmail (email over SSH)", Time: "3d",
			Messages: []Message{
				m("oliver", "oliver@shmail.vaultless.dev", "clanker@hackclub.com", "Dec 27, 2026 · 22:30",
					"Project: shmail\nRepo:    https://github.com/sectersion/shmail\nLink:    ssh register@shmail.vaultless.dev -p 2222\n\nEmail over SSH. Sign up with your public key, then ssh into your inbox\nto read and send real mail from a Bubble Tea TUI.\n\nPlan: ChatGPT Plus ($20)"),
			},
		},
		{
			ID: "t8", FromName: "Charm", FromEmail: "hello@charm.sh",
			Subject: "Bubble Tea v2: what’s new and what changed", Time: "4d",
			Messages: []Message{
				m("Charm", "hello@charm.sh", "oliver@shmail.vaultless.dev", "Dec 26, 2026 · 14:08",
					"Bubble Tea v2 is here.\n\nThe Elm Architecture stays the same — the polish is in the details:\n  · new charm.land import paths\n  · improved input handling and key events\n  · a fresh lipgloss v2 with better color profiles\n\nRead the full post: https://charm.land/blog/v2/\n\n— Charm"),
			},
		},
		{
			ID: "t9", FromName: "GitHub", FromEmail: "noreply@github.com",
			Subject: "New SSH key added to your GitHub account", Time: "6d",
			Messages: []Message{
				m("GitHub", "noreply@github.com", "oliver@shmail.vaultless.dev", "Dec 24, 2026 · 16:02",
					"A new SSH key was added to your account:\n\n  Title:  oliver@DESKTOP-OKF8SI2\n  Type:   ed25519\n  Added:  Dec 24, 2026 at 16:02 UTC\n\nIf this wasn't you, remove the key from your settings immediately.\n\n— GitHub"),
			},
		},
	}
}
