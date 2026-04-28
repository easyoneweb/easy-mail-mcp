package mailbox

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	netmail "net/mail"
	"strings"
	"time"

	"github.com/emersion/go-message/mail"
)

const userAgent = "easy-mail-mcp/0.1.0"

// BuildMessage renders an OutgoingMessage as an RFC 5322 byte stream and
// returns the raw bytes plus the generated Message-ID.
func BuildMessage(m OutgoingMessage, fromDomain string) ([]byte, string, error) {
	if len(m.To) == 0 {
		return nil, "", fmt.Errorf("at least one To recipient is required")
	}
	if m.TextBody == "" && m.HTMLBody == "" {
		return nil, "", fmt.Errorf("text_body or html_body is required")
	}

	var h mail.Header
	h.SetDate(time.Now().UTC())

	fromAddr, err := netmail.ParseAddress(m.From)
	if err != nil {
		return nil, "", fmt.Errorf("parsing from %q: %w", m.From, err)
	}
	h.SetAddressList("From", []*mail.Address{{Name: fromAddr.Name, Address: fromAddr.Address}})

	toList, err := parseAddresses(m.To)
	if err != nil {
		return nil, "", fmt.Errorf("parsing to: %w", err)
	}
	h.SetAddressList("To", toList)

	if len(m.Cc) > 0 {
		ccList, err := parseAddresses(m.Cc)
		if err != nil {
			return nil, "", fmt.Errorf("parsing cc: %w", err)
		}
		h.SetAddressList("Cc", ccList)
	}

	h.SetSubject(m.Subject)
	h.Set("User-Agent", userAgent)

	msgID, err := generateMessageID(fromDomain)
	if err != nil {
		return nil, "", fmt.Errorf("generating message-id: %w", err)
	}
	h.SetMessageID(msgID)

	if m.InReplyTo != "" {
		h.Set("In-Reply-To", "<"+strings.Trim(m.InReplyTo, "<>")+">")
	}
	if len(m.References) > 0 {
		refs := make([]string, 0, len(m.References))
		for _, r := range m.References {
			r = strings.TrimSpace(r)
			if r == "" {
				continue
			}
			refs = append(refs, "<"+strings.Trim(r, "<>")+">")
		}
		if len(refs) > 0 {
			h.Set("References", strings.Join(refs, " "))
		}
	}

	var buf bytes.Buffer
	mw, err := mail.CreateWriter(&buf, h)
	if err != nil {
		return nil, "", fmt.Errorf("creating mail writer: %w", err)
	}

	if err := writeBodyParts(mw, m); err != nil {
		return nil, "", err
	}

	for _, att := range m.Attachments {
		if err := writeAttachment(mw, att); err != nil {
			return nil, "", err
		}
	}

	if err := mw.Close(); err != nil {
		return nil, "", fmt.Errorf("closing mail writer: %w", err)
	}

	return buf.Bytes(), msgID, nil
}

