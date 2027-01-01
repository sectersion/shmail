// Package config parses and validates shmail's environment configuration.
package config

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/sectersion/shmail/internal/mail"
)

// Config is everything shmail reads from the environment. Only the two Resend
// values are secrets; everything else has a working local default.
type Config struct {
	Domain              string
	Owner               string
	DB                  string
	SSHAddr             string
	HTTPAddr            string
	DailySendBudget     int
	ResendAPIKey        string
	ResendWebhookSecret string
	SeedDemo            bool
}

var domainRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// Load reads the shmail environment variables, applies defaults, and validates
// the result.
func Load() (Config, error) {
	c := Config{
		Domain:              envOr("SHMAIL_DOMAIN", "shmail.vaultless.dev"),
		Owner:               envOr("SHMAIL_OWNER", "oliver"),
		DB:                  envOr("SHMAIL_DB", filepath.Join("data", "shmail.db")),
		SSHAddr:             envOr("SHMAIL_SSH_ADDR", ":2222"),
		HTTPAddr:            envOr("SHMAIL_HTTP_ADDR", "127.0.0.1:8789"),
		ResendAPIKey:        strings.TrimSpace(os.Getenv("RESEND_API_KEY")),
		ResendWebhookSecret: strings.TrimSpace(os.Getenv("RESEND_WEBHOOK_SECRET")),
	}

	budget := envOr("SHMAIL_DAILY_SEND_BUDGET", "60")
	n, err := strconv.Atoi(budget)
	if err != nil {
		return Config{}, fmt.Errorf("SHMAIL_DAILY_SEND_BUDGET %q: %w", budget, err)
	}
	c.DailySendBudget = n

	seed := strings.TrimSpace(os.Getenv("SHMAIL_SEED_DEMO"))
	if seed != "" {
		v, err := strconv.ParseBool(seed)
		if err != nil {
			return Config{}, fmt.Errorf("SHMAIL_SEED_DEMO %q: %w", seed, err)
		}
		c.SeedDemo = v
	}

	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// Validate checks every field and normalizes the domain to lowercase.
func (c *Config) Validate() error {
	c.Domain = strings.ToLower(strings.TrimSpace(c.Domain))
	if !domainRe.MatchString(c.Domain) {
		return fmt.Errorf("SHMAIL_DOMAIN %q is not a valid domain", c.Domain)
	}
	c.Owner = strings.ToLower(strings.TrimSpace(c.Owner))
	if err := mail.ValidateUsername(c.Owner); err != nil {
		return fmt.Errorf("SHMAIL_OWNER %q: %w", c.Owner, err)
	}
	if strings.TrimSpace(c.DB) == "" {
		return fmt.Errorf("SHMAIL_DB must not be empty")
	}
	if err := validateAddr("SHMAIL_SSH_ADDR", c.SSHAddr); err != nil {
		return err
	}
	if err := validateAddr("SHMAIL_HTTP_ADDR", c.HTTPAddr); err != nil {
		return err
	}
	if c.DailySendBudget < 1 {
		return fmt.Errorf("SHMAIL_DAILY_SEND_BUDGET must be at least 1, got %d", c.DailySendBudget)
	}
	if c.ResendAPIKey != "" && !strings.HasPrefix(c.ResendAPIKey, "re_") {
		return fmt.Errorf("RESEND_API_KEY must start with re_")
	}
	if c.ResendWebhookSecret != "" && !strings.HasPrefix(c.ResendWebhookSecret, "whsec_") {
		return fmt.Errorf("RESEND_WEBHOOK_SECRET must start with whsec_")
	}
	return nil
}

func validateAddr(name, addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("%s %q: %w", name, addr, err)
	}
	_ = host
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("%s %q has an invalid port", name, addr)
	}
	return nil
}

// HostKeyPath is where the SSH server keeps its host key: next to the SQLite
// database, so both live in the same persistent data directory.
func (c Config) HostKeyPath() string {
	return filepath.Join(filepath.Dir(c.DB), "host_key")
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
