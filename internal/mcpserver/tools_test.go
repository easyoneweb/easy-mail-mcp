package mcpserver

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easyoneweb/easy-mail-mcp/internal/mailbox"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type fakeMailbox struct {
	folders     []mailbox.Folder
	listResult  []mailbox.MessageSummary
	listTotal   int
	getResult   mailbox.FullMessage
	searchResp  []mailbox.MessageSummary
	sendResult  mailbox.SendResult
	replyResult mailbox.SendResult

	listCalled        bool
	listFilters       mailbox.ListFilters
	getCalled         bool
	getFolder         string
	getUID            string
	searchCalled      bool
	searchFilters     mailbox.SearchFilters
	setSeenCalled     bool
	setSeenFolder     string
	setSeenUIDs       []string
	setSeenValue      bool
	sendCalled        bool
	sendMessage       mailbox.OutgoingMessage
	sendSaveToSent    bool
	replyCalled       bool
	replyFolder       string
	replyUID          string
	replyDraft        mailbox.OutgoingMessage
	replyOpts         mailbox.ReplyOptions
	replySaveToSent   bool

	listErr   error
	getErr    error
	searchErr error
	sendErr   error
	replyErr  error
}

func (f *fakeMailbox) ListFolders(ctx context.Context) ([]mailbox.Folder, error) {
	return f.folders, nil
}
func (f *fakeMailbox) ListMessages(ctx context.Context, ff mailbox.ListFilters) ([]mailbox.MessageSummary, int, error) {
	f.listCalled = true
	f.listFilters = ff
	return f.listResult, f.listTotal, f.listErr
}
func (f *fakeMailbox) GetMessage(ctx context.Context, folder, uid string) (mailbox.FullMessage, error) {
	f.getCalled = true
	f.getFolder = folder
	f.getUID = uid
	return f.getResult, f.getErr
}
func (f *fakeMailbox) Search(ctx context.Context, ff mailbox.SearchFilters) ([]mailbox.MessageSummary, int, error) {
	f.searchCalled = true
	f.searchFilters = ff
	return f.searchResp, len(f.searchResp), f.searchErr
}
func (f *fakeMailbox) SetSeen(ctx context.Context, folder string, uids []string, seen bool) (int, error) {
	f.setSeenCalled = true
	f.setSeenFolder = folder
	f.setSeenUIDs = uids
	f.setSeenValue = seen
	return len(uids), nil
}
func (f *fakeMailbox) SendAndSave(ctx context.Context, m mailbox.OutgoingMessage, save bool) (mailbox.SendResult, error) {
	f.sendCalled = true
	f.sendMessage = m
	f.sendSaveToSent = save
	return f.sendResult, f.sendErr
}
func (f *fakeMailbox) Reply(ctx context.Context, folder, uid string, draft mailbox.OutgoingMessage, opts mailbox.ReplyOptions, save bool) (mailbox.SendResult, error) {
	f.replyCalled = true
	f.replyFolder = folder
	f.replyUID = uid
	f.replyDraft = draft
	f.replyOpts = opts
	f.replySaveToSent = save
	return f.replyResult, f.replyErr
}
func (f *fakeMailbox) IsConnected() bool { return true }
func (f *fakeMailbox) Close() error      { return nil }

func newTestServer(t *testing.T, mb mailbox.Mailbox) *Server {
	t.Helper()
	return New(mb, "")
}

func TestHandleListMessages_PassesFilters(t *testing.T) {
	mb := &fakeMailbox{
		listResult: []mailbox.MessageSummary{{UID: "1", Subject: "hi", Date: time.Now().UTC()}},
		listTotal:  1,
	}
	s := newTestServer(t, mb)
	_, out, err := s.handleListMessages(context.Background(), &mcp.CallToolRequest{}, ListMessagesInput{
		Folder:          "INBOX",
		UnreadOnly:      true,
		Since:           "2026-04-01T00:00:00Z",
		From:            "alice@example.org",
		SubjectContains: "deploy",
		Limit:           10,
	})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !mb.listCalled {
		t.Fatal("ListMessages not invoked")
	}
	if mb.listFilters.Folder != "INBOX" || !mb.listFilters.UnreadOnly || mb.listFilters.From != "alice@example.org" {
		t.Errorf("filters not threaded: %#v", mb.listFilters)
	}
	if mb.listFilters.Since.IsZero() {
		t.Error("since not parsed")
	}
	if len(out.Messages) != 1 || out.Total != 1 {
		t.Errorf("unexpected output: %+v", out)
	}
}

