package mailbox

import (
	"context"
	"strings"
	"testing"
)

type fakeLister struct {
	folders []Folder
	err     error
}

func (f *fakeLister) ListFolders(ctx context.Context) ([]Folder, error) {
	return f.folders, f.err
}

func TestResolveSentFolder_OverrideWins(t *testing.T) {
	fl := &fakeLister{folders: []Folder{
		{Name: "INBOX"},
		{Name: "MyCustomSent"},
		{Name: "Sent", SpecialUse: []string{`\Sent`}},
	}}
	got, err := ResolveSentFolder(context.Background(), fl, "MyCustomSent")
	if err != nil {
		t.Fatal(err)
	}
	if got != "MyCustomSent" {
		t.Errorf("override should win; got %q", got)
	}
}

func TestResolveSentFolder_OverrideMissingErrors(t *testing.T) {
	fl := &fakeLister{folders: []Folder{{Name: "INBOX"}}}
	_, err := ResolveSentFolder(context.Background(), fl, "DoesNotExist")
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("expected not-found error, got %v", err)
	}
}

func TestResolveSentFolder_SpecialUse(t *testing.T) {
	fl := &fakeLister{folders: []Folder{
		{Name: "INBOX"},
		{Name: "Custom Sent Mail", SpecialUse: []string{`\Sent`}},
	}}
	got, err := ResolveSentFolder(context.Background(), fl, "")
	if err != nil {
		t.Fatal(err)
	}
	if got != "Custom Sent Mail" {
		t.Errorf("special-use should be matched; got %q", got)
	}
}

func TestResolveSentFolder_FallbackNames(t *testing.T) {
	fl := &fakeLister{folders: []Folder{
		{Name: "INBOX"},
		{Name: "Sent Items"},
	}}
	got, err := ResolveSentFolder(context.Background(), fl, "")
	if err != nil {
		t.Fatal(err)
	}
	if got != "Sent Items" {
		t.Errorf("fallback name; got %q", got)
	}
}

func TestResolveSentFolder_GmailFallback(t *testing.T) {
	fl := &fakeLister{folders: []Folder{
		{Name: "INBOX"},
		{Name: "[Gmail]/Sent Mail"},
	}}
	got, err := ResolveSentFolder(context.Background(), fl, "")
	if err != nil {
		t.Fatal(err)
	}
	if got != "[Gmail]/Sent Mail" {
		t.Errorf("gmail fallback; got %q", got)
	}
}

func TestResolveSentFolder_NoneFound(t *testing.T) {
	fl := &fakeLister{folders: []Folder{{Name: "INBOX"}, {Name: "Drafts"}}}
	_, err := ResolveSentFolder(context.Background(), fl, "")
	if err == nil || !strings.Contains(err.Error(), "no Sent folder") {
		t.Errorf("expected not-found error, got %v", err)
	}
}
