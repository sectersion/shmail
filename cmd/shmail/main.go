// Command shmail is the shmail SSH server: a Wish server that serves the
// register wizard at register@, the recovery wizard at recover@, and the
// signed-in inbox at every other username, with public-key authentication
// against the SQLite store.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/ssh"
	gossh "golang.org/x/crypto/ssh"

	"github.com/sectersion/shmail/internal/config"
	"github.com/sectersion/shmail/internal/mail"
	"github.com/sectersion/shmail/internal/presence"
	"github.com/sectersion/shmail/internal/resend"
	sshserver "github.com/sectersion/shmail/internal/ssh"
	"github.com/sectersion/shmail/internal/store"
	"github.com/sectersion/shmail/internal/tui"
	"github.com/sectersion/shmail/internal/webhook"
)

// demoInviteCode is the known code SHMAIL_SEED_DEMO creates for local testing.
const demoInviteCode = "SH-7K2Q-9FMA"

// activePresence is the process-wide live SSH session registry.
var activePresence = presence.New(presence.DefaultIdleAfter)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg, err := config.Load()
	if err != nil {
		logger.Error("load config", "err", err)
		os.Exit(1)
	}

	st, err := store.Open(cfg.DB)
	if err != nil {
		logger.Error("open database", "db", cfg.DB, "err", err)
		os.Exit(1)
	}
	defer func() { _ = st.Close() }()

	if cfg.SeedDemo {
		seedDemoInvite(st, cfg, logger)
		seedDemoMail(st, cfg, logger)
		seedDemoChat(st, cfg, logger)
	}

	srv, err := sshserver.New(cfg, st, logger, sessionHandler, runCommand)
	if err != nil {
		logger.Error("create ssh server", "err", err)
		os.Exit(1)
	}

	mux := http.NewServeMux()
	mux.Handle("/webhooks/resend", webhook.NewHandler(webhook.Config{
		Store:  st,
		Mailer: resend.New(cfg.ResendAPIKey),
		Secret: cfg.ResendWebhookSecret,
		Domain: cfg.Domain,
		Logger: logger,
	}))
	httpSrv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	worker := newOutboundWorker(st, resend.New(cfg.ResendAPIKey), logger)
	workerCtx, stopWorker := context.WithCancel(context.Background())
	defer stopWorker()
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		worker.Run(workerCtx)
	}()

	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGTERM)

	go func() {
		logger.Info("shmail ssh server listening", "addr", cfg.SSHAddr, "domain", cfg.Domain, "owner", cfg.Owner, "try", "ssh -p "+sshPortFromAddr(cfg.SSHAddr)+" register@localhost")
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, ssh.ErrServerClosed) {
			logger.Error("ssh server stopped", "err", err)
			os.Exit(1)
		}
	}()
	go func() {
		logger.Info("shmail webhook server listening", "addr", cfg.HTTPAddr, "path", "/webhooks/resend")
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("webhook server stopped", "err", err)
			os.Exit(1)
		}
	}()

	<-done
	stopWorker()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil && !errors.Is(err, ssh.ErrServerClosed) {
		logger.Error("shutdown ssh server", "err", err)
	}
	if err := httpSrv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("shutdown webhook server", "err", err)
	}
	select {
	case <-workerDone:
	case <-time.After(5 * time.Second):
		logger.Warn("outbound worker did not stop before shutdown timeout")
	}
}

func seedDemoInvite(st *store.Store, cfg config.Config, logger *slog.Logger) {
	ok, err := st.SeedDemoInvite(cfg.Owner, demoInviteCode, time.Now(), 24*time.Hour)
	if err != nil {
		logger.Error("seed demo invite", "err", err)
		return
	}
	if !ok {
		logger.Info("demo invite skipped: owner is not registered yet", "owner", cfg.Owner)
		return
	}
	logger.Info("seeded demo invite", "code", demoInviteCode, "valid_for", "24h")
}

func seedDemoMail(st *store.Store, cfg config.Config, logger *slog.Logger) {
	owner, err := st.UserByUsername(cfg.Owner)
	if err != nil {
		logger.Info("demo mail skipped: owner is not registered yet", "owner", cfg.Owner)
		return
	}
	seeded, err := st.SeedDemoMail(owner.ID, owner.Username+"@"+cfg.Domain, time.Now())
	if err != nil {
		logger.Error("seed demo mail", "err", err)
		return
	}
	if !seeded {
		logger.Info("demo mail skipped: owner already has threads", "owner", cfg.Owner)
		return
	}
	logger.Info("seeded demo mail", "owner", cfg.Owner)
}

