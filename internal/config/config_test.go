package config

import (
	"path/filepath"
	"strings"
	"testing"
)

var allEnv = []string{
	"SHMAIL_DOMAIN", "SHMAIL_OWNER", "SHMAIL_DB", "SHMAIL_SSH_ADDR",
	"SHMAIL_HTTP_ADDR", "SHMAIL_DAILY_SEND_BUDGET", "RESEND_API_KEY",
	"RESEND_WEBHOOK_SECRET", "SHMAIL_SEED_DEMO",
}

func clearEnv(t *testing.T) {
	t.Helper()
	for _, k := range allEnv {
		t.Setenv(k, "")
	}
}

func TestLoadDefaults(t *testing.T) {
	clearEnv(t)
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Domain != "shmail.vaultless.dev" {
		t.Errorf("Domain = %q", c.Domain)
	}
	if c.Owner != "oliver" {
		t.Errorf("Owner = %q", c.Owner)
	}
	if c.DB != filepath.Join("data", "shmail.db") {
		t.Errorf("DB = %q", c.DB)
	}
	if c.SSHAddr != ":2222" {
		t.Errorf("SSHAddr = %q", c.SSHAddr)
	}
	if c.HTTPAddr != "127.0.0.1:8789" {
		t.Errorf("HTTPAddr = %q", c.HTTPAddr)
	}
	if c.DailySendBudget != 60 {
		t.Errorf("DailySendBudget = %d", c.DailySendBudget)
	}
	if c.ResendAPIKey != "" || c.ResendWebhookSecret != "" {
		t.Errorf("resend secrets should default empty")
	}
	if c.SeedDemo {
		t.Errorf("SeedDemo should default false")
	}
	if got, want := c.HostKeyPath(), filepath.Join("data", "host_key"); got != want {
		t.Errorf("HostKeyPath = %q, want %q", got, want)
	}
}

func TestLoadOverrides(t *testing.T) {
	clearEnv(t)
	t.Setenv("SHMAIL_DOMAIN", "Mail.Example.COM")
	t.Setenv("SHMAIL_OWNER", "Maya")
	t.Setenv("SHMAIL_DB", filepath.Join("srv", "shmail", "data", "shmail.db"))
	t.Setenv("SHMAIL_SSH_ADDR", "0.0.0.0:2222")
	t.Setenv("SHMAIL_HTTP_ADDR", "127.0.0.1:9000")
	t.Setenv("SHMAIL_DAILY_SEND_BUDGET", "25")
	t.Setenv("RESEND_API_KEY", "  re_test  ")
	t.Setenv("RESEND_WEBHOOK_SECRET", "  whsec_test  ")
	t.Setenv("SHMAIL_SEED_DEMO", "1")

	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Domain != "mail.example.com" {
		t.Errorf("Domain = %q, want lowercase", c.Domain)
	}
	if c.Owner != "maya" {
		t.Errorf("Owner = %q", c.Owner)
	}
	if c.DailySendBudget != 25 {
		t.Errorf("DailySendBudget = %d", c.DailySendBudget)
	}
	if c.ResendAPIKey != "re_test" || c.ResendWebhookSecret != "whsec_test" {
		t.Errorf("resend secrets not loaded or trimmed: key=%q secret=%q", c.ResendAPIKey, c.ResendWebhookSecret)
	}
	if !c.SeedDemo {
		t.Errorf("SeedDemo should be true")
	}
	if got, want := c.HostKeyPath(), filepath.Join("srv", "shmail", "data", "host_key"); got != want {
		t.Errorf("HostKeyPath = %q, want %q", got, want)
	}
}

func TestLoadInvalid(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"bad domain", map[string]string{"SHMAIL_DOMAIN": "not a domain"}, "SHMAIL_DOMAIN"},
		{"scheme in domain", map[string]string{"SHMAIL_DOMAIN": "https://shmail.dev"}, "SHMAIL_DOMAIN"},
		{"short owner", map[string]string{"SHMAIL_OWNER": "ol"}, "SHMAIL_OWNER"},
		{"bad owner chars", map[string]string{"SHMAIL_OWNER": "oliver!"}, "SHMAIL_OWNER"},
		{"reserved owner register", map[string]string{"SHMAIL_OWNER": "register"}, "SHMAIL_OWNER"},
		{"reserved owner recover", map[string]string{"SHMAIL_OWNER": "recover"}, "SHMAIL_OWNER"},
		{"reserved owner status", map[string]string{"SHMAIL_OWNER": "status"}, "SHMAIL_OWNER"},
		{"reserved owner help", map[string]string{"SHMAIL_OWNER": "help"}, "SHMAIL_OWNER"},
		{"bad ssh addr", map[string]string{"SHMAIL_SSH_ADDR": "2222"}, "SHMAIL_SSH_ADDR"},
		{"bad ssh port", map[string]string{"SHMAIL_SSH_ADDR": ":99999"}, "SHMAIL_SSH_ADDR"},
		{"bad http addr", map[string]string{"SHMAIL_HTTP_ADDR": "localhost"}, "SHMAIL_HTTP_ADDR"},
		{"non-numeric budget", map[string]string{"SHMAIL_DAILY_SEND_BUDGET": "lots"}, "SHMAIL_DAILY_SEND_BUDGET"},
		{"zero budget", map[string]string{"SHMAIL_DAILY_SEND_BUDGET": "0"}, "SHMAIL_DAILY_SEND_BUDGET"},
		{"negative budget", map[string]string{"SHMAIL_DAILY_SEND_BUDGET": "-5"}, "SHMAIL_DAILY_SEND_BUDGET"},
		{"bad seed", map[string]string{"SHMAIL_SEED_DEMO": "maybe"}, "SHMAIL_SEED_DEMO"},
		{"zero ssh port", map[string]string{"SHMAIL_SSH_ADDR": ":0"}, "SHMAIL_SSH_ADDR"},
		{"zero http port", map[string]string{"SHMAIL_HTTP_ADDR": "127.0.0.1:0"}, "SHMAIL_HTTP_ADDR"},
		{"bad resend api key", map[string]string{"RESEND_API_KEY": "sk_test"}, "RESEND_API_KEY"},
		{"bad webhook secret", map[string]string{"RESEND_WEBHOOK_SECRET": "secret_test"}, "RESEND_WEBHOOK_SECRET"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			_, err := Load()
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want it to mention %q", err, tc.want)
			}
		})
	}
}
