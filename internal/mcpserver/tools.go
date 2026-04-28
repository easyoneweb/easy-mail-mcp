package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/easyoneweb/easy-mail-mcp/internal/mailbox"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ---------------- list_messages ----------------

type ListMessagesInput struct {
	Folder          string `json:"folder,omitempty"           jsonschema:"Folder name; default INBOX"`
	UnreadOnly      bool   `json:"unread_only,omitempty"      jsonschema:"Only messages without the Seen flag"`
	Since           string `json:"since,omitempty"            jsonschema:"RFC3339 lower bound on Date"`
	From            string `json:"from,omitempty"             jsonschema:"Substring match on From header"`
	SubjectContains string `json:"subject_contains,omitempty" jsonschema:"Substring match on Subject"`
	Limit           int    `json:"limit,omitempty"            jsonschema:"Max results (default 50, max 200)"`
	Offset          int    `json:"offset,omitempty"           jsonschema:"Skip N most-recent results"`
}

type MessageSummaryJSON struct {
	UID            string   `json:"uid"`
	Folder         string   `json:"folder"`
	From           string   `json:"from"`
	To             []string `json:"to,omitempty"`
	Subject        string   `json:"subject"`
	Date           string   `json:"date"`
	Flags          []string `json:"flags"`
	Snippet        string   `json:"snippet"`
	HasAttachments bool     `json:"has_attachments"`
	SizeBytes      int      `json:"size_bytes"`
}

type ListMessagesOutput struct {
	Messages []MessageSummaryJSON `json:"messages"`
	Total    int                  `json:"total"`
}

func (s *Server) handleListMessages(ctx context.Context, req *mcp.CallToolRequest, in ListMessagesInput) (*mcp.CallToolResult, ListMessagesOutput, error) {
	f := mailbox.ListFilters{
		Folder:          in.Folder,
		UnreadOnly:      in.UnreadOnly,
		From:            in.From,
		SubjectContains: in.SubjectContains,
		Limit:           in.Limit,
		Offset:          in.Offset,
	}
	if in.Since != "" {
		t, err := time.Parse(time.RFC3339, in.Since)
		if err != nil {
			return nil, ListMessagesOutput{}, fmt.Errorf("invalid since: %w", err)
		}
		f.Since = t
	}
	msgs, total, err := s.mb.ListMessages(ctx, f)
	if err != nil {
		return nil, ListMessagesOutput{}, err
	}
	out := ListMessagesOutput{
		Messages: summariesToJSON(msgs),
		Total:    total,
	}
	return nil, out, nil
}