func writeBodyParts(mw *mail.Writer, m OutgoingMessage) error {
	tw, err := mw.CreateInline()
	if err != nil {
		return fmt.Errorf("creating inline writer: %w", err)
	}

	if m.TextBody != "" {
		var th mail.InlineHeader
		th.Set("Content-Type", "text/plain; charset=utf-8")
		w, err := tw.CreatePart(th)
		if err != nil {
			return fmt.Errorf("creating text part: %w", err)
		}
		if _, err := io.WriteString(w, m.TextBody); err != nil {
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
	}

	if m.HTMLBody != "" {
		var hh mail.InlineHeader
		hh.Set("Content-Type", "text/html; charset=utf-8")
		w, err := tw.CreatePart(hh)
		if err != nil {
			return fmt.Errorf("creating html part: %w", err)
		}
		if _, err := io.WriteString(w, m.HTMLBody); err != nil {
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
	}

	return tw.Close()
}

func writeAttachment(mw *mail.Writer, att SendAttachment) error {
	if att.Filename == "" || att.MIMEType == "" {
		return fmt.Errorf("attachment requires filename and mime_type")
	}
	data, err := base64.StdEncoding.DecodeString(att.ContentB64)
	if err != nil {
		return fmt.Errorf("decoding attachment %q: %w", att.Filename, err)
	}
	var ah mail.AttachmentHeader
	ah.Set("Content-Type", att.MIMEType)
	ah.SetFilename(att.Filename)
	w, err := mw.CreateAttachment(ah)
	if err != nil {
		return fmt.Errorf("creating attachment writer: %w", err)
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	return w.Close()
}

func parseAddresses(in []string) ([]*mail.Address, error) {
	out := make([]*mail.Address, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		addr, err := netmail.ParseAddress(s)
		if err != nil {
			return nil, fmt.Errorf("address %q: %w", s, err)
		}
		out = append(out, &mail.Address{Name: addr.Name, Address: addr.Address})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no valid addresses")
	}
	return out, nil
}

func generateMessageID(domain string) (string, error) {
	if domain == "" {
		domain = "localhost"
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]) + "@" + domain, nil
}

// ReplyOptions controls reply derivation.
type ReplyOptions struct {
	ReplyAll              bool
	IncludeQuotedOriginal bool
	Self                  string // address to exclude from reply-all
}

const maxReferences = 10

// BuildReply takes an original parsed message + the agent's draft body and
// produces an OutgoingMessage with To/Subject/threading-headers derived.
// Caller passes the result to BuildMessage.
func BuildReply(orig FullMessage, draft OutgoingMessage, opts ReplyOptions) (OutgoingMessage, error) {
	out := draft

	to := chooseReplyTo(orig)
	if opts.ReplyAll {
		extras := append([]string{}, orig.To...)
		extras = append(extras, orig.Cc...)
		to = dedupeAddresses(append(to, extras...), opts.Self)
	} else {
		to = dedupeAddresses(to, opts.Self)
	}
	if len(to) == 0 {
		return out, fmt.Errorf("no recipients derivable from original message")
	}
	out.To = to

	out.Subject = normalizeReplySubject(orig.Subject)

	out.InReplyTo = orig.MessageID

	refs := append([]string{}, orig.References...)
	if orig.MessageID != "" {
		refs = append(refs, orig.MessageID)
	}
	out.References = trimReferences(dedupeStrings(refs))

	if opts.IncludeQuotedOriginal {
		if out.TextBody != "" || orig.TextBody != "" {
			out.TextBody = appendTextQuote(out.TextBody, orig)
		}
		if out.HTMLBody != "" && orig.HTMLBody != "" {
			out.HTMLBody = appendHTMLQuote(out.HTMLBody, orig)
		}
	}

	return out, nil
}

func chooseReplyTo(orig FullMessage) []string {
	if len(orig.ReplyTo) > 0 {
		return append([]string{}, orig.ReplyTo...)
	}
	if orig.From != "" {
		return []string{orig.From}
	}
	return nil
}

func dedupeAddresses(in []string, self string) []string {
	selfNorm := normalizeAddr(self)
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, a := range in {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		key := normalizeAddr(a)
		if key == "" || key == selfNorm {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, a)
	}
	return out
}

func normalizeAddr(s string) string {
	if s == "" {
		return ""
	}
	addr, err := netmail.ParseAddress(s)
	if err != nil {
		return strings.ToLower(strings.TrimSpace(s))
	}
	return strings.ToLower(addr.Address)
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		k := strings.ToLower(s)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, s)
	}
	return out
}

func trimReferences(refs []string) []string {
	if len(refs) <= maxReferences {
		return refs
	}
	// Keep oldest (first) and most-recent tail per RFC recommendations.
	// Simple strategy: keep first 1 + last (max-1).
	out := make([]string, 0, maxReferences)
	out = append(out, refs[0])
	out = append(out, refs[len(refs)-(maxReferences-1):]...)
	return out
}

func normalizeReplySubject(s string) string {
	t := strings.TrimSpace(s)
	if t == "" {
		return "Re:"
	}
	if strings.HasPrefix(strings.ToLower(t), "re:") {
		return t
	}
	return "Re: " + t
}

func appendTextQuote(reply string, orig FullMessage) string {
	attribution := fmt.Sprintf("On %s, %s wrote:",
		orig.Date.Format("Mon, 02 Jan 2006 15:04:05 MST"),
		orig.From,
	)
	var quoted strings.Builder
	for _, line := range strings.Split(orig.TextBody, "\n") {
		quoted.WriteString("> ")
		quoted.WriteString(line)
		quoted.WriteString("\n")
	}
	if reply == "" {
		return attribution + "\n" + quoted.String()
	}
	return reply + "\n\n" + attribution + "\n" + quoted.String()
}

