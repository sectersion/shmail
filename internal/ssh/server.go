// Package sshserver wires shmail's Wish SSH server: public-key authentication
// against stored fingerprints, the register@ entry point, and Bubble Tea
// session middleware.
package sshserver

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/ssh"
	"charm.land/wish/v2"
	wishbtea "charm.land/wish/v2/bubbletea"
	"github.com/charmbracelet/colorprofile"
	gossh "golang.org/x/crypto/ssh"

	"github.com/sectersion/shmail/internal/config"
	"github.com/sectersion/shmail/internal/store"
)

// RegisterUser is the SSH username reserved for signup. It can never be
// claimed as an account name.
const RegisterUser = "register"

// RecoverUser is the SSH username reserved for the account-recovery wizard.
// It accepts any key and redeems a one-time recovery code to enroll it.
const RecoverUser = "recover"

// WhoUser is the SSH username reserved for the public presence listing. It
// accepts any key and prints who is online over SSH.
const WhoUser = "who"

// StatusUser is the read-only SSH health and send-budget entry point. It
// accepts any key: enrolled keys also get their account's mailbox summary.
const StatusUser = "status"

// HelpUser is the public command-reference entry point. It accepts any key
// and prints how to reach shmail's SSH endpoints and command mode.
const HelpUser = "help"

// FingerUser is the public user directory endpoint. It accepts any key and
// lists accounts that have not opted out of the directory.
const FingerUser = "finger"

// WhoisUser is the public channel/user directory endpoint. It accepts any key
// and never exposes DMs, invites, or hidden accounts.
const WhoisUser = "whois"

// SessionHandler builds the Bubble Tea model for an authenticated session.
// s.PublicKey() is the key that completed the SSH handshake.
type SessionHandler func(s ssh.Session, st *store.Store, cfg config.Config) (tea.Model, []tea.ProgramOption)

// CommandHandler serves non-interactive SSH commands such as
// `ssh user@host -p 2222 "search maya"`. It runs after key authentication and
// owns the session response.
type CommandHandler func(s ssh.Session, st *store.Store, cfg config.Config)

// New builds the Wish server with shmail's auth rules:
//
//   - register@, recover@, who@, status@, help@, finger@, and whois@ accept any key
//     (the handshake still proves the client owns it)
//   - every other username must present a key fingerprint enrolled on that account
//   - password and keyboard-interactive auth are always refused
func New(cfg config.Config, st *store.Store, logger *slog.Logger, handler SessionHandler, commands CommandHandler) (*ssh.Server, error) {
	hostKey := cfg.HostKeyPath()
	if err := os.MkdirAll(filepath.Dir(hostKey), 0o700); err != nil {
		return nil, fmt.Errorf("create host key directory: %w", err)
	}

	limiter := NewConnLimiter(DefaultConnLimitConfig())
	srv, err := wish.NewServer(
		wish.WithAddress(cfg.SSHAddr),
		wish.WithHostKeyPath(hostKey),
		wish.WithPublicKeyAuth(func(ctx ssh.Context, key ssh.PublicKey) bool {
			user := ctx.User()
			ip := remoteHost(ctx.RemoteAddr())
			if limiter.Blocked(ip) {
				logger.Warn("ssh auth rejected: address temporarily blocked", "user", user, "remote", ip)
				RecordAuthIncident(ip, user, gossh.FingerprintSHA256(key), "blocked address", true)
				return false
			}
			fp := gossh.FingerprintSHA256(key)
			if isPublicUser(user) {
				return true
			}
			ok, err := st.KeyBelongsTo(user, fp)
			if err != nil {
				logger.Error("ssh auth lookup failed", "user", user, "err", err)
				limiter.RecordAuthFailure(ip)
				RecordAuthIncident(ip, user, fp, "auth lookup failed", false)
				return false
			}
			if !ok {
				blocked := limiter.RecordAuthFailure(ip)
				if blocked {
					logger.Warn("ssh auth failures triggered temporary block", "remote", ip)
				}
				RecordAuthIncident(ip, user, fp, "unknown key", blocked)
				logger.Info("ssh auth rejected unknown key", "user", user, "fingerprint", fp, "remote", ctx.RemoteAddr())
			}
			return ok
		}),
		wish.WithPasswordAuth(func(ctx ssh.Context, _ string) bool {
			ip := remoteHost(ctx.RemoteAddr())
			blocked := limiter.RecordAuthFailure(ip)
			if blocked {
				logger.Warn("ssh auth failures triggered temporary block", "remote", ip)
			}
			RecordAuthIncident(ip, ctx.User(), "", "password auth refused", blocked)
			return false
		}),
		wish.WithKeyboardInteractiveAuth(func(ctx ssh.Context, _ gossh.KeyboardInteractiveChallenge) bool {
			ip := remoteHost(ctx.RemoteAddr())
			blocked := limiter.RecordAuthFailure(ip)
			if blocked {
				logger.Warn("ssh auth failures triggered temporary block", "remote", ip)
			}
			RecordAuthIncident(ip, ctx.User(), "", "keyboard-interactive refused", blocked)
			return false
		}),
		wish.WithMiddleware(
			wishbtea.MiddlewareWithProgramHandler(func(s ssh.Session) *tea.Program {
				m, opts := handler(s, st, cfg)
				if m == nil {
					return nil
				}
				envs := s.Environ()
				if pty, _, ok := s.Pty(); ok {
					envs = append(envs, "TERM="+pty.Term)
				}
				all := make([]tea.ProgramOption, 0, len(opts)+7)
				all = append(all, opts...)
				all = append(all, wishbtea.MakeOptions(s)...)
				// The SSH session is not an *os.File, so Bubble Tea's default
				// detection sees no TTY and strips all color. Derive the profile
				// from the client's environment instead.
				all = append(all, tea.WithColorProfile(sessionColorProfile(envs)))
				if runtime.GOOS == "windows" {
					all = append(all, tea.WithOutput(newlineWriter{s}))
				}
				return tea.NewProgram(m, all...)
			}),
			commandMiddleware(st, cfg, commands),
			recordAuthSuccessMiddleware(st, limiter, logger),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("create ssh server: %w", err)
	}
	if err := os.Chmod(hostKey, 0o600); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("secure ssh host key permissions: %w", err)
	}
	srv.ConnCallback = func(_ ssh.Context, conn net.Conn) net.Conn {
		if !limiter.AllowConn(remoteHost(conn.RemoteAddr())) {
			logger.Warn("ssh connection rate limited", "remote", conn.RemoteAddr())
			RecordAuthIncident(remoteHost(conn.RemoteAddr()), "", "", "connection rate limited", false)
			return nil
		}
		return conn
	}
	return srv, nil
}

