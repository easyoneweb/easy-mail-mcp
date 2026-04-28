package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad_DefaultsApplied(t *testing.T) {
	clearEnv(t)
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.BindAddr != "127.0.0.1:8765" {
		t.Errorf("default BindAddr = %q, want 127.0.0.1:8765", cfg.BindAddr)
	}
	if cfg.IMAP.Port != 993 || !cfg.IMAP.UseTLS {
		t.Errorf("IMAP defaults: port=%d use_tls=%v, want 993/true", cfg.IMAP.Port, cfg.IMAP.UseTLS)
	}
	if cfg.SMTP.Port != 465 || !cfg.SMTP.UseTLS {
		t.Errorf("SMTP defaults: port=%d use_tls=%v, want 465/true", cfg.SMTP.Port, cfg.SMTP.UseTLS)
	}
}

func TestLoad_FileThenEnv(t *testing.T) {
	clearEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	contents := `{
		"from": "agent@example.com",
		"imap": {"host":"imap.example.com","username":"u","password":"p"},
		"smtp": {"host":"smtp.example.com","username":"u","password":"p"}
	}`
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("EASYMAIL_FROM", "override@example.com")
	t.Setenv("EASYMAIL_IMAP_PORT", "1993")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.From != "override@example.com" {
		t.Errorf("env should override file: got %q", cfg.From)
	}
	if cfg.IMAP.Host != "imap.example.com" {
		t.Errorf("file value should win when env unset: got %q", cfg.IMAP.Host)
	}
	if cfg.IMAP.Port != 1993 {
		t.Errorf("env int override: got %d", cfg.IMAP.Port)
	}
}

func TestLoad_MissingFileIsOK(t *testing.T) {
	clearEnv(t)
	t.Setenv("EASYMAIL_FROM", "x@y.com")
	t.Setenv("EASYMAIL_IMAP_HOST", "h")
	t.Setenv("EASYMAIL_IMAP_USERNAME", "u")
	t.Setenv("EASYMAIL_IMAP_PASSWORD", "p")
	t.Setenv("EASYMAIL_SMTP_HOST", "s")
	t.Setenv("EASYMAIL_SMTP_USERNAME", "u")
	t.Setenv("EASYMAIL_SMTP_PASSWORD", "p")

	cfg, err := Load("/nonexistent/path/config.json")
	if err != nil {
		t.Fatalf("missing file should not error: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("env-only config should validate: %v", err)
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr string
	}{
		{
			name:    "missing from",
			mutate:  func(c *Config) { c.From = "" },
			wantErr: "from is required",
		},
		{
			name:    "bad from",
			mutate:  func(c *Config) { c.From = "not-an-address" },
			wantErr: "not a valid RFC 5322",
		},
		{
			name:    "missing imap host",
			mutate:  func(c *Config) { c.IMAP.Host = "" },
			wantErr: "imap.host",
		},
		{
			name:    "imap port out of range",
			mutate:  func(c *Config) { c.IMAP.Port = 0 },
			wantErr: "imap.port",
		},
		{
			name:    "smtp tls conflict",
			mutate:  func(c *Config) { c.SMTP.UseTLS = true; c.SMTP.StartTLS = true },
			wantErr: "mutually exclusive",
		},
		{
			name:    "non-loopback without token",
			mutate:  func(c *Config) { c.BindAddr = "0.0.0.0:8765"; c.MCPToken = "" },
			wantErr: "mcp_token is required",
		},
		{
			name:   "loopback ok without token",
			mutate: func(c *Config) { c.MCPToken = "" },
		},
		{
			name:   "non-loopback with token ok",
			mutate: func(c *Config) { c.BindAddr = "0.0.0.0:8765"; c.MCPToken = "secret" },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := validBase()
			tt.mutate(&cfg)
			err := cfg.Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("expected no error, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("expected error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestLoad_TLSServerNameOverrides(t *testing.T) {
	clearEnv(t)
	t.Setenv("EASYMAIL_FROM", "x@y.com")
	t.Setenv("EASYMAIL_IMAP_HOST", "151.248.112.119")
	t.Setenv("EASYMAIL_IMAP_USERNAME", "u")
	t.Setenv("EASYMAIL_IMAP_PASSWORD", "p")
	t.Setenv("EASYMAIL_IMAP_TLS_SERVER_NAME", "mail.ncsemena.ru")
	t.Setenv("EASYMAIL_SMTP_HOST", "151.248.112.119")
	t.Setenv("EASYMAIL_SMTP_USERNAME", "u")
	t.Setenv("EASYMAIL_SMTP_PASSWORD", "p")
	t.Setenv("EASYMAIL_SMTP_TLS_SERVER_NAME", "mail.ncsemena.ru")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.IMAP.TLSServerName != "mail.ncsemena.ru" {
		t.Errorf("IMAP.TLSServerName = %q, want mail.ncsemena.ru", cfg.IMAP.TLSServerName)
	}
	if cfg.SMTP.TLSServerName != "mail.ncsemena.ru" {
		t.Errorf("SMTP.TLSServerName = %q, want mail.ncsemena.ru", cfg.SMTP.TLSServerName)
	}
}

func TestBindIsLoopback(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:8765": true,
		"localhost:80":   true,
		"[::1]:8765":     true,
		"0.0.0.0:8765":   false,
		"192.168.1.5:80": false,
	}
	for addr, want := range cases {
		c := Config{BindAddr: addr}
		if got := c.BindIsLoopback(); got != want {
			t.Errorf("BindIsLoopback(%q) = %v, want %v", addr, got, want)
		}
	}
}

func TestFromDomain(t *testing.T) {
	c := Config{From: "Agent <agent@example.com>"}
	if got := c.FromDomain(); got != "example.com" {
		t.Errorf("FromDomain = %q, want example.com", got)
	}
}

func validBase() Config {
	cfg := defaultConfig()
	cfg.From = "agent@example.com"
	cfg.IMAP.Host = "imap.example.com"
	cfg.IMAP.Username = "u"
	cfg.IMAP.Password = "p"
	cfg.SMTP.Host = "smtp.example.com"
	cfg.SMTP.Username = "u"
	cfg.SMTP.Password = "p"
	return cfg
}

func clearEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"EASYMAIL_BIND_ADDR", "EASYMAIL_MCP_TOKEN", "EASYMAIL_FROM",
		"EASYMAIL_SENT_FOLDER", "EASYMAIL_TLS_SKIP_VERIFY",
		"EASYMAIL_IMAP_HOST", "EASYMAIL_IMAP_PORT", "EASYMAIL_IMAP_USERNAME",
		"EASYMAIL_IMAP_PASSWORD", "EASYMAIL_IMAP_USE_TLS", "EASYMAIL_IMAP_TLS_SERVER_NAME",
		"EASYMAIL_IMAP_TLS_MAX_VERSION",
		"EASYMAIL_SMTP_HOST", "EASYMAIL_SMTP_PORT", "EASYMAIL_SMTP_USERNAME",
		"EASYMAIL_SMTP_PASSWORD", "EASYMAIL_SMTP_USE_TLS", "EASYMAIL_SMTP_STARTTLS",
		"EASYMAIL_SMTP_TLS_SERVER_NAME", "EASYMAIL_SMTP_TLS_MAX_VERSION",
	} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
}
