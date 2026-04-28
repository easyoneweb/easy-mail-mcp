package mailbox

import (
	"context"
	"fmt"
	"log"
)

// Mailbox is the high-level interface consumed by the MCP tool handlers.
// It composes IMAP + SMTP + MIME building so handlers stay tiny and the
// surface is fakeable for tests.
type Mailbox interface {
	ListFolders(ctx context.Context) ([]Folder, error)
	ListMessages(ctx context.Context, f ListFilters) ([]MessageSummary, int, error)
	GetMessage(ctx context.Context, folder, uid string) (FullMessage, error)
	Search(ctx context.Context, f SearchFilters) ([]MessageSummary, int, error)
	SetSeen(ctx context.Context, folder string, uids []string, seen bool) (int, error)
	SendAndSave(ctx context.Context, m OutgoingMessage, saveToSent bool) (SendResult, error)
	Reply(ctx context.Context, folder, uid string, draft OutgoingMessage, opts ReplyOptions, saveToSent bool) (SendResult, error)
	IsConnected() bool
	Close() error
}

// MailboxImpl wires together IMAP and SMTP clients with the agent's identity.
type MailboxImpl struct {
	imap               *IMAPClient
	smtp               *SMTPSender
	from               string
	fromDomain         string
	sentFolderOverride string
}

func New(imap *IMAPClient, smtp *SMTPSender, from, fromDomain, sentOverride string) *MailboxImpl {
	return &MailboxImpl{
		imap:               imap,
		smtp:               smtp,
		from:               from,
		fromDomain:         fromDomain,
		sentFolderOverride: sentOverride,
	}
}

func (m *MailboxImpl) ListFolders(ctx context.Context) ([]Folder, error) {
	return m.imap.ListFolders(ctx)
}

func (m *MailboxImpl) ListMessages(ctx context.Context, f ListFilters) ([]MessageSummary, int, error) {
	return m.imap.ListMessages(ctx, f)
}

func (m *MailboxImpl) GetMessage(ctx context.Context, folder, uid string) (FullMessage, error) {
	full, _, err := m.imap.FetchOne(ctx, folder, uid)
	return full, err
}

func (m *MailboxImpl) Search(ctx context.Context, f SearchFilters) ([]MessageSummary, int, error) {
	return m.imap.Search(ctx, f)
}

func (m *MailboxImpl) SetSeen(ctx context.Context, folder string, uids []string, seen bool) (int, error) {
	return m.imap.SetSeen(ctx, folder, uids, seen)
}

func (m *MailboxImpl) IsConnected() bool {
	return m.imap.IsConnected()
}

func (m *MailboxImpl) Close() error {
	return m.imap.Close()
}

// SendAndSave builds the MIME, sends via SMTP, and APPENDs a copy to the
// Sent folder. APPEND failure is non-fatal and surfaced via SendResult.
func (m *MailboxImpl) SendAndSave(ctx context.Context, msg OutgoingMessage, saveToSent bool) (SendResult, error) {
	if msg.From == "" {
		msg.From = m.from
	}
	raw, msgID, err := BuildMessage(msg, m.fromDomain)
	if err != nil {
		return SendResult{}, fmt.Errorf("build message: %w", err)
	}

	envelopeFrom := envelopeAddr(msg.From)
	rcpts := allRecipients(msg)

	if err := m.smtp.Send(ctx, envelopeFrom, rcpts, raw); err != nil {
		return SendResult{}, err
	}

	res := SendResult{MessageID: msgID}
	if !saveToSent {
		return res, nil
	}

	folder, err := ResolveSentFolder(ctx, m.imap, m.sentFolderOverride)
	if err != nil {
		log.Printf("[mailbox]: resolve sent folder: %v", err)
		res.AppendError = err.Error()
		return res, nil
	}
	if err := m.imap.Append(ctx, folder, raw); err != nil {
		log.Printf("[mailbox]: append to %q: %v", folder, err)
		res.AppendError = err.Error()
		res.SentFolder = folder
		return res, nil
	}
	res.SavedToSent = true
	res.SentFolder = folder
	return res, nil
}

// Reply fetches the original, derives reply headers, and calls SendAndSave.
func (m *MailboxImpl) Reply(ctx context.Context, folder, uid string, draft OutgoingMessage, opts ReplyOptions, saveToSent bool) (SendResult, error) {
	orig, err := m.GetMessage(ctx, folder, uid)
	if err != nil {
		return SendResult{}, fmt.Errorf("fetch original: %w", err)
	}
	if opts.Self == "" {
		opts.Self = m.from
	}
	out, err := BuildReply(orig, draft, opts)
	if err != nil {
		return SendResult{}, err
	}
	if out.From == "" {
		out.From = m.from
	}
	return m.SendAndSave(ctx, out, saveToSent)
}

// envelopeAddr extracts the plain address from a possibly named From header.
func envelopeAddr(s string) string {
	a, err := parseSingleAddress(s)
	if err != nil {
		return s
	}
	return a
}

func parseSingleAddress(s string) (string, error) {
	addrs, err := parseAddresses([]string{s})
	if err != nil || len(addrs) == 0 {
		return "", fmt.Errorf("parse %q", s)
	}
	return addrs[0].Address, nil
}

func allRecipients(m OutgoingMessage) []string {
	out := make([]string, 0, len(m.To)+len(m.Cc)+len(m.Bcc))
	for _, lst := range [][]string{m.To, m.Cc, m.Bcc} {
		for _, s := range lst {
			a, err := parseSingleAddress(s)
			if err == nil {
				out = append(out, a)
			}
		}
	}
	return out
}
