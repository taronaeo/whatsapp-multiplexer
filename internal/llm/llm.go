// Package llm is a minimal chat client for Ollama and OpenAI-compatible servers.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// WamConfig says which server and model to use.
type WamConfig struct {
	Provider string // "ollama" or "openai"
	Endpoint string
	Model    string
	APIKey   string
	Client   *http.Client
}

// WamClient sends one-shot chat completions.
type WamClient struct{ cfg WamConfig }

// WamNew returns a client.
func WamNew(cfg WamConfig) (*WamClient, error) {
	if cfg.Endpoint == "" || cfg.Model == "" {
		return nil, errors.New("AI endpoint and model are required")
	}
	if cfg.Provider != "ollama" && cfg.Provider != "openai" {
		return nil, fmt.Errorf("unknown AI provider %q", cfg.Provider)
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{}
	}
	cfg.Endpoint = strings.TrimRight(cfg.Endpoint, "/")
	return &WamClient{cfg: cfg}, nil
}

var wamThinkRe = regexp.MustCompile(`(?s)<think>.*?</think>`)

// WamChat returns the model's answer. The caller's context bounds how long it
// may take.
func (c *WamClient) WamChat(ctx context.Context, system, user string) (string, error) {
	messages := []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": user}}
	url := c.cfg.Endpoint + "/v1/chat/completions"
	body := map[string]any{"model": c.cfg.Model, "messages": messages, "temperature": 0, "stream": false}
	if c.cfg.Provider == "ollama" {
		url = c.cfg.Endpoint + "/api/chat"
		body = map[string]any{"model": c.cfg.Model, "messages": messages, "stream": false, "options": map[string]any{"temperature": 0}}
	}
	buf, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	}
	resp, err := c.cfg.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode/100 != 2 {
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data[:min(len(data), 300)])))
	}
	var out struct {
		Message struct { // Ollama
			Content string `json:"content"`
		} `json:"message"`
		Choices []struct { // OpenAI-compatible
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", err
	}
	answer := out.Message.Content
	if len(out.Choices) > 0 {
		answer = out.Choices[0].Message.Content
	}
	answer = strings.TrimSpace(wamThinkRe.ReplaceAllString(answer, ""))
	if answer == "" {
		return "", errors.New("empty answer from the model")
	}
	return answer, nil
}