func isPublicUser(user string) bool {
	switch user {
	case RegisterUser, RecoverUser, WhoUser, StatusUser, HelpUser, FingerUser, WhoisUser:
		return true
	}
	return false
}

// recordAuthSuccessMiddleware runs only after SSH has verified the client's
// signature, so unsigned public-key queries cannot reset the failure limiter
// or spoof a key's last-used timestamp.
func recordAuthSuccessMiddleware(st *store.Store, limiter *ConnLimiter, logger *slog.Logger) wish.Middleware {
	return func(next ssh.Handler) ssh.Handler {
		return func(s ssh.Session) {
			user := s.User()
			if !isPublicUser(user) {
				if key := s.PublicKey(); key != nil {
					fp := gossh.FingerprintSHA256(key)
					limiter.RecordAuthSuccess(remoteHost(s.RemoteAddr()))
					if err := st.TouchKeyLastUsed(user, fp, time.Now()); err != nil {
						logger.Error("update ssh key last used failed", "user", user, "err", err)
					}
				}
			}
			next(s)
		}
	}
}

func commandMiddleware(st *store.Store, cfg config.Config, handler CommandHandler) wish.Middleware {
	return func(next ssh.Handler) ssh.Handler {
		return func(s ssh.Session) {
			user := s.User()
			if len(s.Command()) == 0 && user != WhoUser && user != StatusUser && user != HelpUser && user != FingerUser && user != WhoisUser {
				next(s)
				return
			}
			if handler == nil {
				_, _ = fmt.Fprintln(s.Stderr(), "command mode is not configured")
				_ = s.Exit(1)
				return
			}
			handler(s, st, cfg)
		}
	}
}

// sessionColorProfile picks the renderer color profile from the SSH client's
// environment. It keeps colorprofile's NO_COLOR, dumb-terminal, screen, and
// tmux handling, and upgrades xterm-256color clients to direct color: Windows
// Terminal and iTerm2 report xterm-256color over SSH, speak 24-bit color, and
// neither answer XTGETTCAP nor forward COLORTERM.
func sessionColorProfile(envs []string) colorprofile.Profile {
	profile := colorprofile.Env(envs)
	if profile < colorprofile.ANSI256 || profile == colorprofile.TrueColor {
		return profile
	}
	term := ""
	for _, kv := range envs {
		if v, ok := strings.CutPrefix(kv, "TERM="); ok {
			term = v
		}
	}
	if strings.HasPrefix(term, "screen") || strings.HasPrefix(term, "tmux") {
		return profile
	}
	if strings.HasPrefix(term, "xterm") || strings.Contains(term, "256color") {
		return colorprofile.TrueColor
	}
	return profile
}

// newlineWriter turns bare LF bytes into an explicit cursor-down move. On
// Windows, SSH PTY sessions rewrite every LF to CRLF before it reaches the
// client, while Bubble Tea's renderer assumes LF keeps the cursor's column
// (its newline mapping is off on Windows) and builds relative moves on that
// assumption. The CRLF reset drops those writes into column 0. An explicit
// CSI cursor-down keeps the renderer's model and the screen in agreement.
type newlineWriter struct {
	w io.Writer
}

func (n newlineWriter) Write(p []byte) (int, error) {
	if !bytes.ContainsRune(p, '\n') {
		return n.w.Write(p)
	}
	var b bytes.Buffer
	b.Grow(len(p) + 8)
	for _, c := range p {
		if c == '\n' {
			b.WriteString("\x1b[1B")
			continue
		}
		b.WriteByte(c)
	}
	if _, err := n.w.Write(b.Bytes()); err != nil {
		return 0, err
	}
	return len(p), nil
}
