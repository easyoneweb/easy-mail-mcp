package mailbox

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

const (
	noopInterval     = 4 * time.Minute
	defaultListLimit = 50
	maxListLimit     = 200
	snippetMaxBytes  = 2048 // enough for ~200 chars of any plausible encoding
)

type IMAPClientConfig struct {
	Host          string
	Port          int
	Username      string
	Password      string
	UseTLS        bool
	TLSSkipVerify bool
	TLSServerName string
	TLSMaxVersion string
}

// IMAPClient wraps a single long-lived imapclient.Client guarded by a mutex.
// On error it marks itself dirty and reconnects on the next call.
type IMAPClient struct {
	cfg IMAPClientConfig

	mu       sync.Mutex
	c        *imapclient.Client
	dirty    bool
	selected string // currently-selected mailbox
	stopNoop chan struct{}
}

func NewIMAPClient(cfg IMAPClientConfig) *IMAPClient {
	return &IMAPClient{cfg: cfg}
}

// Connect establishes the initial IMAP session and starts the NOOP keepalive
// goroutine. Safe to call once at startup; reconnects happen lazily on error.
func (c *IMAPClient) Connect(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dialLocked(ctx)
}

func (c *IMAPClient) dialLocked(ctx context.Context) error {
	if c.c != nil {
		_ = c.c.Close()
		c.c = nil
	}
	if c.stopNoop != nil {
		close(c.stopNoop)
		c.stopNoop = nil
	}

	addr := net.JoinHostPort(c.cfg.Host, strconv.Itoa(c.cfg.Port))
	maxVer, err := resolveMaxVersion(c.cfg.TLSMaxVersion)
	if err != nil {
		return fmt.Errorf("imap tls config: %w", err)
	}
	tlsCfg := &tls.Config{
		ServerName:         resolveServerName(c.cfg.Host, c.cfg.TLSServerName),
		InsecureSkipVerify: c.cfg.TLSSkipVerify,
		MaxVersion:         maxVer,
	}

	type result struct {
		c   *imapclient.Client
		err error
	}
	ch := make(chan result, 1)
	go func() {
		var (
			cli *imapclient.Client
			err error
		)
		if c.cfg.UseTLS {
			cli, err = imapclient.DialTLS(addr, &imapclient.Options{TLSConfig: tlsCfg})
		} else {
			cli, err = imapclient.DialInsecure(addr, nil)
		}
		ch <- result{cli, err}
	}()

	var r result
	select {
	case <-ctx.Done():
		return ctx.Err()
	case r = <-ch:
	}
	if r.err != nil {
		return fmt.Errorf("dial imap %s: %w", addr, r.err)
	}
	if err := r.c.Login(c.cfg.Username, c.cfg.Password).Wait(); err != nil {
		_ = r.c.Close()
		return fmt.Errorf("imap login: %w", err)
	}
	c.c = r.c
	c.dirty = false
	c.selected = ""
	c.stopNoop = make(chan struct{})
	go c.noopLoop(c.stopNoop)
	return nil
}

func (c *IMAPClient) noopLoop(stop <-chan struct{}) {
	t := time.NewTicker(noopInterval)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			c.mu.Lock()
			if c.c != nil && !c.dirty {
				if err := c.c.Noop().Wait(); err != nil {
					c.dirty = true
				}
			}
			c.mu.Unlock()
		}
	}
}

// Close releases the IMAP session.
func (c *IMAPClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopNoop != nil {
		close(c.stopNoop)
		c.stopNoop = nil
	}
	if c.c == nil {
		return nil
	}
	_ = c.c.Logout().Wait()
	err := c.c.Close()
	c.c = nil
	return err
}

// IsConnected returns whether the cached client is alive (best-effort).
func (c *IMAPClient) IsConnected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.c != nil && !c.dirty
}

// ensureLocked returns a usable client, redialing if dirty. Caller holds c.mu.
func (c *IMAPClient) ensureLocked(ctx context.Context) (*imapclient.Client, error) {
	if c.c == nil || c.dirty {
		if err := c.dialLocked(ctx); err != nil {
			return nil, err
		}
	}
	return c.c, nil
}

// markDirtyLocked tags the client for redial on the next call.
func (c *IMAPClient) markDirtyLocked(err error) error {
	c.dirty = true
	return err
}

