package mcpserver

import (
	"encoding/json"
	"net/http"

	"github.com/easyoneweb/easy-mail-mcp/internal/mailbox"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	implName    = "easy-mail-mcp"
	implVersion = "0.1.0"
)

// Server bundles the MCP server, mailbox dependency, and HTTP routing.
type Server struct {
	mb       mailbox.Mailbox
	token    string
	mcp      *mcp.Server
	mux      *http.ServeMux
}

// New constructs the MCP server with all 8 tools registered.
func New(mb mailbox.Mailbox, token string) *Server {
	s := &Server{mb: mb, token: token}
	s.mcp = mcp.NewServer(&mcp.Implementation{Name: implName, Version: implVersion}, nil)
	s.registerTools()
	s.mux = http.NewServeMux()

	mcpHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return s.mcp
	}, nil)
	s.mux.Handle("/mcp", bearerAuth(token, mcpHandler))
	s.mux.Handle("/mcp/", bearerAuth(token, mcpHandler))
	s.mux.HandleFunc("/healthz", s.handleHealth)
	return s
}

func (s *Server) registerTools() {
	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "list_messages",
		Description: "List recent message summaries from a folder, with optional filters (unread_only, since, from, subject_contains).",
	}, s.handleListMessages)

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "get_message",
		Description: "Fetch a full message by UID — headers, text/html bodies, and attachment metadata.",
	}, s.handleGetMessage)

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "search_messages",
		Description: "Search messages by date range, From, To, Subject, or Body substring.",
	}, s.handleSearchMessages)

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "mark_read",
		Description: "Mark messages as \\Seen by UID.",
	}, s.handleMarkRead)

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "mark_unread",
		Description: "Clear the \\Seen flag on messages by UID.",
	}, s.handleMarkUnread)

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "list_folders",
		Description: "List all visible IMAP folders, including SPECIAL-USE attributes.",
	}, s.handleListFolders)

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "send_message",
		Description: "Send a new email via SMTP and (by default) save a copy to the Sent folder.",
	}, s.handleSendMessage)

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "reply_message",
		Description: "Reply to an existing message by UID — auto-derives To, Subject (Re:), In-Reply-To, References. Optionally quotes the original body.",
	}, s.handleReplyMessage)
}

// Handler returns the http.Handler bundling /mcp and /healthz routes.
func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	body := map[string]any{
		"status":         "ok",
		"version":        implVersion,
		"imap_connected": s.mb.IsConnected(),
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}
