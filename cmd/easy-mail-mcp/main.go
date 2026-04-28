package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/easyoneweb/easy-mail-mcp/internal/config"
	"github.com/easyoneweb/easy-mail-mcp/internal/mailbox"
	"github.com/easyoneweb/easy-mail-mcp/internal/mcpserver"
)

func main() {
	configPath := flag.String("config", defaultConfigPath(), "Path to JSON config (env vars override)")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("[server]: load config: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		log.Fatalf("[server]: invalid config: %v", err)
	}

	if cfg.MCPToken == "" && cfg.BindIsLoopback() {
		log.Printf("[server]: WARNING — mcp_token unset; allowing unauthenticated loopback access on %s", cfg.BindAddr)
	}

	imapClient := mailbox.NewIMAPClient(mailbox.IMAPClientConfig{
		Host:          cfg.IMAP.Host,
		Port:          cfg.IMAP.Port,
		Username:      cfg.IMAP.Username,
		Password:      cfg.IMAP.Password,
		UseTLS:        cfg.IMAP.UseTLS,
		TLSSkipVerify: cfg.TLSSkipVerify,
		TLSServerName: cfg.IMAP.TLSServerName,
		TLSMaxVersion: cfg.IMAP.TLSMaxVersion,
	})

	connectCtx, connectCancel := context.WithTimeout(context.Background(), 30*time.Second)
	if err := imapClient.Connect(connectCtx); err != nil {
		connectCancel()
		log.Fatalf("[server]: imap connect: %v", err)
	}
	connectCancel()
	log.Printf("[server]: connected to imap %s:%d as %s", cfg.IMAP.Host, cfg.IMAP.Port, cfg.IMAP.Username)

	smtpSender := mailbox.NewSMTPSender(mailbox.SMTPSenderConfig{
		Host:          cfg.SMTP.Host,
		Port:          cfg.SMTP.Port,
		Username:      cfg.SMTP.Username,
		Password:      cfg.SMTP.Password,
		UseTLS:        cfg.SMTP.UseTLS,
		StartTLS:      cfg.SMTP.StartTLS,
		TLSSkipVerify: cfg.TLSSkipVerify,
		TLSServerName: cfg.SMTP.TLSServerName,
		TLSMaxVersion: cfg.SMTP.TLSMaxVersion,
	})

	mb := mailbox.New(imapClient, smtpSender, cfg.From, cfg.FromDomain(), cfg.SentFolder)
	srv := mcpserver.New(mb, cfg.MCPToken)

	httpSrv := &http.Server{
		Addr:              cfg.BindAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		log.Printf("[server]: listening on http://%s (mcp at /mcp, health at /healthz)", cfg.BindAddr)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[server]: http: %v", err)
		}
	}()

	<-stop
	log.Println("[server]: shutdown requested")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	_ = mb.Close()
	log.Println("[server]: bye")
}

func defaultConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "config.json"
	}
	return home + "/.easymail/config.json"
}