func (c *IMAPClient) selectLocked(ctx context.Context, folder string) error {
	if folder == "" {
		folder = "INBOX"
	}
	if c.selected == folder {
		return nil
	}
	cli, err := c.ensureLocked(ctx)
	if err != nil {
		return err
	}
	if _, err := cli.Select(folder, nil).Wait(); err != nil {
		return c.markDirtyLocked(fmt.Errorf("select %q: %w", folder, err))
	}
	c.selected = folder
	return nil
}

// ListFolders returns all visible folders with SPECIAL-USE attributes.
func (c *IMAPClient) ListFolders(ctx context.Context) ([]Folder, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cli, err := c.ensureLocked(ctx)
	if err != nil {
		return nil, err
	}
	cmd := cli.List("", "*", &imap.ListOptions{ReturnSpecialUse: true})
	data, err := cmd.Collect()
	if err != nil {
		return nil, c.markDirtyLocked(fmt.Errorf("list: %w", err))
	}
	out := make([]Folder, 0, len(data))
	for _, ld := range data {
		f := Folder{
			Name:      ld.Mailbox,
			Delimiter: string(ld.Delim),
		}
		for _, a := range ld.Attrs {
			s := string(a)
			if strings.HasPrefix(s, `\`) && isSpecialUse(s) {
				f.SpecialUse = append(f.SpecialUse, s)
			}
		}
		out = append(out, f)
	}
	return out, nil
}

func isSpecialUse(attr string) bool {
	switch attr {
	case `\All`, `\Archive`, `\Drafts`, `\Flagged`, `\Junk`, `\Sent`, `\Trash`, `\Important`:
		return true
	}
	return false
}

// ListMessages returns recent message summaries for a folder, applying filters.
func (c *IMAPClient) ListMessages(ctx context.Context, f ListFilters) ([]MessageSummary, int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.selectLocked(ctx, f.Folder); err != nil {
		return nil, 0, err
	}
	cli := c.c

	limit := f.Limit
	if limit <= 0 {
		limit = defaultListLimit
	}
	if limit > maxListLimit {
		limit = maxListLimit
	}

	criteria := buildSearchCriteria(f)
	uids, err := uidSearch(cli, criteria)
	if err != nil {
		return nil, 0, c.markDirtyLocked(err)
	}
	total := len(uids)

	// Reverse-chronological: highest UIDs first (server typically appends in
	// arrival order; not perfect but cheap and good enough for v0.1.0).
	reverseUIDs(uids)
	if f.Offset > 0 && f.Offset < len(uids) {
		uids = uids[f.Offset:]
	} else if f.Offset >= len(uids) {
		uids = nil
	}
	if len(uids) > limit {
		uids = uids[:limit]
	}
	if len(uids) == 0 {
		return []MessageSummary{}, total, nil
	}

	summaries, err := c.fetchSummariesLocked(ctx, f.Folder, uids)
	if err != nil {
		return nil, 0, err
	}
	return summaries, total, nil
}

func buildSearchCriteria(f ListFilters) *imap.SearchCriteria {
	c := &imap.SearchCriteria{}
	if f.UnreadOnly {
		c.NotFlag = append(c.NotFlag, imap.FlagSeen)
	}
	if !f.Since.IsZero() {
		c.Since = f.Since
	}
	if f.From != "" {
		c.Header = append(c.Header, imap.SearchCriteriaHeaderField{Key: "From", Value: f.From})
	}
	if f.SubjectContains != "" {
		c.Header = append(c.Header, imap.SearchCriteriaHeaderField{Key: "Subject", Value: f.SubjectContains})
	}
	return c
}

func uidSearch(cli *imapclient.Client, c *imap.SearchCriteria) ([]imap.UID, error) {
	data, err := cli.UIDSearch(c, nil).Wait()
	if err != nil {
		return nil, fmt.Errorf("uid search: %w", err)
	}
	return data.AllUIDs(), nil
}

func reverseUIDs(s []imap.UID) {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		s[i], s[j] = s[j], s[i]
	}
}

// fetchSummariesLocked fetches envelope+flags+size+bodystructure for the given UIDs.
func (c *IMAPClient) fetchSummariesLocked(ctx context.Context, folder string, uids []imap.UID) ([]MessageSummary, error) {
	cli := c.c
	set := imap.UIDSetNum(uids...)
	opts := &imap.FetchOptions{
		UID:           true,
		Envelope:      true,
		Flags:         true,
		RFC822Size:    true,
		BodyStructure: &imap.FetchItemBodyStructure{Extended: false},
	}
	msgs, err := cli.Fetch(set, opts).Collect()
	if err != nil {
		return nil, c.markDirtyLocked(fmt.Errorf("fetch: %w", err))
	}

	out := make([]MessageSummary, 0, len(msgs))
	for _, m := range msgs {
		s := MessageSummary{
			UID:       strconv.FormatUint(uint64(m.UID), 10),
			Folder:    folder,
			Flags:     flagsToStrings(m.Flags),
			SizeBytes: int(m.RFC822Size),
		}
		if m.Envelope != nil {
			s.From = addressesToStrings(m.Envelope.From, 1)
			toAddrs := addressesToList(m.Envelope.To)
			s.To = toAddrs
			s.Subject = m.Envelope.Subject
			s.Date = m.Envelope.Date
		}
		if m.BodyStructure != nil {
			s.HasAttachments = bodyHasAttachments(m.BodyStructure)
		}
		out = append(out, s)
	}
	// Preserve UID ordering as supplied (reverse-chronological).
	uidIndex := make(map[imap.UID]int, len(uids))
	for i, u := range uids {
		uidIndex[u] = i
	}
	sortByUIDOrder(out, uidIndex)
	return out, nil
}

func sortByUIDOrder(s []MessageSummary, order map[imap.UID]int) {
	idxOf := func(uidStr string) int {
		n, err := strconv.ParseUint(uidStr, 10, 32)
		if err != nil {
			return 1 << 30
		}
		if i, ok := order[imap.UID(uint32(n))]; ok {
			return i
		}
		return 1 << 30
	}
	// Insertion sort — set is small (≤200).
	for i := 1; i < len(s); i++ {
		j := i
		for j > 0 && idxOf(s[j].UID) < idxOf(s[j-1].UID) {
			s[j], s[j-1] = s[j-1], s[j]
			j--
		}
	}
}

func flagsToStrings(in []imap.Flag) []string {
	out := make([]string, len(in))
	for i, f := range in {
		out[i] = string(f)
	}
	return out
}

func addressesToStrings(addrs []imap.Address, max int) string {
	list := addressesToList(addrs)
	if max > 0 && len(list) > max {
		list = list[:max]
	}
	return strings.Join(list, ", ")
}

func addressesToList(addrs []imap.Address) []string {
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		mb := a.Mailbox
		host := a.Host
		if mb == "" || host == "" {
			continue
		}
		full := mb + "@" + host
		if a.Name != "" {
			out = append(out, fmt.Sprintf("%s <%s>", a.Name, full))
		} else {
			out = append(out, full)
		}
	}
	return out
}

func bodyHasAttachments(bs imap.BodyStructure) bool {
	found := false
	bs.Walk(func(path []int, part imap.BodyStructure) bool {
		sp, ok := part.(*imap.BodyStructureSinglePart)
		if !ok {
			return true
		}
		if d := sp.Disposition(); d != nil && strings.EqualFold(d.Value, "attachment") {
			found = true
			return false
		}
		return true
	})
	return found
}

// FetchOne returns the full RFC 5322 bytes for a UID, plus the parsed form.
func (c *IMAPClient) FetchOne(ctx context.Context, folder, uidStr string) (FullMessage, []byte, error) {
	uid, err := parseUID(uidStr)
	if err != nil {
		return FullMessage{}, nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.selectLocked(ctx, folder); err != nil {
		return FullMessage{}, nil, err
	}
	cli := c.c
	set := imap.UIDSetNum(uid)
	opts := &imap.FetchOptions{
		UID:        true,
		Flags:      true,
		RFC822Size: true,
		BodySection: []*imap.FetchItemBodySection{
			{}, // empty == whole message
		},
	}
	msgs, err := cli.Fetch(set, opts).Collect()
	if err != nil {
		return FullMessage{}, nil, c.markDirtyLocked(fmt.Errorf("fetch one: %w", err))
	}
	if len(msgs) == 0 {
		return FullMessage{}, nil, fmt.Errorf("uid %d not found in %q", uid, folder)
	}
	m := msgs[0]
	if len(m.BodySection) == 0 {
		return FullMessage{}, nil, fmt.Errorf("uid %d returned no body", uid)
	}
	raw := m.BodySection[0].Bytes

	parsed, err := ParseFetched(raw)
	if err != nil {
		return FullMessage{}, raw, fmt.Errorf("parsing fetched message: %w", err)
	}
	parsed.UID = strconv.FormatUint(uint64(m.UID), 10)
	parsed.Folder = folder
	parsed.Flags = flagsToStrings(m.Flags)
	parsed.SizeBytes = int(m.RFC822Size)
	return parsed, raw, nil
}

func parseUID(s string) (imap.UID, error) {
	n, err := strconv.ParseUint(strings.TrimSpace(s), 10, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid uid %q: %w", s, err)
	}
	return imap.UID(uint32(n)), nil
}

// SetSeen toggles the \Seen flag on a UID set.
func (c *IMAPClient) SetSeen(ctx context.Context, folder string, uids []string, seen bool) (int, error) {
	if len(uids) == 0 {
		return 0, nil
	}
	parsed := make([]imap.UID, 0, len(uids))
	for _, s := range uids {
		uid, err := parseUID(s)
		if err != nil {
			return 0, err
		}
		parsed = append(parsed, uid)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.selectLocked(ctx, folder); err != nil {
		return 0, err
	}
	cli := c.c
	op := imap.StoreFlagsAdd
	if !seen {
		op = imap.StoreFlagsDel
	}
	store := &imap.StoreFlags{Op: op, Flags: []imap.Flag{imap.FlagSeen}, Silent: true}
	cmd := cli.Store(imap.UIDSetNum(parsed...), store, nil)
	if _, err := cmd.Collect(); err != nil {
		return 0, c.markDirtyLocked(fmt.Errorf("store flags: %w", err))
	}
	return len(parsed), nil
}

// Search runs SEARCH with structured criteria and returns summaries.
func (c *IMAPClient) Search(ctx context.Context, f SearchFilters) ([]MessageSummary, int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.selectLocked(ctx, f.Folder); err != nil {
		return nil, 0, err
	}
	cli := c.c

	criteria := &imap.SearchCriteria{}
	if !f.Since.IsZero() {
		criteria.Since = f.Since
	}
	if !f.Before.IsZero() {
		criteria.Before = f.Before
	}
	if f.From != "" {
		criteria.Header = append(criteria.Header, imap.SearchCriteriaHeaderField{Key: "From", Value: f.From})
	}
	if f.To != "" {
		criteria.Header = append(criteria.Header, imap.SearchCriteriaHeaderField{Key: "To", Value: f.To})
	}
	if f.Subject != "" {
		criteria.Header = append(criteria.Header, imap.SearchCriteriaHeaderField{Key: "Subject", Value: f.Subject})
	}
	if f.Body != "" {
		criteria.Body = append(criteria.Body, f.Body)
	}

	uids, err := uidSearch(cli, criteria)
	if err != nil {
		return nil, 0, c.markDirtyLocked(err)
	}
	total := len(uids)
	limit := f.Limit
	if limit <= 0 {
		limit = defaultListLimit
	}
	if limit > maxListLimit {
		limit = maxListLimit
	}
	reverseUIDs(uids)
	if len(uids) > limit {
		uids = uids[:limit]
	}
	if len(uids) == 0 {
		return []MessageSummary{}, total, nil
	}
	summaries, err := c.fetchSummariesLocked(ctx, f.Folder, uids)
	if err != nil {
		return nil, 0, err
	}
	return summaries, total, nil
}

// Append uploads a raw RFC 5322 message to the given folder with \Seen.
func (c *IMAPClient) Append(ctx context.Context, folder string, raw []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	cli, err := c.ensureLocked(ctx)
	if err != nil {
		return err
	}
	opts := &imap.AppendOptions{
		Time:  time.Now(),
		Flags: []imap.Flag{imap.FlagSeen},
	}
	cmd := cli.Append(folder, int64(len(raw)), opts)
	if _, err := cmd.Write(raw); err != nil {
		return c.markDirtyLocked(fmt.Errorf("append write: %w", err))
	}
	if err := cmd.Close(); err != nil {
		return c.markDirtyLocked(fmt.Errorf("append close: %w", err))
	}
	if _, err := cmd.Wait(); err != nil {
		return c.markDirtyLocked(fmt.Errorf("append wait: %w", err))
	}
	// After APPEND the selected mailbox view may be stale; if we appended into
	// it, force a re-select on next call.
	if folder == c.selected {
		c.selected = ""
	}
	return nil
}

// AppendReader is a convenience wrapper for callers holding an io.Reader.
func (c *IMAPClient) AppendReader(ctx context.Context, folder string, r *bytes.Reader) error {
	buf := make([]byte, r.Len())
	if _, err := r.Read(buf); err != nil {
		return err
	}
	return c.Append(ctx, folder, buf)
}