func summariesToJSON(in []mailbox.MessageSummary) []MessageSummaryJSON {
	out := make([]MessageSummaryJSON, len(in))
	for i, m := range in {
		out[i] = MessageSummaryJSON{
			UID:            m.UID,
			Folder:         m.Folder,
			From:           m.From,
			To:             m.To,
			Subject:        m.Subject,
			Date:           formatTime(m.Date),
			Flags:          m.Flags,
			Snippet:        m.Snippet,
			HasAttachments: m.HasAttachments,
			SizeBytes:      m.SizeBytes,
		}
	}
	return out
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// ---------------- get_message ----------------

type GetMessageInput struct {
	UID         string `json:"uid"          jsonschema:"Message UID as string"`
	Folder      string `json:"folder,omitempty"`
	IncludeBody *bool  `json:"include_body,omitempty"  jsonschema:"Include text/plain body (default true)"`
	IncludeHTML bool   `json:"include_html,omitempty"  jsonschema:"Include text/html body"`
}

type AttachmentMetaJSON struct {
	PartID    string `json:"part_id"`
	Filename  string `json:"filename"`
	MIMEType  string `json:"mime_type"`
	SizeBytes int    `json:"size_bytes"`
}

type FullMessageJSON struct {
	MessageSummaryJSON
	Headers     map[string]string    `json:"headers"`
	TextBody    string               `json:"text_body,omitempty"`
	HTMLBody    string               `json:"html_body,omitempty"`
	Attachments []AttachmentMetaJSON `json:"attachments"`
	MessageID   string               `json:"message_id"`
	References  []string             `json:"references,omitempty"`
	InReplyTo   string               `json:"in_reply_to,omitempty"`
	ReplyTo     []string             `json:"reply_to,omitempty"`
	Cc          []string             `json:"cc,omitempty"`
}

func (s *Server) handleGetMessage(ctx context.Context, req *mcp.CallToolRequest, in GetMessageInput) (*mcp.CallToolResult, FullMessageJSON, error) {
	if in.UID == "" {
		return nil, FullMessageJSON{}, fmt.Errorf("uid is required")
	}
	msg, err := s.mb.GetMessage(ctx, in.Folder, in.UID)
	if err != nil {
		return nil, FullMessageJSON{}, err
	}
	includeBody := true
	if in.IncludeBody != nil {
		includeBody = *in.IncludeBody
	}
	out := FullMessageJSON{
		MessageSummaryJSON: MessageSummaryJSON{
			UID:            msg.UID,
			Folder:         msg.Folder,
			From:           msg.From,
			To:             msg.To,
			Subject:        msg.Subject,
			Date:           formatTime(msg.Date),
			Flags:          msg.Flags,
			Snippet:        msg.Snippet,
			HasAttachments: msg.HasAttachments,
			SizeBytes:      msg.SizeBytes,
		},
		Headers:     msg.Headers,
		MessageID:   msg.MessageID,
		References:  msg.References,
		InReplyTo:   msg.InReplyTo,
		ReplyTo:     msg.ReplyTo,
		Cc:          msg.Cc,
		Attachments: attachmentsToJSON(msg.Attachments),
	}
	if includeBody {
		out.TextBody = msg.TextBody
	}
	if in.IncludeHTML {
		out.HTMLBody = msg.HTMLBody
	}
	return nil, out, nil
}

func attachmentsToJSON(in []mailbox.AttachmentMeta) []AttachmentMetaJSON {
	out := make([]AttachmentMetaJSON, len(in))
	for i, a := range in {
		out[i] = AttachmentMetaJSON{
			PartID:    a.PartID,
			Filename:  a.Filename,
			MIMEType:  a.MIMEType,
			SizeBytes: a.SizeBytes,
		}
	}
	return out
}

// ---------------- search_messages ----------------

type SearchMessagesInput struct {
	Folder   string `json:"folder,omitempty"`
	Since    string `json:"since,omitempty"`
	Before   string `json:"before,omitempty"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	Subject  string `json:"subject,omitempty"`
	Body     string `json:"body,omitempty"  jsonschema:"Substring match in body"`
	Limit    int    `json:"limit,omitempty"`
}

func (s *Server) handleSearchMessages(ctx context.Context, req *mcp.CallToolRequest, in SearchMessagesInput) (*mcp.CallToolResult, ListMessagesOutput, error) {
	f := mailbox.SearchFilters{
		Folder:  in.Folder,
		From:    in.From,
		To:      in.To,
		Subject: in.Subject,
		Body:    in.Body,
		Limit:   in.Limit,
	}
	if in.Since != "" {
		t, err := time.Parse(time.RFC3339, in.Since)
		if err != nil {
			return nil, ListMessagesOutput{}, fmt.Errorf("invalid since: %w", err)
		}
		f.Since = t
	}
	if in.Before != "" {
		t, err := time.Parse(time.RFC3339, in.Before)
		if err != nil {
			return nil, ListMessagesOutput{}, fmt.Errorf("invalid before: %w", err)
		}
		f.Before = t
	}
	msgs, total, err := s.mb.Search(ctx, f)
	if err != nil {
		return nil, ListMessagesOutput{}, err
	}
	return nil, ListMessagesOutput{Messages: summariesToJSON(msgs), Total: total}, nil
}

// ---------------- mark_read / mark_unread ----------------

type MarkSeenInput struct {
	UIDs   []string `json:"uids" jsonschema:"UIDs to mark"`
	Folder string   `json:"folder,omitempty"`
}

type MarkSeenOutput struct {
	Updated int `json:"updated"`
}

func (s *Server) handleMarkRead(ctx context.Context, req *mcp.CallToolRequest, in MarkSeenInput) (*mcp.CallToolResult, MarkSeenOutput, error) {
	if len(in.UIDs) == 0 {
		return nil, MarkSeenOutput{}, fmt.Errorf("uids is required")
	}
	n, err := s.mb.SetSeen(ctx, in.Folder, in.UIDs, true)
	if err != nil {
		return nil, MarkSeenOutput{}, err
	}
	return nil, MarkSeenOutput{Updated: n}, nil
}

func (s *Server) handleMarkUnread(ctx context.Context, req *mcp.CallToolRequest, in MarkSeenInput) (*mcp.CallToolResult, MarkSeenOutput, error) {
	if len(in.UIDs) == 0 {
		return nil, MarkSeenOutput{}, fmt.Errorf("uids is required")
	}
	n, err := s.mb.SetSeen(ctx, in.Folder, in.UIDs, false)
	if err != nil {
		return nil, MarkSeenOutput{}, err
	}
	return nil, MarkSeenOutput{Updated: n}, nil
}

// ---------------- list_folders ----------------

type ListFoldersInput struct{}

type FolderJSON struct {
	Name       string   `json:"name"`
	Delimiter  string   `json:"delimiter"`
	SpecialUse []string `json:"special_use,omitempty"`
}

type ListFoldersOutput struct {
	Folders []FolderJSON `json:"folders"`
}

func (s *Server) handleListFolders(ctx context.Context, req *mcp.CallToolRequest, in ListFoldersInput) (*mcp.CallToolResult, ListFoldersOutput, error) {
	folders, err := s.mb.ListFolders(ctx)
	if err != nil {
		return nil, ListFoldersOutput{}, err
	}
	out := ListFoldersOutput{Folders: make([]FolderJSON, len(folders))}
	for i, f := range folders {
		out.Folders[i] = FolderJSON{Name: f.Name, Delimiter: f.Delimiter, SpecialUse: f.SpecialUse}
	}
	return nil, out, nil
}

// ---------------- send_message ----------------

type SendAttachmentJSON struct {
	Filename   string `json:"filename"`
	MIMEType   string `json:"mime_type"`
	ContentB64 string `json:"content_base64" jsonschema:"Base64-encoded content"`
}

type SendMessageInput struct {
	To          []string             `json:"to"`
	Cc          []string             `json:"cc,omitempty"`
	Bcc         []string             `json:"bcc,omitempty"`
	Subject     string               `json:"subject"`
	TextBody    string               `json:"text_body,omitempty"`
	HTMLBody    string               `json:"html_body,omitempty"`
	Attachments []SendAttachmentJSON `json:"attachments,omitempty"`
	SaveToSent  *bool                `json:"save_to_sent,omitempty" jsonschema:"Default true"`
}

type SendMessageOutput struct {
	MessageID   string `json:"message_id"`
	SavedToSent bool   `json:"saved_to_sent"`
	SentFolder  string `json:"sent_folder,omitempty"`
	AppendError string `json:"append_error,omitempty"`
}

func (s *Server) handleSendMessage(ctx context.Context, req *mcp.CallToolRequest, in SendMessageInput) (*mcp.CallToolResult, SendMessageOutput, error) {
	if len(in.To) == 0 {
		return nil, SendMessageOutput{}, fmt.Errorf("to is required")
	}
	if in.Subject == "" {
		return nil, SendMessageOutput{}, fmt.Errorf("subject is required")
	}
	if in.TextBody == "" && in.HTMLBody == "" {
		return nil, SendMessageOutput{}, fmt.Errorf("text_body or html_body is required")
	}
	saveToSent := true
	if in.SaveToSent != nil {
		saveToSent = *in.SaveToSent
	}
	msg := mailbox.OutgoingMessage{
		To:          in.To,
		Cc:          in.Cc,
		Bcc:         in.Bcc,
		Subject:     in.Subject,
		TextBody:    in.TextBody,
		HTMLBody:    in.HTMLBody,
		Attachments: convertAttachments(in.Attachments),
	}
	res, err := s.mb.SendAndSave(ctx, msg, saveToSent)
	if err != nil {
		return nil, SendMessageOutput{}, err
	}
	return nil, SendMessageOutput(res), nil
}

func convertAttachments(in []SendAttachmentJSON) []mailbox.SendAttachment {
	out := make([]mailbox.SendAttachment, len(in))
	for i, a := range in {
		out[i] = mailbox.SendAttachment{Filename: a.Filename, MIMEType: a.MIMEType, ContentB64: a.ContentB64}
	}
	return out
}

// ---------------- reply_message ----------------

type ReplyMessageInput struct {
	InReplyToUID          string               `json:"in_reply_to_uid"`
	Folder                string               `json:"folder,omitempty"`
	TextBody              string               `json:"text_body,omitempty"`
	HTMLBody              string               `json:"html_body,omitempty"`
	Attachments           []SendAttachmentJSON `json:"attachments,omitempty"`
	IncludeQuotedOriginal bool                 `json:"include_quoted_original,omitempty"`
	ReplyAll              bool                 `json:"reply_all,omitempty"`
	SaveToSent            *bool                `json:"save_to_sent,omitempty"`
}

func (s *Server) handleReplyMessage(ctx context.Context, req *mcp.CallToolRequest, in ReplyMessageInput) (*mcp.CallToolResult, SendMessageOutput, error) {
	if in.InReplyToUID == "" {
		return nil, SendMessageOutput{}, fmt.Errorf("in_reply_to_uid is required")
	}
	if in.TextBody == "" && in.HTMLBody == "" {
		return nil, SendMessageOutput{}, fmt.Errorf("text_body or html_body is required")
	}
	saveToSent := true
	if in.SaveToSent != nil {
		saveToSent = *in.SaveToSent
	}
	draft := mailbox.OutgoingMessage{
		TextBody:    in.TextBody,
		HTMLBody:    in.HTMLBody,
		Attachments: convertAttachments(in.Attachments),
	}
	opts := mailbox.ReplyOptions{
		ReplyAll:              in.ReplyAll,
		IncludeQuotedOriginal: in.IncludeQuotedOriginal,
	}
	res, err := s.mb.Reply(ctx, in.Folder, in.InReplyToUID, draft, opts, saveToSent)
	if err != nil {
		return nil, SendMessageOutput{}, err
	}
	return nil, SendMessageOutput(res), nil
}

// jsonMustMarshal is a small helper used by tests.
func jsonMustMarshal(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