func seedDemoChat(st *store.Store, cfg config.Config, logger *slog.Logger) {
	owner, err := st.UserByUsername(cfg.Owner)
	if err != nil {
		logger.Info("demo chat skipped: owner is not registered yet", "owner", cfg.Owner)
		return
	}
	seeded, err := st.SeedDemoChat(owner.ID, time.Now())
	if err != nil {
		logger.Error("seed demo chat", "err", err)
		return
	}
	if !seeded {
		logger.Info("demo chat skipped: chat channels already exist")
		return
	}
	logger.Info("seeded demo chat", "owner", cfg.Owner)
}

// sessionHandler routes register@ to the signup wizard, recover@ to the
// recovery wizard, and everyone else to their signed-in inbox.
func sessionHandler(s ssh.Session, st *store.Store, cfg config.Config) (tea.Model, []tea.ProgramOption) {
	if s.User() == sshserver.RegisterUser {
		remote := ""
		if addr := s.RemoteAddr(); addr != nil {
			remote = addr.String()
		}
		backend := registerBackend{st: st, cfg: cfg, key: keyInputFromSSH(s.PublicKey()), remote: remote}
		return tui.NewRegisterSession(backend), nil
	}
	if s.User() == sshserver.RecoverUser {
		backend := recoverBackend{st: st, cfg: cfg, key: keyInputFromSSH(s.PublicKey()), presence: activePresence}
		return tui.NewRecoverSession(backend), nil
	}
	u, err := st.UserByUsername(s.User())
	if err != nil {
		return nil, nil
	}
	keyType, fp := "", ""
	if key := s.PublicKey(); key != nil {
		keyType = keyTypeLabel(key.Type())
		fp = gossh.FingerprintSHA256(key)
	}
	loginDetail := "signed in"
	if keyType != "" {
		loginDetail += " with " + keyType
	}
	if fp != "" {
		loginDetail += " " + shortFingerprint(fp)
	}
	remote := ""
	if addr := s.RemoteAddr(); addr != nil {
		remote = addr.String()
	}
	sessionID := activePresence.Add(u.Username, fp, remote)
	activePresence.SetRevoke(sessionID, func() { _ = s.Close() })
	go func() {
		<-s.Context().Done()
		activePresence.Remove(sessionID)
	}()
	if err := st.AddAccountEvent(u.ID, "login", loginDetail, u.Username, time.Now()); err != nil {
		slog.Default().Error("record login event", "user", u.Username, "err", err)
	}
	settings, err := st.GetUserSettings(u.ID)
	if err != nil {
		slog.Default().Error("load user settings", "user", u.Username, "err", err)
		settings = store.UserSettings{}
	}
	acct := tui.Account{
		Username:         u.Username,
		Email:            u.Username + "@" + cfg.Domain,
		IsOwner:          u.IsOwner,
		KeyType:          keyType,
		KeyFP:            shortFingerprint(fp),
		Timezone:         settings.Timezone,
		Theme:            settings.Theme,
		NotificationsOff: settings.NotificationsOff,
		DirectoryHidden:  settings.DirectoryHidden,
	}
	backend := inboxBackend{
		st:        st,
		user:      u,
		cfg:       cfg,
		sessionFP: fp,
		presence:  activePresence,
		sessionID: sessionID,
		mailer:    resend.New(cfg.ResendAPIKey),
		limits: store.SendLimits{
			PerUserDay: perUserDayLimit,
			PerUserMin: perUserMinLimit,
			GlobalDay:  cfg.DailySendBudget,
		},
	}
	return tui.NewInboxSession(acct, backend), nil
}

func keyInputFromSSH(key ssh.PublicKey) store.KeyInput {
	if key == nil {
		return store.KeyInput{}
	}
	return store.KeyInput{
		Fingerprint: gossh.FingerprintSHA256(key),
		PublicKey:   strings.TrimSpace(string(gossh.MarshalAuthorizedKey(key))),
		KeyType:     key.Type(),
	}
}

// registerBackend implements tui.RegisterBackend on top of the store.
type registerBackend struct {
	st     *store.Store
	cfg    config.Config
	key    store.KeyInput
	remote string
}

func isLoopbackRemote(addr string) bool {
	if strings.TrimSpace(addr) == "" {
		return true
	}
	host := addr
	if h, _, err := net.SplitHostPort(addr); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return strings.EqualFold(host, "localhost")
}

func (b registerBackend) bootstrapAllowed() error {
	if isLoopbackRemote(b.remote) {
		return nil
	}
	return errors.New("first-owner setup is only available from localhost — create the owner account locally or pre-seed the database")
}

func (b registerBackend) KeyInfo() (keyType, fingerprint string) {
	return b.key.KeyType, b.key.Fingerprint
}

func (b registerBackend) Domain() string { return b.cfg.Domain }

func (b registerBackend) Port() string { return sshPortFromAddr(b.cfg.SSHAddr) }

