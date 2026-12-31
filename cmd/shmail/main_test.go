package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"charm.land/wish/v2"
	wishbtea "charm.land/wish/v2/bubbletea"
	"charm.land/wish/v2/testsession"
	gossh "golang.org/x/crypto/ssh"
)

func TestHelloOverSSH(t *testing.T) {
	srv, err := wish.NewServer(
		wish.WithHostKeyPath(filepath.Join(t.TempDir(), "host_key")),
		wish.WithMiddleware(wishbtea.Middleware(helloHandler)),
	)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	cfg := &gossh.ClientConfig{
		User: "oliver",
		Auth: []gossh.AuthMethod{gossh.Password("anything")},
	}
	sess := testsession.New(t, srv, cfg)
	if err := sess.RequestPty("xterm-256color", 24, 80, gossh.TerminalModes{}); err != nil {
		t.Fatalf("request pty: %v", err)
	}
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	defer inR.Close()
	defer inW.Close()
	sess.Stdin = inR

	out, err := sess.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	if err := sess.Shell(); err != nil {
		t.Fatalf("shell: %v", err)
	}

	type chunk struct {
		data []byte
		err  error
	}
	ch := make(chan chunk, 16)
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := out.Read(b)
			if n > 0 {
				ch <- chunk{data: append([]byte(nil), b[:n]...)}
			}
			if err != nil {
				ch <- chunk{err: err}
				return
			}
		}
	}()

	var got strings.Builder
	deadline := time.After(5 * time.Second)
	for !strings.Contains(got.String(), "Hello, oliver!") {
		select {
		case c := <-ch:
			if len(c.data) > 0 {
				got.Write(c.data)
			}
			if c.err != nil {
				t.Fatalf("output closed before hello: %v; got %q", c.err, got.String())
			}
		case <-deadline:
			t.Fatalf("timed out waiting for hello; got %q", got.String())
		}
	}
	if !strings.Contains(got.String(), "This is shmail over SSH.") {
		t.Fatalf("missing hello text; got %q", got.String())
	}

	if _, err := inW.Write([]byte("q")); err != nil {
		t.Fatalf("write q: %v", err)
	}
	waitDone := make(chan error, 1)
	go func() { waitDone <- sess.Wait() }()
	select {
	case err := <-waitDone:
		if err != nil {
			t.Fatalf("session wait: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("session did not exit after q")
	}
}
