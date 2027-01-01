package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"charm.land/wish/v2/testsession"
	"github.com/charmbracelet/x/ansi"
	gossh "golang.org/x/crypto/ssh"

	"github.com/sectersion/shmail/internal/config"
	"github.com/sectersion/shmail/internal/presence"
	sshserver "github.com/sectersion/shmail/internal/ssh"
	"github.com/sectersion/shmail/internal/store"
)

func testConfig(t *testing.T) config.Config {
	t.Helper()
	dir := t.TempDir()
	return config.Config{
		Domain:          "shmail.test",
		Owner:           "oliver",
		DB:              filepath.Join(dir, "shmail.db"),
		SSHAddr:         ":0",
		HTTPAddr:        "127.0.0.1:0",
		DailySendBudget: 60,
	}
}

func newTestServer(t *testing.T) (config.Config, *store.Store, string) {
	t.Helper()
	activePresence = presence.New(presence.DefaultIdleAfter)
	cfg := testConfig(t)
	st, err := store.Open(cfg.DB)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv, err := sshserver.New(cfg, st, logger, sessionHandler, runCommand)
	if err != nil {
		t.Fatalf("new ssh server: %v", err)
	}
	return cfg, st, testsession.Listen(t, srv)
}

func newClientKey(t *testing.T) (gossh.Signer, string) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	signer, err := gossh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	return signer, gossh.FingerprintSHA256(signer.PublicKey())
}

func testKeyInput(fp string) store.KeyInput {
	return store.KeyInput{Fingerprint: fp, PublicKey: "ssh-ed25519 AAAA" + fp, KeyType: "ssh-ed25519"}
}

func clientConfig(user string, signer gossh.Signer) *gossh.ClientConfig {
	return &gossh.ClientConfig{
		User:            user,
		Auth:            []gossh.AuthMethod{gossh.PublicKeys(signer)},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(),
		Timeout:         5 * time.Second,
	}
}

type outChunk struct {
	data []byte
	err  error
}

type testSession struct {
	t      *testing.T
	client *gossh.Client
	sess   *gossh.Session
	inW    *os.File
	ch     chan outChunk
	got    strings.Builder
}

func dialSession(t *testing.T, addr, user string, signer gossh.Signer) *testSession {
	t.Helper()
	return dialSessionSize(t, addr, user, signer, 30, 100)
}

func dialSessionSize(t *testing.T, addr, user string, signer gossh.Signer, rows, cols int) *testSession {
	t.Helper()
	client, err := gossh.Dial("tcp", addr, clientConfig(user, signer))
	if err != nil {
		t.Fatalf("dial %s: %v", user, err)
	}
	t.Cleanup(func() { _ = client.Close() })
	sess, err := client.NewSession()
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	if err := sess.RequestPty("xterm-256color", rows, cols, gossh.TerminalModes{}); err != nil {
		t.Fatalf("request pty: %v", err)
	}
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	t.Cleanup(func() { _ = inW.Close(); _ = inR.Close() })
	sess.Stdin = inR
	out, err := sess.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	if err := sess.Shell(); err != nil {
		t.Fatalf("shell: %v", err)
	}
	ts := &testSession{t: t, client: client, sess: sess, inW: inW, ch: make(chan outChunk, 64)}
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := out.Read(b)
			if n > 0 {
				ts.ch <- outChunk{data: append([]byte(nil), b[:n]...)}
			}
			if err != nil {
				ts.ch <- outChunk{err: err}
				return
			}
		}
	}()
	return ts
}

func (s *testSession) plain() string {
	return ansi.Strip(s.got.String())
}

func (s *testSession) waitFor(substr string) {
	s.t.Helper()
	deadline := time.After(10 * time.Second)
	for !strings.Contains(s.plain(), substr) {
		select {
		case c := <-s.ch:
			if len(c.data) > 0 {
				s.got.Write(c.data)
			}
			if c.err != nil {
				s.t.Fatalf("session closed while waiting for %q; got:\n%s", substr, s.plain())
			}
		case <-deadline:
			s.t.Fatalf("timed out waiting for %q; got:\n%s", substr, s.plain())
		}
	}
}

func (s *testSession) send(text string) {
	s.t.Helper()
	if _, err := s.inW.Write([]byte(text)); err != nil {
		s.t.Fatalf("send %q: %v", text, err)
	}
}