func appendHTMLQuote(reply string, orig FullMessage) string {
	attribution := fmt.Sprintf("<p>On %s, %s wrote:</p>",
		orig.Date.Format("Mon, 02 Jan 2006 15:04:05 MST"),
		htmlEscape(orig.From),
	)
	return reply + attribution + "<blockquote>" + orig.HTMLBody + "</blockquote>"
}

func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}

// ParseFetched parses a raw RFC 5322 message into a FullMessage. Headers,
// text/html bodies, and attachment metadata (not content) are extracted.
func ParseFetched(raw []byte) (FullMessage, error) {
	out := FullMessage{
		Headers:     map[string]string{},
		Attachments: []AttachmentMeta{},
	}

	r, err := mail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		return out, fmt.Errorf("creating mail reader: %w", err)
	}
	defer r.Close()

	if subject, err := r.Header.Subject(); err == nil {
		out.Subject = subject
	}
	if date, err := r.Header.Date(); err == nil {
		out.Date = date
	}
	if msgID, err := r.Header.MessageID(); err == nil {
		out.MessageID = msgID
	}
	if irt, err := r.Header.MsgIDList("In-Reply-To"); err == nil && len(irt) > 0 {
		out.InReplyTo = irt[0]
	}
	if refs, err := r.Header.MsgIDList("References"); err == nil {
		out.References = refs
	}
	if from := addressListString(&r.Header, "From"); from != "" {
		out.From = from
	}
	out.To = addressListSlice(&r.Header, "To")
	out.Cc = addressListSlice(&r.Header, "Cc")
	out.ReplyTo = addressListSlice(&r.Header, "Reply-To")

	for _, key := range []string{"From", "To", "Cc", "Reply-To", "Subject", "Date", "Message-ID", "In-Reply-To", "References"} {
		if v := r.Header.Get(key); v != "" {
			out.Headers[key] = v
		}
	}

	partID := 0
	for {
		p, err := r.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, fmt.Errorf("reading part: %w", err)
		}
		partID++

		switch h := p.Header.(type) {
		case *mail.InlineHeader:
			ct, _, _ := h.ContentType()
			body, err := io.ReadAll(p.Body)
			if err != nil {
				return out, fmt.Errorf("reading inline body: %w", err)
			}
			switch strings.ToLower(ct) {
			case "text/plain":
				if out.TextBody == "" {
					out.TextBody = string(body)
				}
			case "text/html":
				if out.HTMLBody == "" {
					out.HTMLBody = string(body)
				}
			}
		case *mail.AttachmentHeader:
			ct, _, _ := h.ContentType()
			fn, _ := h.Filename()
			body, err := io.ReadAll(p.Body)
			if err != nil {
				return out, fmt.Errorf("reading attachment: %w", err)
			}
			out.Attachments = append(out.Attachments, AttachmentMeta{
				PartID:    fmt.Sprintf("%d", partID),
				Filename:  fn,
				MIMEType:  ct,
				SizeBytes: len(body),
			})
		}
	}

	out.HasAttachments = len(out.Attachments) > 0
	out.SizeBytes = len(raw)
	if out.Snippet == "" && out.TextBody != "" {
		out.Snippet = makeSnippet(out.TextBody)
	}
	return out, nil
}

func addressListString(h *mail.Header, key string) string {
	addrs, err := h.AddressList(key)
	if err != nil || len(addrs) == 0 {
		return ""
	}
	return addrs[0].String()
}

func addressListSlice(h *mail.Header, key string) []string {
	addrs, err := h.AddressList(key)
	if err != nil || len(addrs) == 0 {
		return nil
	}
	out := make([]string, len(addrs))
	for i, a := range addrs {
		out[i] = a.String()
	}
	return out
}

func makeSnippet(s string) string {
	const maxLen = 200
	t := strings.Join(strings.Fields(s), " ")
	if len(t) > maxLen {
		return t[:maxLen]
	}
	return t
}
