package moderation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var wamURLRe = regexp.MustCompile(`(?i)\b((?:https?://|www\.)[^\s<>"']+|[a-z0-9-]+(?:\.[a-z0-9-]+)*\.(?:com|net|org|io|co|me|ly|xyz|top|info|biz|ru|cn|tk|app|link|click|site|online|shop|live|gg|sg|my)(?:/[^\s<>"']*)?)`)

// WamExtractURLs finds links in free text (with or without a scheme).
func WamExtractURLs(text string) []string {
	matches := wamURLRe.FindAllString(text, -1)
	seen := map[string]bool{}
	var out []string
	for _, m := range matches {
		m = strings.TrimRight(m, ".,;:!?)]}")
		if !strings.Contains(strings.ToLower(m), "://") {
			m = "http://" + m
		}
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return out
}

// WamHost returns the lower-cased host of a URL, without "www.".
func WamHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

// wamDomainMatch reports whether host equals domain or is a subdomain of it.
func wamDomainMatch(host, domain string) bool {
	domain = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(domain)), "www.")
	return domain != "" && (host == domain || strings.HasSuffix(host, "."+domain))
}

// WamURLList is a local blocklist/allowlist checker that needs no network.
type WamURLList struct {
	Block []string
	Allow []string
}

func (l WamURLList) WamAssess(_ context.Context, _ string, urls []string) (WamVerdict, error) {
	for _, u := range urls {
		host := WamHost(u)
		if host == "" || l.wamAllowed(host) {
			continue
		}
		for _, d := range l.Block {
			if wamDomainMatch(host, d) {
				return WamVerdict{Risky: true, Category: "malicious_url", Score: 1, Reason: "blocklisted domain " + host, Source: "url_blocklist"}, nil
			}
		}
	}
	return WamVerdict{Source: "url_blocklist"}, nil
}

func (l WamURLList) wamAllowed(host string) bool {
	for _, d := range l.Allow {
		if wamDomainMatch(host, d) {
			return true
		}
	}
	return false
}

// WamSafeBrowsing checks URLs with the Google Safe Browsing v4 Lookup API.
type WamSafeBrowsing struct {
	APIKey   string
	Endpoint string // override for tests
	Allow    []string
	Client   *http.Client
	Timeout  time.Duration
}

func (s WamSafeBrowsing) WamAssess(ctx context.Context, _ string, urls []string) (WamVerdict, error) {
	var check []map[string]string
	for _, u := range urls {
		if host := WamHost(u); host != "" && !(WamURLList{Allow: s.Allow}).wamAllowed(host) {
			check = append(check, map[string]string{"url": u})
		}
	}
	if len(check) == 0 || s.APIKey == "" {
		return WamVerdict{Source: "safe_browsing"}, nil
	}
	endpoint := s.Endpoint
	if endpoint == "" {
		endpoint = "https://safebrowsing.googleapis.com/v4/threatMatches:find"
	}
	client := s.Client
	if client == nil {
		client = http.DefaultClient
	}
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	body, _ := json.Marshal(map[string]any{
		"client": map[string]string{"clientId": "whatsapp-multiplexer", "clientVersion": "1.0"},
		"threatInfo": map[string]any{
			"threatTypes":      []string{"MALWARE", "SOCIAL_ENGINEERING", "UNWANTED_SOFTWARE", "POTENTIALLY_HARMFUL_APPLICATION"},
			"platformTypes":    []string{"ANY_PLATFORM"},
			"threatEntryTypes": []string{"URL"},
			"threatEntries":    check,
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"?key="+url.QueryEscape(s.APIKey), bytes.NewReader(body))
	if err != nil {
		return WamVerdict{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return WamVerdict{}, fmt.Errorf("safe browsing: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		return WamVerdict{}, fmt.Errorf("safe browsing: HTTP %d", resp.StatusCode)
	}
	var out struct {
		Matches []struct {
			ThreatType string `json:"threatType"`
			Threat     struct {
				URL string `json:"url"`
			} `json:"threat"`
		} `json:"matches"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return WamVerdict{}, fmt.Errorf("safe browsing: %w", err)
	}
	if len(out.Matches) > 0 {
		m := out.Matches[0]
		return WamVerdict{Risky: true, Category: "malicious_url", Score: 1,
			Reason: strings.ToLower(m.ThreatType) + ": " + WamHost(m.Threat.URL), Source: "safe_browsing"}, nil
	}
	return WamVerdict{Source: "safe_browsing"}, nil
}
