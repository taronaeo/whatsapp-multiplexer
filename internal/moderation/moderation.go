// Package moderation assesses message text and links for risk. The model
// provider is pluggable behind WamModerator; the first implementations talk
// to IBM Granite Guardian served by Ollama or any OpenAI-compatible server (vLLM).
package moderation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

// WamVerdict is the outcome of an assessment.
type WamVerdict struct {
	Risky    bool    `json:"risky"`
	Category string  `json:"category,omitempty"` // e.g. "profanity", "malicious_url"
	Score    float64 `json:"score"`              // 0..1 confidence that the content is risky
	Reason   string  `json:"reason,omitempty"`
	Source   string  `json:"source,omitempty"` // which checker produced the verdict
}

// WamModerator assesses text (and the URLs found in it).
type WamModerator interface {
	WamAssess(ctx context.Context, text string, urls []string) (WamVerdict, error)
}

// WamGuardianConfig configures a Granite Guardian client.
type WamGuardianConfig struct {
	Provider  string // "ollama" or "openai"
	Endpoint  string // base URL, e.g. http://10.0.0.5:11434 or http://10.0.0.5:8000
	Model     string
	APIKey    string
	Risks     []string // e.g. harm, profanity, social_bias, violence, jailbreak
	Threshold float64
	Timeout   time.Duration
	Client    *http.Client
}

// wamGuardian asks Granite Guardian once per configured risk and returns the first risky verdict.
type wamGuardian struct {
	cfg WamGuardianConfig
}

// WamNewGuardian returns a WamModerator backed by Granite Guardian.
func WamNewGuardian(cfg WamGuardianConfig) (WamModerator, error) {
	if cfg.Endpoint == "" || cfg.Model == "" {
		return nil, errors.New("guardian endpoint and model are required")
	}
	if cfg.Provider != "ollama" && cfg.Provider != "openai" {
		return nil, fmt.Errorf("unknown guardian provider %q", cfg.Provider)
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{}
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 5 * time.Second
	}
	if cfg.Threshold <= 0 {
		cfg.Threshold = 0.5
	}
	cfg.Endpoint = strings.TrimRight(cfg.Endpoint, "/")
	return &wamGuardian{cfg: cfg}, nil
}

func (g *wamGuardian) WamAssess(ctx context.Context, text string, _ []string) (WamVerdict, error) {
	if strings.TrimSpace(text) == "" {
		return WamVerdict{Source: "guardian"}, nil
	}
	var best WamVerdict
	best.Source = "guardian"
	for _, risk := range g.cfg.Risks {
		score, err := g.wamAsk(ctx, risk, text)
		if err != nil {
			return WamVerdict{}, fmt.Errorf("guardian %s: %w", risk, err)
		}
		if score > best.Score {
			best.Score, best.Category = score, risk
		}
		if score >= g.cfg.Threshold {
			best.Risky = true
			best.Reason = "granite guardian flagged " + risk
			return best, nil
		}
	}
	return best, nil
}

// wamAsk returns the probability that text is risky for the given risk definition.
func (g *wamGuardian) wamAsk(ctx context.Context, risk, text string) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, g.cfg.Timeout)
	defer cancel()
	switch g.cfg.Provider {
	case "ollama":
		return g.wamAskOllama(ctx, risk, text)
	default:
		return g.wamAskOpenAI(ctx, risk, text)
	}
}

func (g *wamGuardian) wamPost(ctx context.Context, url string, body any, out any) error {
	buf, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if g.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+g.cfg.APIKey)
	}
	resp, err := g.cfg.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data[:min(len(data), 300)])))
	}
	return json.Unmarshal(data, out)
}

// wamAskOllama uses Ollama's chat API. The granite3-guardian Ollama models take
// the risk name as the system prompt and answer "Yes" or "No".
func (g *wamGuardian) wamAskOllama(ctx context.Context, risk, text string) (float64, error) {
	var out struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	err := g.wamPost(ctx, g.cfg.Endpoint+"/api/chat", map[string]any{
		"model":  g.cfg.Model,
		"stream": false,
		"messages": []map[string]string{
			{"role": "system", "content": risk},
			{"role": "user", "content": text},
		},
		"options": map[string]any{"temperature": 0},
	}, &out)
	if err != nil {
		return 0, err
	}
	return wamYesNo(out.Message.Content)
}

// wamAskOpenAI uses an OpenAI-compatible chat completions API (e.g. vLLM). The
// risk is passed through the Granite Guardian chat template's guardian_config,
// and token logprobs give a calibrated score when the server returns them.
func (g *wamGuardian) wamAskOpenAI(ctx context.Context, risk, text string) (float64, error) {
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			Logprobs *struct {
				Content []struct {
					TopLogprobs []struct {
						Token   string  `json:"token"`
						Logprob float64 `json:"logprob"`
					} `json:"top_logprobs"`
				} `json:"content"`
			} `json:"logprobs"`
		} `json:"choices"`
	}
	err := g.wamPost(ctx, g.cfg.Endpoint+"/v1/chat/completions", map[string]any{
		"model":                g.cfg.Model,
		"temperature":          0,
		"max_tokens":           20,
		"logprobs":             true,
		"top_logprobs":         5,
		"messages":             []map[string]string{{"role": "user", "content": text}},
		"chat_template_kwargs": map[string]any{"guardian_config": map[string]string{"risk_name": risk}},
	}, &out)
	if err != nil {
		return 0, err
	}
	if len(out.Choices) == 0 {
		return 0, errors.New("no choices in response")
	}
	ch := out.Choices[0]
	if ch.Logprobs != nil {
		var pYes, pNo float64
		for _, tok := range ch.Logprobs.Content {
			for _, tl := range tok.TopLogprobs {
				switch strings.ToLower(strings.TrimSpace(tl.Token)) {
				case "yes":
					pYes += math.Exp(tl.Logprob)
				case "no":
					pNo += math.Exp(tl.Logprob)
				}
			}
			if pYes+pNo > 0 {
				return pYes / (pYes + pNo), nil
			}
		}
	}
	return wamYesNo(ch.Message.Content)
}

// wamYesNo parses a Guardian answer. Some versions wrap it, e.g. "<score> yes </score>".
func wamYesNo(content string) (float64, error) {
	c := strings.ToLower(content)
	c = strings.NewReplacer("<score>", " ", "</score>", " ").Replace(c)
	c = strings.TrimSpace(c)
	switch {
	case strings.HasPrefix(c, "yes"):
		return 1, nil
	case strings.HasPrefix(c, "no"):
		return 0, nil
	}
	return 0, fmt.Errorf("unexpected guardian answer %q", wamTrunc(content, 80))
}

func wamTrunc(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// WamChain runs moderators in order and returns the first risky verdict.
// Errors are collected; a later moderator still runs if an earlier one fails.
type WamChain []WamModerator

func (c WamChain) WamAssess(ctx context.Context, text string, urls []string) (WamVerdict, error) {
	var errs []error
	var best WamVerdict
	for _, m := range c {
		v, err := m.WamAssess(ctx, text, urls)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if v.Risky {
			return v, nil
		}
		if v.Score > best.Score {
			best = v
		}
	}
	return best, errors.Join(errs...)
}