func (s *testSession) waitExit() {
	s.t.Helper()
	done := make(chan error, 1)
	go func() { done <- s.sess.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			s.t.Fatalf("session wait: %v\noutput:\n%s", err, s.plain())
		}
	case <-time.After(10 * time.Second):
		s.t.Fatalf("session did not exit; output:\n%s", s.plain())
	}
}

type failingSigner struct {
	pub gossh.PublicKey
}

func (f failingSigner) PublicKey() gossh.PublicKey { return f.pub }

func (f failingSigner) Sign(io.Reader, []byte) (*gossh.Signature, error) {
	return nil, errors.New("no private key")
}

func TestUnsignedPublicKeyQueryDoesNotTouchLastUsed(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	signer, fp := newClientKey(t)
	owner, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput(fp), time.Now())
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	client, err := gossh.Dial("tcp", addr, clientConfig(cfg.Owner, failingSigner{pub: signer.PublicKey()}))
	if err == nil {
		_ = client.Close()
		t.Fatal("dial with failing signer unexpectedly succeeded")
	}
	keys, err := st.ListKeys(owner.ID)
	if err != nil || len(keys) != 1 {
		t.Fatalf("ListKeys = %+v, %v", keys, err)
	}
	if keys[0].LastUsedAt != nil {
		t.Fatalf("unsigned public-key query updated last_used_at: %v", *keys[0].LastUsedAt)
	}
}

func TestRegisterWithInviteThenLogin(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	owner, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput("SHA256:owner"), time.Now())
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	const code = "SH-7K2Q-9FMA"
	if _, err := st.CreateInvite(code, owner.ID, time.Now(), 15*time.Minute); err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}

	signer, fp := newClientKey(t)
	s := dialSession(t, addr, "register", signer)
	s.waitFor("You're invited")
	s.send(code + "\r")
	s.waitFor("Pick a username")
	s.send("maya\r")
	s.waitFor("Account created")
	if got := s.plain(); !strings.Contains(got, "maya@"+cfg.Domain) || !strings.Contains(got, fp) {
		t.Fatalf("done screen missing address or key fingerprint:\n%s", got)
	}
	if !strings.Contains(s.plain(), "invite "+code+" used") {
		t.Fatalf("done screen missing invite line:\n%s", s.plain())
	}
	s.send("\r")
	s.waitExit()

	u, err := st.UserByUsername("maya")
	if err != nil {
		t.Fatalf("user maya not created: %v", err)
	}
	if u.IsOwner {
		t.Fatal("maya should not be owner")
	}
	if ok, err := st.KeyBelongsTo("maya", fp); err != nil || !ok {
		t.Fatalf("maya key enrolled = %v, %v", ok, err)
	}
	welcome, err := st.ListUserMessages(u.ID)
	if err != nil || len(welcome) != 1 {
		t.Fatalf("welcome messages = %+v, %v", welcome, err)
	}
	if welcome[0].FromAddr != "shmail@"+cfg.Domain || welcome[0].Subject != "You're in — shmail" || !strings.Contains(welcome[0].BodyText, "ssh maya@"+cfg.Domain) {
		t.Fatalf("welcome message = %+v", welcome[0])
	}
	threads, err := st.ListThreads(u.ID)
	if err != nil || len(threads) != 1 || threads[0].UnreadCount != 1 {
		t.Fatalf("welcome thread = %+v, %v", threads, err)
	}
	if err := st.CheckInvite(code, time.Now()); !errors.Is(err, store.ErrInviteUsed) {
		t.Fatalf("invite after registration = %v, want ErrInviteUsed", err)
	}

	// The freshly registered key logs in as maya and finds the welcome mail.
	s2 := dialSession(t, addr, "maya", signer)
	s2.waitFor("maya@" + cfg.Domain)
	s2.waitFor("You're in — shmail")
	s2.waitFor("shmail@" + cfg.Domain)
	s2.send("\x03")
	s2.waitExit()
}