func (b registerBackend) CheckInvite(code string) error {
	if code == "" {
		n, err := b.st.CountUsers()
		if err != nil {
			return errors.New("couldn't reach the server right now — try again")
		}
		if n == 0 {
			return b.bootstrapAllowed()
		}
		return errors.New("an invite code is required")
	}
	return friendlyInviteErr(b.st.CheckInvite(code, time.Now()))
}

func (b registerBackend) CheckUsername(code, username string) error {
	if err := mail.ValidateUsername(username); err != nil {
		if errors.Is(err, mail.ErrUsernameReserved) {
			return errors.New("that username is reserved — pick another")
		}
		return errors.New("3–30 chars: letters, numbers, . _ - (start with a letter or number)")
	}
	if code == "" {
		n, err := b.st.CountUsers()
		if err != nil {
			return errors.New("couldn't reach the server right now — try again")
		}
		if n != 0 {
			return errors.New("an invite code is required")
		}
		if err := b.bootstrapAllowed(); err != nil {
			return err
		}
		if username != b.cfg.Owner {
			return fmt.Errorf("the first account must be the owner username (%s)", b.cfg.Owner)
		}
		return nil
	}
	taken, err := b.st.UsernameTaken(username)
	if err != nil {
		return errors.New("couldn't check that username right now — try again")
	}
	if taken {
		return errors.New("that username is taken — try another")
	}
	return nil
}

func (b registerBackend) Register(code, username string) (tui.Account, error) {
	if err := mail.ValidateUsername(username); err != nil {
		if errors.Is(err, mail.ErrUsernameReserved) {
			return tui.Account{}, errors.New("that username is reserved — pick another")
		}
		return tui.Account{}, errors.New("3–30 chars: letters, numbers, . _ - (start with a letter or number)")
	}
	now := time.Now()
	var (
		u   store.User
		err error
	)
	if code == "" {
		if err := b.bootstrapAllowed(); err != nil {
			return tui.Account{}, err
		}
		u, err = b.st.RegisterOwner(b.cfg.Owner, username, b.key, now)
	} else {
		u, err = b.st.RegisterWithInvite(code, username, b.key, now)
	}
	if err != nil {
		return tui.Account{}, friendlyRegisterErr(err, b.cfg.Owner)
	}
	if err := insertWelcomeMessage(b.st, u, b.cfg, now); err != nil {
		slog.Default().Warn("insert welcome message", "user", u.Username, "err", err)
	}
	return tui.Account{Username: u.Username, Email: u.Username + "@" + b.cfg.Domain}, nil
}

func insertWelcomeMessage(st *store.Store, u store.User, cfg config.Config, now time.Time) error {
	addr := u.Username + "@" + cfg.Domain
	body := fmt.Sprintf("you're in — ssh %s -p %s\n\n"+
		"Try :help for the key map. Add a backup SSH key with :keys add, and generate one-time recovery codes with :recovery — there is no password reset.\n\n"+
		"— shmail", addr, sshPortFromAddr(cfg.SSHAddr))
	_, _, err := st.InsertInbound(store.InboundRequest{
		UserID:     u.ID,
		ResendID:   "local-welcome-" + u.Username,
		FromName:   "shmail",
		FromAddr:   "shmail@" + cfg.Domain,
		ToAddrs:    []string{addr},
		Subject:    "You're in — shmail",
		BodyText:   body,
		ReceivedAt: now,
	})
	return err
}

func friendlyInviteErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrInviteExpired):
		return errors.New("that code expired — invite codes are only good for 15 minutes")
	case errors.Is(err, store.ErrInviteUsed):
		return errors.New("that code has already been used — each invite works once")
	case errors.Is(err, store.ErrInviteNotFound):
		return errors.New("that invite code wasn't found — check it and try again")
	case errors.Is(err, store.ErrInviteNotOwner):
		return errors.New("that code isn't a valid invite")
	default:
		return errors.New("couldn't check that invite code right now — try again")
	}
}

func friendlyRegisterErr(err error, owner string) error {
	switch {
	case errors.Is(err, store.ErrUsernameTaken):
		return errors.New("that username is taken — try another")
	case errors.Is(err, store.ErrKeyExists):
		return errors.New("this SSH key is already registered on another account")
	case errors.Is(err, store.ErrOwnerExists):
		return errors.New("an owner is already registered — an invite code is required")
	case errors.Is(err, store.ErrOwnerName):
		return fmt.Errorf("the first account must be the owner username (%s)", owner)
	case errors.Is(err, store.ErrInviteExpired), errors.Is(err, store.ErrInviteUsed),
		errors.Is(err, store.ErrInviteNotFound), errors.Is(err, store.ErrInviteNotOwner):
		return friendlyInviteErr(err)
	default:
		return errors.New("couldn't create the account right now — try again")
	}
}
