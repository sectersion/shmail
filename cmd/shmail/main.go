// Command shmail is the shmail SSH server. Right now it is the baseline
// skeleton: a Wish server on :2222 that serves a Hello World Bubble Tea app
// over SSH.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/ssh"
	"charm.land/wish/v2"
	wishbtea "charm.land/wish/v2/bubbletea"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	addr := envOr("SHMAIL_SSH_ADDR", ":2222")
	hostKey := envOr("SHMAIL_HOST_KEY", filepath.Join("data", "host_key"))
	if err := os.MkdirAll(filepath.Dir(hostKey), 0o700); err != nil {
		logger.Error("create host key directory", "err", err)
		os.Exit(1)
	}

	srv, err := wish.NewServer(
		wish.WithAddress(addr),
		wish.WithHostKeyPath(hostKey),
		wish.WithMiddleware(wishbtea.Middleware(helloHandler)),
	)
	if err != nil {
		logger.Error("create ssh server", "err", err)
		os.Exit(1)
	}

	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGTERM)

	go func() {
		logger.Info("shmail ssh server listening", "addr", addr, "try", "ssh -p 2222 localhost")
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, ssh.ErrServerClosed) {
			logger.Error("ssh server stopped", "err", err)
			os.Exit(1)
		}
	}()

	<-done
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil && !errors.Is(err, ssh.ErrServerClosed) {
		logger.Error("shutdown ssh server", "err", err)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func helloHandler(s ssh.Session) (tea.Model, []tea.ProgramOption) {
	return helloModel{user: s.User()}, nil
}

type helloModel struct {
	user string
}

func (m helloModel) Init() tea.Cmd { return nil }

func (m helloModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "q", "ctrl+c", "esc":
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m helloModel) View() tea.View {
	name := m.user
	if name == "" {
		name = "world"
	}
	return tea.NewView("Hello, " + name + "! This is shmail over SSH.\n\nPress q to quit.\n")
}
