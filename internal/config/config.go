// Package config loads and validates config.json.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
)

type WamConfig struct {
	Org         WamOrg         `json:"org"`
	Server      WamServer      `json:"server"`
	OIDC        WamOIDC        `json:"oidc"`
	Authz       WamAuthz       `json:"authz"`
	Moderation  WamModeration  `json:"moderation"`
	Translation WamTranslation `json:"translation"`
	Summary     WamSummary     `json:"summary"`
	Hooks       WamHooks       `json:"hooks"`
	WhatsApp    WamWhatsApp    `json:"whatsapp"`
	Drive       WamDrive       `json:"google_drive"`
}

// WamDrive turns on "Google Drive" in the attach menu (Google Picker). It needs a
// browser API key and the Google Cloud project number, with the Picker and Drive
// APIs enabled, and signs in with the same OAuth client as login (Google only).
type WamDrive struct {
	APIKey string `json:"api_key"` // browser key, restricted to this site's URL
	AppID  string `json:"app_id"`  // Google Cloud project number
}

// WamDriveOn reports whether the Google Drive picker can be offered.
func (c *WamConfig) WamDriveOn() bool {
	return c.Drive.APIKey != "" && c.Drive.AppID != "" && strings.Contains(c.OIDC.Issuer, "accounts.google.com")
}

// WamWhatsApp controls how the linked device appears in the phone's
// "Linked devices" list. It is sent only when linking, so changes need an
// unlink and relink.
type WamWhatsApp struct {
	DeviceName string `json:"device_name"` // e.g. "Samsung"; defaults to org.name
	Platform   string `json:"platform"`    // see WamDevicePlatforms; defaults to "desktop"
}

// WamDevicePlatforms are the device types WhatsApp accepts for a linked device.
var WamDevicePlatforms = []string{"desktop", "chrome", "firefox", "safari", "edge", "ipad", "android_tablet"}

type WamOrg struct {
	Name    string `json:"name"`
	LogoURL string `json:"logo_url"`
	// IconURL is the app icon (home screen, browser tab): a square-ish PNG or
	// JPEG, as an http(s) URL or a file path. Empty keeps the built-in icon.
	IconURL string `json:"icon_url"`
}

type WamServer struct {
	Listen          string `json:"listen"`
	PublicURL       string `json:"public_url"`
	DBPath          string `json:"db_path"`
	SessionTTLHours int    `json:"session_ttl_hours"`
	LogLevel        string `json:"log_level"`
}

type WamOIDC struct {
	Issuer          string   `json:"issuer"`
	ClientID        string   `json:"client_id"`
	ClientSecret    string   `json:"client_secret"`
	ClientSecretEnv string   `json:"client_secret_env"`
	Scopes          []string `json:"scopes"`
	// HostedDomain, when set, requires the Google "hd" claim to equal this value
	// and is also sent as the hd= hint on the authorize URL.
	HostedDomain string `json:"hosted_domain"`
	// ProviderName is shown on the login button ("Sign in with ...").
	ProviderName string `json:"provider_name"`
}

type WamAuthz struct {
	AllowedDomains []string `json:"allowed_domains"`
	AllowedEmails  []string `json:"allowed_emails"`
	AdminEmails    []string `json:"admin_emails"`
}

// WamTranslation configures the translate hook. Provider, endpoint and API key
// default to the moderation ones (the same AI server); the model must be a chat
// model, not a Guardian classifier.
type WamTranslation struct {
	Provider        string `json:"provider"`
	Endpoint        string `json:"endpoint"`
	Model           string `json:"model"`
	APIKeyEnv       string `json:"api_key_env"`
	TimeoutMS       int    `json:"timeout_ms"`
	ContextMessages int    `json:"context_messages"`
}

// WamSummary configures the document summary hook. Anything unset is taken from
// translation, which in turn defaults to the moderation AI server.
type WamSummary struct {
	Provider  string `json:"provider"`
	Endpoint  string `json:"endpoint"`
	Model     string `json:"model"`
	APIKeyEnv string `json:"api_key_env"`
	TimeoutMS int    `json:"timeout_ms"`
}