func waitThreadUnread(t *testing.T, st *store.Store, userID int64, subject string, want bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		threads, err := st.ListThreads(userID)
		if err != nil {
			t.Fatalf("ListThreads: %v", err)
		}
		for _, th := range threads {
			if th.Subject == subject && (th.UnreadCount > 0) == want {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("thread %q unread never became %v", subject, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestOwnerInboxReadSearchInviteRegister(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	now := time.Now()
	ownerSigner, ownerFP := newClientKey(t)
	owner, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput(ownerFP), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	if ok, err := st.SeedDemoMail(owner.ID, owner.Username+"@"+cfg.Domain, now); err != nil || !ok {
		t.Fatalf("SeedDemoMail = %v, %v", ok, err)
	}

	s := dialSession(t, addr, cfg.Owner, ownerSigner)
	s.waitFor("Re: ssh email demo")
	s.waitFor("to: arjun@patel.codes")
	s.waitFor("Welcome to Clanker")
	if got := s.plain(); !strings.Contains(got, cfg.Owner+"@"+cfg.Domain) {
		t.Fatalf("header missing account address:\n%s", got)
	}
	// SSH sessions are not *os.File, so color must come from the client env.
	if raw := s.got.String(); !strings.Contains(raw, "\x1b[38;") {
		t.Fatalf("inbox stream has no color escapes:\n%q", raw)
	}

	// Toggle unread on the newest thread (the sent invite-code thread).
	s.send("u")
	waitThreadUnread(t, st, owner.ID, "invite code for shmail", true)

	// Move to Maya's unread thread and open it: it becomes read in the store.
	s.send("j\r")
	waitThreadUnread(t, st, owner.ID, "Re: ssh email demo — can I try it?", false)
	s.send("h")

	// Search filters the timeline.
	s.send("/maya\r")
	s.waitFor("/maya")

	// Mint a real invite from the owner TUI.
	s.send(":invite\r")
	s.waitFor("Invite code")
	codeRe := regexp.MustCompile(`SH-[A-Z2-9]{4}-[A-Z2-9]{4}`)
	matches := codeRe.FindAllString(s.plain(), -1)
	if len(matches) == 0 {
		t.Fatalf("no invite code in output:\n%s", s.plain())
	}
	match := matches[len(matches)-1]
	if err := st.CheckInvite(match, time.Now()); err != nil {
		t.Fatalf("minted code %s not valid in store: %v", match, err)
	}
	s.send("\x03")
	s.waitExit()

	// A second user registers with the minted code.
	signer2, _ := newClientKey(t)
	reg := dialSession(t, addr, "register", signer2)
	reg.waitFor("You're invited")
	reg.send(match + "\r")
	reg.waitFor("Pick a username")
	reg.send("maya\r")
	reg.waitFor("Account created")
	reg.send("\r")
	reg.waitExit()
	if err := st.CheckInvite(match, time.Now()); !errors.Is(err, store.ErrInviteUsed) {
		t.Fatalf("minted invite after register = %v, want ErrInviteUsed", err)
	}

	// The new account can sign in and is refused :invite (owner only).
	maya := dialSession(t, addr, "maya", signer2)
	maya.waitFor("You're in — shmail")
	maya.send(":invite\r")
	maya.waitFor("owner only")
	maya.send("\x03")
	maya.waitExit()
}

func TestComposeWithoutResendKeyShowsConfigError(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	now := time.Now()
	ownerSigner, ownerFP := newClientKey(t)
	owner, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput(ownerFP), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}

	s := dialSession(t, addr, cfg.Owner, ownerSigner)
	s.waitFor("Inbox is empty")
	s.send("c")
	s.waitFor("New message")
	s.send("friend@example.com")
	s.send("\t")
	s.send("\t")
	s.send("\t")
	s.send("hello over ssh")
	s.send("\t")
	s.send("hi from ssh")
	s.send("\x04")
	s.waitFor("Resend isn't configured on this server")
	// The compose modal stays open with the draft and the error.
	if got := s.plain(); !strings.Contains(got, "ctrl+d send") || !strings.Contains(got, "hello over ssh") {
		t.Fatalf("compose modal should stay open after the error:\n%s", got)
	}
	if msgs, err := st.ListUserMessages(owner.ID); err != nil || len(msgs) != 0 {
		t.Fatalf("no-key compose should not store a message: %+v, %v", msgs, err)
	}
	s.send("\x03")
	s.waitExit()
}

func TestRegisterRejections(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	now := time.Now()
	owner, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput("SHA256:owner"), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	maya, err := st.CreateUser("maya", false, now)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if _, err := st.CreateInvite("SH-EXPD-2345", owner.ID, now.Add(-20*time.Minute), 15*time.Minute); err != nil {
		t.Fatalf("expired invite: %v", err)
	}
	if _, err := st.CreateInvite("SH-USED-6789", owner.ID, now, 15*time.Minute); err != nil {
		t.Fatalf("used invite: %v", err)
	}
	if _, err := st.RegisterWithInvite("SH-USED-6789", "arjun", testKeyInput("SHA256:arjun"), now); err != nil {
		t.Fatalf("consume used invite: %v", err)
	}
	if _, err := st.CreateInvite("SH-NWNR-2345", maya.ID, now, 15*time.Minute); err != nil {
		t.Fatalf("non-owner invite: %v", err)
	}
	usersBefore, _ := st.CountUsers()

	tests := []struct {
		name string
		code string
		want string
	}{
		{"malformed", "nope", "format is SH-XXXX-XXXX"},
		{"missing", "SH-AAAA-BBBB", "wasn't found"},
		{"expired", "SH-EXPD-2345", "expired"},
		{"used", "SH-USED-6789", "already been used"},
		{"non-owner", "SH-NWNR-2345", "isn't a valid invite"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			signer, _ := newClientKey(t)
			s := dialSession(t, addr, "register", signer)
			s.waitFor("You're invited")
			s.send(tc.code + "\r")
			s.waitFor(tc.want)
			s.send("\x03")
			s.waitExit()
		})
	}
	if n, _ := st.CountUsers(); n != usersBefore {
		t.Fatalf("rejected registrations created users: %d -> %d", usersBefore, n)
	}
}

func TestOwnerBootstrapAndInviteRequiredAfter(t *testing.T) {
	cfg, st, addr := newTestServer(t)

	signer, fp := newClientKey(t)
	s := dialSession(t, addr, "register", signer)
	s.waitFor("You're invited")
	// Blank code on an empty DB: owner bootstrap only.
	s.send("\r")
	s.waitFor("Pick a username")
	s.send("maya\r")
	s.waitFor("owner username (" + cfg.Owner + ")")
	// Clear "maya" and claim the owner name instead.
	s.send("\x7f\x7f\x7f\x7f" + cfg.Owner + "\r")
	s.waitFor("Account created")
	if !strings.Contains(s.plain(), "owner account created") {
		t.Fatalf("done screen missing owner note:\n%s", s.plain())
	}
	s.send("\r")
	s.waitExit()

	owner, err := st.UserByUsername(cfg.Owner)
	if err != nil {
		t.Fatalf("owner not created: %v", err)
	}
	if !owner.IsOwner {
		t.Fatal("bootstrap user should be owner")
	}
	if ok, _ := st.KeyBelongsTo(cfg.Owner, fp); !ok {
		t.Fatal("owner key not enrolled")
	}

	// Once an owner exists, a blank code is no longer accepted.
	signer2, _ := newClientKey(t)
	s2 := dialSession(t, addr, "register", signer2)
	s2.waitFor("You're invited")
	s2.send("\r")
	s2.waitFor("an invite code is required")
	s2.send("\x03")
	s2.waitExit()
}

func TestRegisterReservedAndTakenUsername(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	now := time.Now()
	owner, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput("SHA256:owner"), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	const code = "SH-7K2Q-9FMA"
	if _, err := st.CreateInvite(code, owner.ID, now, 15*time.Minute); err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}

	signer, fp := newClientKey(t)
	s := dialSession(t, addr, "register", signer)
	s.waitFor("You're invited")
	s.send(code + "\r")
	s.waitFor("Pick a username")

	s.send("admin\r")
	s.waitFor("reserved")
	s.send("\x7f\x7f\x7f\x7f\x7f" + cfg.Owner + "\r")
	s.waitFor("that username is taken")
	s.send("\x7f\x7f\x7f\x7f\x7f\x7f" + "oliver2\r")
	s.waitFor("Account created")
	s.send("\r")
	s.waitExit()

	if ok, _ := st.KeyBelongsTo("oliver2", fp); !ok {
		t.Fatal("oliver2 key not enrolled")
	}
}

func TestLoginRejectsUnknownKeyAndPassword(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	if _, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput("SHA256:owner"), time.Now()); err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}

	other, _ := newClientKey(t)
	if client, err := gossh.Dial("tcp", addr, clientConfig(cfg.Owner, other)); err == nil {
		_ = client.Close()
		t.Fatal("login with an unknown key should be rejected")
	}
	if client, err := gossh.Dial("tcp", addr, clientConfig("nobody", other)); err == nil {
		_ = client.Close()
		t.Fatal("login for an unknown user should be rejected")
	}

	pwCfg := &gossh.ClientConfig{
		User:            cfg.Owner,
		Auth:            []gossh.AuthMethod{gossh.Password("hunter2")},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(),
		Timeout:         5 * time.Second,
	}
	if client, err := gossh.Dial("tcp", addr, pwCfg); err == nil {
		_ = client.Close()
		t.Fatal("password auth should be rejected")
	}
}
