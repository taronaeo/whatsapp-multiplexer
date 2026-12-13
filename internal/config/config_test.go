package config

import (
	"strings"
	"testing"
)

const wamValid = `{
  "server": {"public_url": "https://wa.example.com"},
  "oidc": {"issuer": "https://accounts.google.com", "client_id": "id", "client_secret_env": "WAM_TEST_SECRET"},
  "authz": {"allowed_domains": ["example.com"], "admin_emails": ["admin@example.com"]}
}`

func TestWamParseConfigDefaultsAndEnv(t *testing.T) {
	t.Setenv("WAM_TEST_SECRET", "s3cret")
	cfg, err := WamParseConfig([]byte(wamValid))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OIDC.ClientSecret != "s3cret" {
		t.Errorf("secret not loaded from env")
	}
	if cfg.Server.Listen != ":8080" || cfg.Hooks.Workers != 4 || cfg.Moderation.FailMode != "open" {
		t.Errorf("defaults not applied: %+v", cfg)
	}
	if cfg.WhatsApp.DeviceName != "WhatsApp Multiplexer" || cfg.WhatsApp.Platform != "desktop" {
		t.Errorf("whatsapp defaults: %+v", cfg.WhatsApp)
	}
	if cfg.OIDC.ProviderName != "Google" {
		t.Errorf("provider name = %q", cfg.OIDC.ProviderName)
	}
	if !cfg.WamSecureCookies() {
		t.Errorf("https public_url should enable secure cookies")
	}
}

func TestWamParseConfigErrors(t *testing.T) {
	cases := map[string]string{
		"missing secret": wamValid,
		"unknown field":  `{"bogus": 1}`,
		"no admins":      strings.Replace(wamValid, `"admin_emails": ["admin@example.com"]`, `"admin_emails": []`, 1),
		"bad fail mode":  strings.Replace(wamValid, `"authz"`, `"moderation": {"fail_mode": "maybe"}, "authz"`, 1),
		"domain with at": strings.Replace(wamValid, `["example.com"]`, `["@example.com"]`, 1),
		"relative url":   strings.Replace(wamValid, `https://wa.example.com`, `/wa`, 1),
		"bad platform":   strings.Replace(wamValid, `"authz"`, `"whatsapp": {"platform": "android_phone"}, "authz"`, 1),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if name != "missing secret" {
				t.Setenv("WAM_TEST_SECRET", "x")
			}
			if _, err := WamParseConfig([]byte(raw)); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
