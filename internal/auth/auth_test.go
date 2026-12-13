package auth

import (
	"testing"

	"github.com/taronaeo/whatsapp-multiplexer/internal/config"
)

func TestWamAuthz(t *testing.T) {
	az := config.WamAuthz{
		AllowedDomains: []string{"Example.com"},
		AllowedEmails:  []string{"Contractor@gmail.com"},
		AdminEmails:    []string{"boss@other.org"},
	}
	cases := []struct {
		email          string
		allowed, admin bool
	}{
		{"alice@example.com", true, false},
		{"ALICE@EXAMPLE.COM", true, false},
		{"alice@sub.example.com", false, false},
		{"alice@example.com.evil.io", false, false},
		{"contractor@gmail.com", true, false},
		{"other@gmail.com", false, false},
		{"boss@other.org", true, true},
		{"", false, false},
		{"example.com", false, false},
		{"@example.com", false, false},
	}
	for _, c := range cases {
		if got := WamIsAllowed(az, c.email); got != c.allowed {
			t.Errorf("WamIsAllowed(%q) = %v, want %v", c.email, got, c.allowed)
		}
		if got := WamIsAdmin(az, c.email); got != c.admin {
			t.Errorf("WamIsAdmin(%q) = %v, want %v", c.email, got, c.admin)
		}
	}
}

func TestWamCheckClaims(t *testing.T) {
	cfg := &config.WamConfig{
		OIDC:  config.WamOIDC{HostedDomain: "example.com"},
		Authz: config.WamAuthz{AllowedDomains: []string{"example.com"}, AllowedEmails: []string{"x@gmail.com"}, AdminEmails: []string{"root@gmail.com"}},
	}
	cases := []struct {
		email      string
		verified   bool
		hd, want   string
		inSettings bool
	}{
		{"a@example.com", true, "example.com", "", false},
		{"a@example.com", false, "example.com", "email_not_verified", false},
		{"x@gmail.com", true, "", "", false},    // named in allowed_emails: exempt from hd
		{"root@gmail.com", true, "", "", false}, // admins are exempt from hd
		{"new@gmail.com", true, "", "", true},   // added in Settings: exempt from hd
		{"other@gmail.com", true, "", "hosted_domain_mismatch", false},
		{"a@evil.com", true, "example.com", "not_in_allowlist", false},
		{"", true, "example.com", "no_email_claim", false},
	}
	for _, c := range cases {
		if got := WamCheckClaims(cfg, c.email, c.verified, c.hd, c.inSettings); got != c.want {
			t.Errorf("WamCheckClaims(%q,%v,%q) = %q, want %q", c.email, c.verified, c.hd, got, c.want)
		}
	}
}

func TestWamTruthy(t *testing.T) {
	if !wamTruthy(true) || !wamTruthy("true") || !wamTruthy("TRUE") || wamTruthy("false") || wamTruthy(nil) {
		t.Fatal("wamTruthy wrong")
	}
}
