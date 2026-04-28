package mailbox

import (
	"strings"
	"testing"
	"time"
)

func TestBuildMessage_TextOnly(t *testing.T) {
	raw, msgID, err := BuildMessage(OutgoingMessage{
		From:     "agent@example.com",
		To:       []string{"alice@example.org"},
		Subject:  "Hi",
		TextBody: "hello",
	}, "example.com")
	if err != nil {
		t.Fatalf("BuildMessage: %v", err)
	}
	s := string(raw)
	if !strings.Contains(s, "Subject: Hi") {
		t.Error("missing Subject header")
	}
	if !strings.Contains(s, "From: <agent@example.com>") && !strings.Contains(s, "From: agent@example.com") {
		t.Errorf("missing From header: %s", firstLines(s, 15))
	}
	if !strings.Contains(s, "To: <alice@example.org>") && !strings.Contains(s, "To: alice@example.org") {
		t.Errorf("missing To header: %s", firstLines(s, 15))
	}
	if !strings.Contains(s, "Content-Type: text/plain") {
		t.Error("missing text/plain content type")
	}
	if !strings.Contains(s, "hello") {
		t.Error("body not present")
	}
	if !strings.HasSuffix(msgID, "@example.com") {
		t.Errorf("Message-ID domain wrong: %s", msgID)
	}
	// go-message writes "Message-Id:" (mixed case) per RFC 5322 §3.6.4 canonical form.
	if !strings.Contains(strings.ToLower(s), strings.ToLower("Message-Id: <"+msgID+">")) {
		t.Errorf("Message-ID header missing or mismatched; got: %s", firstLines(s, 15))
	}
}

func TestBuildMessage_TextAndHTML_Multipart(t *testing.T) {
	raw, _, err := BuildMessage(OutgoingMessage{
		From:     "a@b.com",
		To:       []string{"c@d.com"},
		Subject:  "S",
		TextBody: "plain",
		HTMLBody: "<p>html</p>",
	}, "b.com")
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	if !strings.Contains(s, "multipart/") {
		t.Errorf("expected multipart container; got headers: %s", firstLines(s, 20))
	}
	if !strings.Contains(s, "text/plain") || !strings.Contains(s, "text/html") {
		t.Error("expected both text and html parts")
	}
}

func TestBuildMessage_WithAttachment(t *testing.T) {
	raw, _, err := BuildMessage(OutgoingMessage{
		From:     "a@b.com",
		To:       []string{"c@d.com"},
		Subject:  "S",
		TextBody: "plain",
		Attachments: []SendAttachment{
			{Filename: "f.txt", MIMEType: "text/plain", ContentB64: "aGVsbG8="}, // "hello"
		},
	}, "b.com")
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	if !strings.Contains(s, `filename="f.txt"`) && !strings.Contains(s, `filename=f.txt`) {
		t.Errorf("filename not in output; got: %s", firstLines(s, 20))
	}
	if !strings.Contains(s, "Content-Disposition: attachment") {
		t.Error("missing Content-Disposition: attachment")
	}
}

func TestBuildMessage_RejectsNoBody(t *testing.T) {
	_, _, err := BuildMessage(OutgoingMessage{
		From:    "a@b.com",
		To:      []string{"c@d.com"},
		Subject: "S",
	}, "b.com")
	if err == nil {
		t.Fatal("expected error for missing body")
	}
}

func TestBuildMessage_RejectsNoTo(t *testing.T) {
	_, _, err := BuildMessage(OutgoingMessage{
		From:     "a@b.com",
		Subject:  "S",
		TextBody: "x",
	}, "b.com")
	if err == nil {
		t.Fatal("expected error for missing To")
	}
}

