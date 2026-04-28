package mailbox

import (
	"crypto/tls"
	"testing"
)

func TestResolveMaxVersion(t *testing.T) {
	tests := []struct {
		in      string
		want    uint16
		wantErr bool
	}{
		{"", 0, false},
		{"1.0", tls.VersionTLS10, false},
		{"1.1", tls.VersionTLS11, false},
		{"1.2", tls.VersionTLS12, false},
		{"1.3", tls.VersionTLS13, false},
		{" 1.2 ", tls.VersionTLS12, false},
		{"TLS1.2", 0, true},
		{"garbage", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := resolveMaxVersion(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Errorf("resolveMaxVersion(%q): want error, got nil", tt.in)
				}
				return
			}
			if err != nil {
				t.Errorf("resolveMaxVersion(%q): unexpected error %v", tt.in, err)
			}
			if got != tt.want {
				t.Errorf("resolveMaxVersion(%q) = %#x, want %#x", tt.in, got, tt.want)
			}
		})
	}
}

func TestResolveServerName(t *testing.T) {
	tests := []struct {
		name     string
		host     string
		override string
		want     string
	}{
		{"hostname no override", "mail.example.com", "", "mail.example.com"},
		{"ipv4 no override drops SNI", "151.248.112.119", "", ""},
		{"ipv6 no override drops SNI", "2001:db8::1", "", ""},
		{"override wins over hostname", "mail.example.com", "alias.example.com", "alias.example.com"},
		{"override wins over ip", "151.248.112.119", "mail.ncsemena.ru", "mail.ncsemena.ru"},
		{"empty host", "", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveServerName(tt.host, tt.override); got != tt.want {
				t.Errorf("resolveServerName(%q, %q) = %q, want %q", tt.host, tt.override, got, tt.want)
			}
		})
	}
}