type WamModeration struct {
	Enabled            bool     `json:"enabled"`
	Scope              string   `json:"scope"`    // "selected" (default: only chats switched on), "groups" or "all"
	Provider           string   `json:"provider"` // "ollama" or "openai"
	Endpoint           string   `json:"endpoint"`
	Model              string   `json:"model"`
	APIKeyEnv          string   `json:"api_key_env"`
	Risks              []string `json:"risks"`
	Threshold          float64  `json:"threshold"`
	TimeoutMS          int      `json:"timeout_ms"`
	FailMode           string   `json:"fail_mode"` // "open" (default) or "closed"
	Action             string   `json:"action"`    // "revoke" (default) or "flag"
	NoticeText         string   `json:"notice_text"`
	URLBlocklist       []string `json:"url_blocklist"`
	URLAllowlist       []string `json:"url_allowlist"`
	SafeBrowsingKeyEnv string   `json:"safe_browsing_api_key_env"`
}

type WamHooks struct {
	Workers   int `json:"workers"`
	TimeoutMS int `json:"timeout_ms"`
	QueueSize int `json:"queue_size"`
}

// WamLoadConfig reads, defaults and validates the config file at path.
func WamLoadConfig(path string) (*WamConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	return WamParseConfig(raw)
}

// WamParseConfig parses config JSON, applies defaults and env overrides, then validates.
func WamParseConfig(raw []byte) (*WamConfig, error) {
	var cfg WamConfig
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	cfg.wamApplyDefaults()
	cfg.wamApplyEnv()
	if err := cfg.WamValidate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *WamConfig) wamApplyDefaults() {
	if c.Org.Name == "" {
		c.Org.Name = "WhatsApp Multiplexer"
	}
	if c.Server.Listen == "" {
		c.Server.Listen = ":8080"
	}
	if c.Server.DBPath == "" {
		c.Server.DBPath = "data/app.db"
	}
	if c.Server.SessionTTLHours <= 0 {
		c.Server.SessionTTLHours = 12
	}
	if c.Server.LogLevel == "" {
		c.Server.LogLevel = "info"
	}
	if len(c.OIDC.Scopes) == 0 {
		c.OIDC.Scopes = []string{"openid", "email", "profile"}
	}
	if c.OIDC.ProviderName == "" {
		if strings.Contains(c.OIDC.Issuer, "accounts.google.com") {
			c.OIDC.ProviderName = "Google"
		} else {
			c.OIDC.ProviderName = c.Org.Name
		}
	}
	m := &c.Moderation
	if m.Scope == "" {
		m.Scope = "selected"
	}
	if m.Provider == "" {
		m.Provider = "ollama"
	}
	if len(m.Risks) == 0 {
		m.Risks = []string{"harm", "profanity"}
	}
	if m.Threshold <= 0 {
		m.Threshold = 0.5
	}
	if m.TimeoutMS <= 0 {
		m.TimeoutMS = 5000
	}
	if m.FailMode == "" {
		m.FailMode = "open"
	}
	if m.Action == "" {
		m.Action = "revoke"
	}
	if c.Hooks.Workers <= 0 {
		c.Hooks.Workers = 4
	}
	tr := &c.Translation
	if tr.Endpoint == "" {
		tr.Endpoint, tr.Provider, tr.APIKeyEnv = c.Moderation.Endpoint, c.Moderation.Provider, c.Moderation.APIKeyEnv
	}
	if tr.Provider == "" {
		tr.Provider = "ollama"
	}
	if tr.TimeoutMS <= 0 {
		tr.TimeoutMS = 14000
	}
	if tr.ContextMessages <= 0 {
		tr.ContextMessages = 10
	}
	sm := &c.Summary
	if sm.Endpoint == "" {
		sm.Endpoint, sm.Provider, sm.APIKeyEnv = tr.Endpoint, tr.Provider, tr.APIKeyEnv
	}
	if sm.Provider == "" {
		sm.Provider = "ollama"
	}
	if sm.Model == "" {
		sm.Model = tr.Model
	}
	if sm.TimeoutMS <= 0 {
		sm.TimeoutMS = 14000
	}
	if c.Hooks.TimeoutMS <= 0 {
		c.Hooks.TimeoutMS = 15000
	}
	if c.Hooks.QueueSize <= 0 {
		c.Hooks.QueueSize = 256
	}
	if c.WhatsApp.DeviceName == "" {
		c.WhatsApp.DeviceName = c.Org.Name
	}
	if c.WhatsApp.Platform == "" {
		c.WhatsApp.Platform = "desktop"
	}
}

