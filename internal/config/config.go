package config

import (
	"encoding/json"
	"fmt"
	"net"
	"net/mail"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	BindAddr      string     `json:"bind_addr"`
	MCPToken      string     `json:"mcp_token"`
	From          string     `json:"from"`
	IMAP          IMAPConfig `json:"imap"`
	SMTP          SMTPConfig `json:"smtp"`
	SentFolder    string     `json:"sent_folder"`
	TLSSkipVerify bool       `json:"tls_skip_verify"`
}

type IMAPConfig struct {
	Host          string `json:"host"`
	Port          int    `json:"port"`
	Username      string `json:"username"`
	Password      string `json:"password"`
	UseTLS        bool   `json:"use_tls"`
	TLSServerName string `json:"tls_server_name"`
	TLSMaxVersion string `json:"tls_max_version"`
}

type SMTPConfig struct {
	Host          string `json:"host"`
	Port          int    `json:"port"`
	Username      string `json:"username"`
	Password      string `json:"password"`
	UseTLS        bool   `json:"use_tls"`
	StartTLS      bool   `json:"starttls"`
	TLSServerName string `json:"tls_server_name"`
	TLSMaxVersion string `json:"tls_max_version"`
}

func defaultConfig() Config {
	return Config{
		BindAddr: "127.0.0.1:8765",
		IMAP:     IMAPConfig{Port: 993, UseTLS: true},
		SMTP:     SMTPConfig{Port: 465, UseTLS: true},
	}
}

func Load(path string) (Config, error) {
	cfg := defaultConfig()

	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return cfg, fmt.Errorf("reading config file %q: %w", path, err)
		}
		if err == nil {
			if err := json.Unmarshal(data, &cfg); err != nil {
				return cfg, fmt.Errorf("parsing config file %q: %w", path, err)
			}
		}
	}

	applyEnvOverrides(&cfg)
	return cfg, nil
}

func applyEnvOverrides(cfg *Config) {
	setStr(&cfg.BindAddr, "EASYMAIL_BIND_ADDR")
	setStr(&cfg.MCPToken, "EASYMAIL_MCP_TOKEN")
	setStr(&cfg.From, "EASYMAIL_FROM")
	setStr(&cfg.SentFolder, "EASYMAIL_SENT_FOLDER")
	setBool(&cfg.TLSSkipVerify, "EASYMAIL_TLS_SKIP_VERIFY")

	setStr(&cfg.IMAP.Host, "EASYMAIL_IMAP_HOST")
	setInt(&cfg.IMAP.Port, "EASYMAIL_IMAP_PORT")
	setStr(&cfg.IMAP.Username, "EASYMAIL_IMAP_USERNAME")
	setStr(&cfg.IMAP.Password, "EASYMAIL_IMAP_PASSWORD")
	setBool(&cfg.IMAP.UseTLS, "EASYMAIL_IMAP_USE_TLS")
	setStr(&cfg.IMAP.TLSServerName, "EASYMAIL_IMAP_TLS_SERVER_NAME")
	setStr(&cfg.IMAP.TLSMaxVersion, "EASYMAIL_IMAP_TLS_MAX_VERSION")

	setStr(&cfg.SMTP.Host, "EASYMAIL_SMTP_HOST")
	setInt(&cfg.SMTP.Port, "EASYMAIL_SMTP_PORT")
	setStr(&cfg.SMTP.Username, "EASYMAIL_SMTP_USERNAME")
	setStr(&cfg.SMTP.Password, "EASYMAIL_SMTP_PASSWORD")
	setBool(&cfg.SMTP.UseTLS, "EASYMAIL_SMTP_USE_TLS")
	setBool(&cfg.SMTP.StartTLS, "EASYMAIL_SMTP_STARTTLS")
	setStr(&cfg.SMTP.TLSServerName, "EASYMAIL_SMTP_TLS_SERVER_NAME")
	setStr(&cfg.SMTP.TLSMaxVersion, "EASYMAIL_SMTP_TLS_MAX_VERSION")
}

func setStr(dst *string, env string) {
	if v, ok := os.LookupEnv(env); ok {
		*dst = v
	}
}

func setInt(dst *int, env string) {
	v, ok := os.LookupEnv(env)
	if !ok {
		return
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return
	}
	*dst = n
}

func setBool(dst *bool, env string) {
	v, ok := os.LookupEnv(env)
	if !ok {
		return
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return
	}
	*dst = b
}

func (c *Config) Validate() error {
	if c.From == "" {
		return fmt.Errorf("from is required")
	}
	if _, err := mail.ParseAddress(c.From); err != nil {
		return fmt.Errorf("from %q is not a valid RFC 5322 address: %w", c.From, err)
	}
	if c.IMAP.Host == "" {
		return fmt.Errorf("imap.host is required")
	}
	if c.IMAP.Port < 1 || c.IMAP.Port > 65535 {
		return fmt.Errorf("imap.port %d out of range", c.IMAP.Port)
	}
	if c.IMAP.Username == "" || c.IMAP.Password == "" {
		return fmt.Errorf("imap.username and imap.password are required")
	}
	if c.SMTP.Host == "" {
		return fmt.Errorf("smtp.host is required")
	}
	if c.SMTP.Port < 1 || c.SMTP.Port > 65535 {
		return fmt.Errorf("smtp.port %d out of range", c.SMTP.Port)
	}
	if c.SMTP.Username == "" || c.SMTP.Password == "" {
		return fmt.Errorf("smtp.username and smtp.password are required")
	}
	if c.SMTP.UseTLS && c.SMTP.StartTLS {
		return fmt.Errorf("smtp.use_tls and smtp.starttls are mutually exclusive; pick one")
	}
	if c.BindAddr == "" {
		return fmt.Errorf("bind_addr is required")
	}
	host, _, err := net.SplitHostPort(c.BindAddr)
	if err != nil {
		return fmt.Errorf("bind_addr %q is invalid: %w", c.BindAddr, err)
	}
	if !isLoopback(host) && c.MCPToken == "" {
		return fmt.Errorf("mcp_token is required when bind_addr is not loopback")
	}
	return nil
}

func (c *Config) BindIsLoopback() bool {
	host, _, err := net.SplitHostPort(c.BindAddr)
	if err != nil {
		return false
	}
	return isLoopback(host)
}

func isLoopback(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" || host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback()
}

func (c *Config) FromDomain() string {
	addr, err := mail.ParseAddress(c.From)
	if err != nil {
		return ""
	}
	at := strings.LastIndex(addr.Address, "@")
	if at < 0 {
		return ""
	}
	return addr.Address[at+1:]
}
