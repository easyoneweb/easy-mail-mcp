package mailbox

import (
	"crypto/tls"
	"fmt"
	"net"
	"strings"
)

// resolveServerName picks the value to put in tls.Config.ServerName.
//
// Precedence: explicit override → empty when host is an IP literal → host.
//
// RFC 6066 forbids IP literals in SNI; some servers (especially virtual-hosted
// behind a reverse proxy) terminate the connection mid-LOGIN when SNI is an
// IP. Returning "" disables SNI for that case.
func resolveServerName(host, override string) string {
	if override != "" {
		return override
	}
	if net.ParseIP(host) != nil {
		return ""
	}
	return host
}

// resolveMaxVersion maps a config string ("", "1.0", "1.1", "1.2", "1.3") to a
// tls.Version constant. Empty means "use Go's default" (caller should leave
// MaxVersion at zero). Some older corporate mail servers return a TLS 1.3
// handshake-failure alert instead of cleanly negotiating down — pinning to 1.2
// is the workaround.
func resolveMaxVersion(s string) (uint16, error) {
	switch strings.TrimSpace(s) {
	case "":
		return 0, nil
	case "1.0":
		return tls.VersionTLS10, nil
	case "1.1":
		return tls.VersionTLS11, nil
	case "1.2":
		return tls.VersionTLS12, nil
	case "1.3":
		return tls.VersionTLS13, nil
	default:
		return 0, fmt.Errorf("unsupported tls_max_version %q (want one of: 1.0, 1.1, 1.2, 1.3)", s)
	}
}