func TestHandleListMessages_BadSince(t *testing.T) {
	s := newTestServer(t, &fakeMailbox{})
	_, _, err := s.handleListMessages(context.Background(), &mcp.CallToolRequest{}, ListMessagesInput{
		Since: "not-a-date",
	})
	if err == nil {
		t.Fatal("expected error for invalid since")
	}
}

func TestHandleGetMessage_RequiresUID(t *testing.T) {
	s := newTestServer(t, &fakeMailbox{})
	_, _, err := s.handleGetMessage(context.Background(), &mcp.CallToolRequest{}, GetMessageInput{})
	if err == nil {
		t.Fatal("expected error for missing uid")
	}
}

func TestHandleGetMessage_IncludeBodyDefaultTrue(t *testing.T) {
	mb := &fakeMailbox{
		getResult: mailbox.FullMessage{
			MessageSummary: mailbox.MessageSummary{UID: "5", Subject: "X"},
			TextBody:       "hello",
			HTMLBody:       "<p>hi</p>",
		},
	}
	s := newTestServer(t, mb)
	_, out, err := s.handleGetMessage(context.Background(), &mcp.CallToolRequest{}, GetMessageInput{UID: "5"})
	if err != nil {
		t.Fatal(err)
	}
	if out.TextBody != "hello" {
		t.Errorf("TextBody should be included by default; got %q", out.TextBody)
	}
	if out.HTMLBody != "" {
		t.Errorf("HTMLBody should not be included unless requested; got %q", out.HTMLBody)
	}
}

func TestHandleGetMessage_HTMLOptIn(t *testing.T) {
	mb := &fakeMailbox{
		getResult: mailbox.FullMessage{
			MessageSummary: mailbox.MessageSummary{UID: "5"},
			TextBody:       "t",
			HTMLBody:       "<p>h</p>",
		},
	}
	s := newTestServer(t, mb)
	_, out, err := s.handleGetMessage(context.Background(), &mcp.CallToolRequest{}, GetMessageInput{UID: "5", IncludeHTML: true})
	if err != nil {
		t.Fatal(err)
	}
	if out.HTMLBody != "<p>h</p>" {
		t.Errorf("HTMLBody = %q", out.HTMLBody)
	}
}

func TestHandleSendMessage_Validation(t *testing.T) {
	s := newTestServer(t, &fakeMailbox{})
	cases := []struct {
		name string
		in   SendMessageInput
	}{
		{"no to", SendMessageInput{Subject: "s", TextBody: "b"}},
		{"no subject", SendMessageInput{To: []string{"a@b.c"}, TextBody: "b"}},
		{"no body", SendMessageInput{To: []string{"a@b.c"}, Subject: "s"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := s.handleSendMessage(context.Background(), &mcp.CallToolRequest{}, c.in)
			if err == nil {
				t.Errorf("expected validation error")
			}
		})
	}
}

