package mailbox

import "time"

type MessageSummary struct {
	UID            string    `json:"uid"`
	Folder         string    `json:"folder"`
	From           string    `json:"from"`
	To             []string  `json:"to,omitempty"`
	Subject        string    `json:"subject"`
	Date           time.Time `json:"date"`
	Flags          []string  `json:"flags"`
	Snippet        string    `json:"snippet"`
	HasAttachments bool      `json:"has_attachments"`
	SizeBytes      int       `json:"size_bytes"`
}

type AttachmentMeta struct {
	PartID    string `json:"part_id"`
	Filename  string `json:"filename"`
	MIMEType  string `json:"mime_type"`
	SizeBytes int    `json:"size_bytes"`
}

type FullMessage struct {
	MessageSummary
	Headers     map[string]string `json:"headers"`
	TextBody    string            `json:"text_body,omitempty"`
	HTMLBody    string            `json:"html_body,omitempty"`
	Attachments []AttachmentMeta  `json:"attachments"`
	MessageID   string            `json:"message_id"`
	References  []string          `json:"references,omitempty"`
	InReplyTo   string            `json:"in_reply_to,omitempty"`
	ReplyTo     []string          `json:"reply_to,omitempty"`
	Cc          []string          `json:"cc,omitempty"`
}

type Folder struct {
	Name       string   `json:"name"`
	Delimiter  string   `json:"delimiter"`
	SpecialUse []string `json:"special_use,omitempty"`
	Subscribed bool     `json:"subscribed"`
}

type ListFilters struct {
	Folder          string
	UnreadOnly      bool
	Since           time.Time
	From            string
	SubjectContains string
	Limit           int
	Offset          int
}

type SearchFilters struct {
	Folder   string
	RawQuery string
	Since    time.Time
	Before   time.Time
	From     string
	To       string
	Subject  string
	Body     string
	Limit    int
}

type SendAttachment struct {
	Filename   string
	MIMEType   string
	ContentB64 string
}

type OutgoingMessage struct {
	From        string
	To          []string
	Cc          []string
	Bcc         []string
	Subject     string
	TextBody    string
	HTMLBody    string
	Attachments []SendAttachment
	InReplyTo   string
	References  []string
}

type SendResult struct {
	MessageID   string
	SavedToSent bool
	SentFolder  string
	AppendError string
}
