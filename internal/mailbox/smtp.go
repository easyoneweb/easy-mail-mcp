package mailbox

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"strconv"

	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
)

// SMTPConfig holds the connection parameters for outgoing mail.
type SMTPSenderConfig struct {
	Host          string
	Port          int
	Username      string
	Password      string
	UseTLS        bool // implicit TLS (e.g. port 465)
	StartTLS      bool // STARTTLS (e.g. port 587)
	TLSSkipVerify bool
	TLSServerName string
	TLSMaxVersion string
}

// SMTPSender dials a fresh SMTP connection per Send. SMTP servers are
// designed for short-lived connections; pooling adds nothing here.
type SMTPSender struct {
	cfg SMTPSenderConfig
}

func NewSMTPSender(cfg SMTPSenderConfig) *SMTPSender {
	return &SMTPSender{cfg: cfg}
}

// Send delivers raw RFC 5322 bytes to the configured SMTP server. The
// envelope-from and envelope-to lists are passed explicitly so the caller
// can include Bcc recipients that aren't in the message headers.
func (s *SMTPSender) Send(ctx context.Context, from string, to []string, raw []byte) error {
	if len(to) == 0 {
		return fmt.Errorf("at least one recipient required")
	}
	addr := net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port))
	maxVer, err := resolveMaxVersion(s.cfg.TLSMaxVersion)
	if err != nil {
		return fmt.Errorf("smtp tls config: %w", err)
	}
	tlsCfg := &tls.Config{
		ServerName:         resolveServerName(s.cfg.Host, s.cfg.TLSServerName),
		InsecureSkipVerify: s.cfg.TLSSkipVerify,
		MaxVersion:         maxVer,
	}

	var client *smtp.Client
	dialErr := make(chan error, 1)
	go func() {
		switch {
		case s.cfg.UseTLS:
			client, err = smtp.DialTLS(addr, tlsCfg)
		case s.cfg.StartTLS:
			client, err = smtp.DialStartTLS(addr, tlsCfg)
		default:
			client, err = smtp.Dial(addr)
		}
		dialErr <- err
	}()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-dialErr:
		if err != nil {
			return fmt.Errorf("dial smtp %s: %w", addr, err)
		}
	}
	defer client.Close()

	if s.cfg.Username != "" {
		auth := sasl.NewPlainClient("", s.cfg.Username, s.cfg.Password)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}

	if err := client.SendMail(from, to, bytes.NewReader(raw)); err != nil {
		return fmt.Errorf("smtp send: %w", err)
	}
	if err := client.Quit(); err != nil {
		// QUIT failure after successful send is non-fatal.
		return nil
	}
	return nil
}