func TestHandleSendMessage_DefaultSaveToSent(t *testing.T) {
	mb := &fakeMailbox{sendResult: mailbox.SendResult{MessageID: "x@y", SavedToSent: true, SentFolder: "Sent"}}
	s := newTestServer(t, mb)
	_, out, err := s.handleSendMessage(context.Background(), &mcp.CallToolRequest{}, SendMessageInput{
		To: []string{"alice@example.org"}, Subject: "s", TextBody: "b",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !mb.sendSaveToSent {
		t.Error("default save_to_sent should be true")
	}
	if out.MessageID != "x@y" || !out.SavedToSent {
		t.Errorf("output = %+v", out)
	}
}

func TestHandleSendMessage_ExplicitFalseSaveToSent(t *testing.T) {
	mb := &fakeMailbox{sendResult: mailbox.SendResult{MessageID: "x@y"}}
	s := newTestServer(t, mb)
	f := false
	_, _, err := s.handleSendMessage(context.Background(), &mcp.CallToolRequest{}, SendMessageInput{
		To: []string{"alice@example.org"}, Subject: "s", TextBody: "b", SaveToSent: &f,
	})
	if err != nil {
		t.Fatal(err)
	}
	if mb.sendSaveToSent {
		t.Error("save_to_sent=false should be honored")
	}
}

func TestHandleReplyMessage_Validation(t *testing.T) {
	s := newTestServer(t, &fakeMailbox{})
	_, _, err := s.handleReplyMessage(context.Background(), &mcp.CallToolRequest{}, ReplyMessageInput{TextBody: "b"})
	if err == nil {
		t.Error("expected error for missing in_reply_to_uid")
	}
	_, _, err = s.handleReplyMessage(context.Background(), &mcp.CallToolRequest{}, ReplyMessageInput{InReplyToUID: "1"})
	if err == nil {
		t.Error("expected error for missing body")
	}
}

func TestHandleReplyMessage_PassesThrough(t *testing.T) {
	mb := &fakeMailbox{replyResult: mailbox.SendResult{MessageID: "r@x", SavedToSent: true, SentFolder: "Sent"}}
	s := newTestServer(t, mb)
	_, out, err := s.handleReplyMessage(context.Background(), &mcp.CallToolRequest{}, ReplyMessageInput{
		InReplyToUID: "42",
		Folder:       "INBOX",
		TextBody:     "ok",
		ReplyAll:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !mb.replyCalled || mb.replyUID != "42" || mb.replyFolder != "INBOX" || !mb.replyOpts.ReplyAll {
		t.Errorf("reply args mishandled: uid=%q folder=%q opts=%+v", mb.replyUID, mb.replyFolder, mb.replyOpts)
	}
	if !mb.replySaveToSent {
		t.Error("default save_to_sent should be true")
	}
	if out.MessageID != "r@x" {
		t.Errorf("out = %+v", out)
	}
}

func TestHandleMarkRead_RequiresUIDs(t *testing.T) {
	s := newTestServer(t, &fakeMailbox{})
	_, _, err := s.handleMarkRead(context.Background(), &mcp.CallToolRequest{}, MarkSeenInput{})
	if err == nil {
		t.Fatal("expected error for empty uids")
	}
}

func TestHandleMarkRead_AndUnread(t *testing.T) {
	mb := &fakeMailbox{}
	s := newTestServer(t, mb)
	_, out, err := s.handleMarkRead(context.Background(), &mcp.CallToolRequest{}, MarkSeenInput{UIDs: []string{"1", "2"}, Folder: "INBOX"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Updated != 2 || !mb.setSeenValue || mb.setSeenFolder != "INBOX" {
		t.Errorf("mark_read args = folder=%q seen=%v updated=%d", mb.setSeenFolder, mb.setSeenValue, out.Updated)
	}

	mb2 := &fakeMailbox{}
	s2 := newTestServer(t, mb2)
	_, _, err = s2.handleMarkUnread(context.Background(), &mcp.CallToolRequest{}, MarkSeenInput{UIDs: []string{"5"}})
	if err != nil {
		t.Fatal(err)
	}
	if mb2.setSeenValue {
		t.Error("mark_unread should call SetSeen with seen=false")
	}
}

func TestHandleListFolders(t *testing.T) {
	mb := &fakeMailbox{folders: []mailbox.Folder{
		{Name: "INBOX"},
		{Name: "Sent", SpecialUse: []string{`\Sent`}},
	}}
	s := newTestServer(t, mb)
	_, out, err := s.handleListFolders(context.Background(), &mcp.CallToolRequest{}, ListFoldersInput{})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Folders) != 2 {
		t.Errorf("folders = %+v", out.Folders)
	}
	if out.Folders[1].SpecialUse[0] != `\Sent` {
		t.Errorf("special-use not propagated: %+v", out.Folders[1])
	}
}

func TestHandleSearchMessages_BadSince(t *testing.T) {
	s := newTestServer(t, &fakeMailbox{})
	_, _, err := s.handleSearchMessages(context.Background(), &mcp.CallToolRequest{}, SearchMessagesInput{Since: "junk"})
	if err == nil {
		t.Fatal("expected parse error")
	}
}

func TestHandleSendMessage_PropagatesError(t *testing.T) {
	mb := &fakeMailbox{sendErr: errors.New("smtp down")}
	s := newTestServer(t, mb)
	_, _, err := s.handleSendMessage(context.Background(), &mcp.CallToolRequest{}, SendMessageInput{
		To: []string{"a@b.c"}, Subject: "s", TextBody: "b",
	})
	if err == nil {
		t.Fatal("expected error")
	}
}
