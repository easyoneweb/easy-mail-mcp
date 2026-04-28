package mailbox

import (
	"context"
	"fmt"
	"strings"
)

// folderLister is the minimal interface ResolveSentFolder needs from an IMAP
// client. The real IMAPClient satisfies it; tests pass a fake.
type folderLister interface {
	ListFolders(ctx context.Context) ([]Folder, error)
}

var sentFolderFallbacks = []string{
	"Sent",
	"Sent Items",
	"Sent Messages",
	"[Gmail]/Sent Mail",
	"INBOX.Sent",
}

// ResolveSentFolder returns the IMAP folder name to APPEND outgoing messages
// to. Resolution order: explicit override → SPECIAL-USE \Sent → common
// fallback names. Returns an error if none match — silent loss of Sent
// copies is worse than a loud failure.
func ResolveSentFolder(ctx context.Context, c folderLister, override string) (string, error) {
	folders, err := c.ListFolders(ctx)
	if err != nil {
		return "", fmt.Errorf("listing folders: %w", err)
	}

	byName := make(map[string]Folder, len(folders))
	for _, f := range folders {
		byName[strings.ToLower(f.Name)] = f
	}

	if override != "" {
		if _, ok := byName[strings.ToLower(override)]; ok {
			return override, nil
		}
		return "", fmt.Errorf("configured sent_folder %q not found on server", override)
	}

	for _, f := range folders {
		for _, su := range f.SpecialUse {
			if strings.EqualFold(su, `\Sent`) {
				return f.Name, nil
			}
		}
	}

	for _, name := range sentFolderFallbacks {
		if f, ok := byName[strings.ToLower(name)]; ok {
			return f.Name, nil
		}
	}

	return "", fmt.Errorf("no Sent folder found (checked SPECIAL-USE and fallbacks %v)", sentFolderFallbacks)
}