// wamApplyEnv lets secrets and deployment-specific values come from the environment.
func (c *WamConfig) wamApplyEnv() {
	if c.OIDC.ClientSecretEnv != "" {
		if v := os.Getenv(c.OIDC.ClientSecretEnv); v != "" {
			c.OIDC.ClientSecret = v
		}
	}
	if v := os.Getenv("WAM_PUBLIC_URL"); v != "" {
		c.Server.PublicURL = v
	}
	if v := os.Getenv("WAM_LISTEN"); v != "" {
		c.Server.Listen = v
	}
	if v := os.Getenv("WAM_DB_PATH"); v != "" {
		c.Server.DBPath = v
	}
}

// WamValidate checks required fields and enum values.
func (c *WamConfig) WamValidate() error {
	var errs []error
	if c.Server.PublicURL == "" {
		errs = append(errs, errors.New("server.public_url is required"))
	} else if u, err := url.Parse(c.Server.PublicURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, errors.New("server.public_url must be an absolute http(s) URL"))
	}
	if c.OIDC.Issuer == "" {
		errs = append(errs, errors.New("oidc.issuer is required"))
	}
	if c.OIDC.ClientID == "" {
		errs = append(errs, errors.New("oidc.client_id is required"))
	}
	if c.OIDC.ClientSecret == "" {
		errs = append(errs, errors.New("oidc client secret is required (oidc.client_secret or env named by oidc.client_secret_env)"))
	}
	if !wamContains(c.OIDC.Scopes, "openid") {
		errs = append(errs, errors.New("oidc.scopes must include openid"))
	}
	if len(c.Authz.AdminEmails) == 0 {
		errs = append(errs, errors.New("authz.admin_emails needs at least one email (admins pair the WhatsApp account)"))
	}
	for _, d := range c.Authz.AllowedDomains {
		if strings.Contains(d, "@") {
			errs = append(errs, fmt.Errorf("authz.allowed_domains entry %q must be a bare domain", d))
		}
	}
	m := c.Moderation
	if m.Scope != "selected" && m.Scope != "groups" && m.Scope != "all" {
		errs = append(errs, errors.New(`moderation.scope must be "selected", "groups" or "all"`))
	}
	if m.FailMode != "open" && m.FailMode != "closed" {
		errs = append(errs, errors.New(`moderation.fail_mode must be "open" or "closed"`))
	}
	if m.Action != "revoke" && m.Action != "flag" {
		errs = append(errs, errors.New(`moderation.action must be "revoke" or "flag"`))
	}
	if m.Enabled && m.Endpoint != "" {
		if m.Provider != "ollama" && m.Provider != "openai" {
			errs = append(errs, errors.New(`moderation.provider must be "ollama" or "openai"`))
		}
		if m.Model == "" {
			errs = append(errs, errors.New("moderation.model is required when moderation.endpoint is set"))
		}
	}
	if !slices.Contains(WamDevicePlatforms, c.WhatsApp.Platform) {
		errs = append(errs, fmt.Errorf("whatsapp.platform must be one of %s", strings.Join(WamDevicePlatforms, ", ")))
	}
	if len(c.WhatsApp.DeviceName) > 50 {
		errs = append(errs, errors.New("whatsapp.device_name must be at most 50 characters"))
	}
	return errors.Join(errs...)
}

// WamSecureCookies reports whether cookies should carry the Secure flag.
func (c *WamConfig) WamSecureCookies() bool {
	return strings.HasPrefix(c.Server.PublicURL, "https://")
}

func wamContains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// WamDefaultFor is whether a chat is moderated when nobody has switched it on or off.
func (m WamModeration) WamDefaultFor(isGroup bool) bool {
	switch m.Scope {
	case "all":
		return true
	case "groups":
		return isGroup
	}
	return false
}