func TestNormalizeReplySubject(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"Foo", "Re: Foo"},
		{"Re: Foo", "Re: Foo"},
		{"RE: foo", "RE: foo"},
		{"  Re: bar  ", "Re: bar"},
		{"", "Re:"},
		{"re:something", "re:something"},
	}
	for _, c := range cases {
		if got := normalizeReplySubject(c.in); got != c.want {
			t.Errorf("normalizeReplySubject(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestBuildReply_Threading(t *testing.T) {
	orig := FullMessage{
		MessageSummary: MessageSummary{
			From:    "alice@example.org",
			Subject: "Project deadline",
			Date:    time.Date(2026, 4, 27, 10, 0, 0, 0, time.UTC),
		},
		MessageID:  "orig-1@example.org",
		References: []string{"thread-root@example.org"},
		TextBody:   "Can you finish by Friday?",
	}
	draft := OutgoingMessage{From: "agent@example.com", TextBody: "Yes — done."}

	out, err := BuildReply(orig, draft, ReplyOptions{Self: "agent@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if got := out.Subject; got != "Re: Project deadline" {
		t.Errorf("subject = %q", got)
	}
	if out.InReplyTo != "orig-1@example.org" {
		t.Errorf("in-reply-to = %q", out.InReplyTo)
	}
	if len(out.References) != 2 || out.References[0] != "thread-root@example.org" || out.References[1] != "orig-1@example.org" {
		t.Errorf("references chain = %v", out.References)
	}
	if len(out.To) != 1 || out.To[0] != "alice@example.org" {
		t.Errorf("to = %v", out.To)
	}
}

func TestBuildReply_ReplyToWinsOverFrom(t *testing.T) {
	orig := FullMessage{
		MessageSummary: MessageSummary{From: "alice@example.org"},
		ReplyTo:        []string{"team@example.org"},
		MessageID:      "x@y",
	}
	out, err := BuildReply(orig, OutgoingMessage{From: "agent@example.com", TextBody: "ok"}, ReplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.To) != 1 || out.To[0] != "team@example.org" {
		t.Errorf("to = %v, expected reply-to address", out.To)
	}
}

func TestBuildReply_ReplyAllDedupesSelf(t *testing.T) {
	orig := FullMessage{
		MessageSummary: MessageSummary{
			From: "alice@example.org",
			To:   []string{"agent@example.com", "bob@example.org"},
		},
		Cc:        []string{"alice@example.org", "carol@example.org"},
		MessageID: "x@y",
	}
	out, err := BuildReply(orig, OutgoingMessage{From: "agent@example.com", TextBody: "ok"},
		ReplyOptions{ReplyAll: true, Self: "agent@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(out.To, ",")
	for _, want := range []string{"alice@example.org", "bob@example.org", "carol@example.org"} {
		if !strings.Contains(got, want) {
			t.Errorf("reply-all missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "agent@example.com") {
		t.Errorf("reply-all should not include self: %q", got)
	}
}

func TestBuildReply_ReferencesCap(t *testing.T) {
	orig := FullMessage{
		MessageSummary: MessageSummary{From: "alice@example.org"},
		MessageID:      "newest@x",
		References:     make([]string, 0),
	}
	for i := 0; i < 15; i++ {
		orig.References = append(orig.References, idAt(i))
	}
	out, err := BuildReply(orig, OutgoingMessage{From: "agent@example.com", TextBody: "ok"}, ReplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.References) != maxReferences {
		t.Errorf("expected %d refs, got %d: %v", maxReferences, len(out.References), out.References)
	}
	if out.References[0] != "ref-0@x" {
		t.Errorf("expected oldest ref preserved; got %q", out.References[0])
	}
	if out.References[len(out.References)-1] != "newest@x" {
		t.Errorf("expected newest at tail; got %q", out.References[len(out.References)-1])
	}
}

func TestBuildReply_QuotedBody(t *testing.T) {
	orig := FullMessage{
		MessageSummary: MessageSummary{
			From:    "alice@example.org",
			Subject: "Q",
			Date:    time.Date(2026, 4, 27, 10, 0, 0, 0, time.UTC),
		},
		MessageID: "x@y",
		TextBody:  "line1\nline2",
		HTMLBody:  "<p>html original</p>",
	}
	draft := OutgoingMessage{From: "agent@example.com", TextBody: "my reply", HTMLBody: "<p>my html</p>"}
	out, err := BuildReply(orig, draft, ReplyOptions{IncludeQuotedOriginal: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.TextBody, "> line1\n> line2") {
		t.Errorf("text quoting missing; got: %q", out.TextBody)
	}
	if !strings.Contains(out.HTMLBody, "<blockquote><p>html original</p></blockquote>") {
		t.Errorf("html quoting missing; got: %q", out.HTMLBody)
	}
}

func TestBuildReply_QuotedBody_HTMLNotSynthesized(t *testing.T) {
	orig := FullMessage{
		MessageSummary: MessageSummary{From: "a@b"},
		MessageID:      "x@y",
		TextBody:       "hi",
	}
	draft := OutgoingMessage{From: "agent@example.com", TextBody: "ok"}
	out, err := BuildReply(orig, draft, ReplyOptions{IncludeQuotedOriginal: true})
	if err != nil {
		t.Fatal(err)
	}
	if out.HTMLBody != "" {
		t.Errorf("HTMLBody should remain empty; got %q", out.HTMLBody)
	}
}

func TestParseFetched_Roundtrip(t *testing.T) {
	raw, msgID, err := BuildMessage(OutgoingMessage{
		From:     "Agent <agent@example.com>",
		To:       []string{"alice@example.org"},
		Subject:  "Hi there",
		TextBody: "hello world",
		HTMLBody: "<p>hello</p>",
		Attachments: []SendAttachment{
			{Filename: "doc.txt", MIMEType: "text/plain", ContentB64: "aGV5"},
		},
	}, "example.com")
	if err != nil {
		t.Fatal(err)
	}

	parsed, err := ParseFetched(raw)
	if err != nil {
		t.Fatalf("ParseFetched: %v", err)
	}
	if parsed.Subject != "Hi there" {
		t.Errorf("subject = %q", parsed.Subject)
	}
	if parsed.MessageID != msgID {
		t.Errorf("message-id = %q, want %q", parsed.MessageID, msgID)
	}
	if !strings.Contains(parsed.TextBody, "hello world") {
		t.Errorf("text body = %q", parsed.TextBody)
	}
	if !strings.Contains(parsed.HTMLBody, "<p>hello</p>") {
		t.Errorf("html body = %q", parsed.HTMLBody)
	}
	if len(parsed.Attachments) != 1 || parsed.Attachments[0].Filename != "doc.txt" {
		t.Errorf("attachments = %#v", parsed.Attachments)
	}
}

func idAt(i int) string {
	return "ref-" + itoa(i) + "@x"
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [20]byte
	pos := len(b)
	for i > 0 {
		pos--
		b[pos] = byte('0' + i%10)
		i /= 10
	}
	return string(b[pos:])
}

func firstLines(s string, n int) string {
	lines := strings.SplitN(s, "\n", n+1)
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}
