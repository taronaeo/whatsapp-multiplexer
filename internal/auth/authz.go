package auth

import (
	"strings"

	"github.com/taronaeo/whatsapp-multiplexer/internal/config"
)

func wamNormEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// WamIsAdmin reports whether email is listed in authz.admin_emails.
func WamIsAdmin(cfg config.WamAuthz, email string) bool {
	email = wamNormEmail(email)
	if email == "" {
		return false
	}
	for _, e := range cfg.AdminEmails {
		if wamNormEmail(e) == email {
			return true
		}
	}
	return false
}

// WamIsListed reports whether email is named individually in config: in
// admin_emails or allowed_emails (not merely through allowed_domains).
func WamIsListed(cfg config.WamAuthz, email string) bool {
	email = wamNormEmail(email)
	if email == "" {
		return false
	}
	if WamIsAdmin(cfg, email) {
		return true
	}
	for _, e := range cfg.AllowedEmails {
		if wamNormEmail(e) == email {
			return true
		}
	}
	return false
}

// WamNormEmail lower-cases and trims an email address.
func WamNormEmail(email string) string { return wamNormEmail(email) }

// WamIsAllowed reports whether email may use the app: admins, exact allowed
// emails, or any address whose domain is in authz.allowed_domains.
func WamIsAllowed(cfg config.WamAuthz, email string) bool {
	email = wamNormEmail(email)
	at := strings.LastIndexByte(email, '@')
	if at <= 0 || at == len(email)-1 {
		return false
	}
	if WamIsAdmin(cfg, email) {
		return true
	}
	for _, e := range cfg.AllowedEmails {
		if wamNormEmail(e) == email {
			return true
		}
	}
	domain := email[at+1:]
	for _, d := range cfg.AllowedDomains {
		if strings.ToLower(strings.TrimSpace(d)) == domain {
			return true
		}
	}
	return false
}
