package main

import (
	"testing"

	gossh "golang.org/x/crypto/ssh"
)

func TestSSHAuthFailuresTemporarilyBlockAddress(t *testing.T) {
	cfg, _, addr := newTestServer(t)
	other, _ := newClientKey(t)

	for i := 0; i < 8; i++ {
		client, err := gossh.Dial("tcp", addr, clientConfig(cfg.Owner, other))
		if err == nil {
			_ = client.Close()
			t.Fatalf("attempt %d unexpectedly authenticated", i+1)
		}
	}

	signer, _ := newClientKey(t)
	client, err := gossh.Dial("tcp", addr, clientConfig("register", signer))
	if err == nil {
		_ = client.Close()
		t.Fatal("blocked address should not be allowed to connect")
	}
}
