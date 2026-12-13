package moderation

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestWamExtractURLs(t *testing.T) {
	got := WamExtractURLs("see https://Evil.xyz/login?a=1, also www.foo.com and bit.ly/abc. not a url: hello.world")
	want := []string{"https://Evil.xyz/login?a=1", "http://www.foo.com", "http://bit.ly/abc"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if WamHost("http://www.Foo.com/x") != "foo.com" {
		t.Fatal("WamHost")
	}
}

func TestWamURLList(t *testing.T) {
	l := WamURLList{Block: []string{"evil.xyz"}, Allow: []string{"good.evil.xyz"}}
	ctx := context.Background()
	if v, _ := l.WamAssess(ctx, "", []string{"http://login.evil.xyz/a"}); !v.Risky {
		t.Fatal("subdomain of blocked domain should be risky")
	}
	if v, _ := l.WamAssess(ctx, "", []string{"http://good.evil.xyz/a"}); v.Risky {
		t.Fatal("allowlisted host should pass")
	}
	if v, _ := l.WamAssess(ctx, "", []string{"http://notevil.xyz"}); v.Risky {
		t.Fatal("suffix without dot must not match")
	}
}

func TestWamGuardianOllama(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Role, Content string }
		}
		json.NewDecoder(r.Body).Decode(&body)
		risk := body.Messages[0].Content
		seen = append(seen, risk)
		answer := "No"
		if risk == "profanity" && body.Messages[1].Content == "you idiot" {
			answer = "Yes"
		}
		json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": answer}})
	}))
	defer srv.Close()
	g, err := WamNewGuardian(WamGuardianConfig{Provider: "ollama", Endpoint: srv.URL, Model: "m", Risks: []string{"harm", "profanity"}})
	if err != nil {
		t.Fatal(err)
	}
	v, err := g.WamAssess(context.Background(), "you idiot", nil)
	if err != nil || !v.Risky || v.Category != "profanity" {
		t.Fatalf("verdict %+v err %v", v, err)
	}
	if !reflect.DeepEqual(seen, []string{"harm", "profanity"}) {
		t.Fatalf("risks asked: %v", seen)
	}
	v, _ = g.WamAssess(context.Background(), "hello friend", nil)
	if v.Risky {
		t.Fatal("clean text flagged")
	}
}

func TestWamGuardianOpenAILogprobs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		kw := body["chat_template_kwargs"].(map[string]any)["guardian_config"].(map[string]any)
		if kw["risk_name"] != "harm" {
			t.Errorf("risk_name = %v", kw["risk_name"])
		}
		// P(yes)=0.7, P(no)=0.3
		w.Write([]byte(`{"choices":[{"message":{"content":"Yes"},"logprobs":{"content":[{"top_logprobs":[
			{"token":"Yes","logprob":-0.35667494},{"token":"No","logprob":-1.2039728}]}]}}]}`))
	}))
	defer srv.Close()
	g, _ := WamNewGuardian(WamGuardianConfig{Provider: "openai", Endpoint: srv.URL, Model: "m", Risks: []string{"harm"}, Threshold: 0.8})
	v, err := g.WamAssess(context.Background(), "x", nil)
	if err != nil {
		t.Fatal(err)
	}
	if v.Risky || v.Score < 0.69 || v.Score > 0.71 {
		t.Fatalf("score below threshold should not be risky: %+v", v)
	}
}

func TestWamGuardianErrorAndChain(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "down", 503) }))
	defer srv.Close()
	g, _ := WamNewGuardian(WamGuardianConfig{Provider: "ollama", Endpoint: srv.URL, Model: "m", Risks: []string{"harm"}})
	if _, err := g.WamAssess(context.Background(), "x", nil); err == nil {
		t.Fatal("expected error")
	}
	// Chain: blocklist hit wins even though guardian is down.
	chain := WamChain{g, WamURLList{Block: []string{"evil.xyz"}}}
	v, err := chain.WamAssess(context.Background(), "x", []string{"http://evil.xyz"})
	if err != nil || !v.Risky {
		t.Fatalf("chain: %+v %v", v, err)
	}
	v, err = chain.WamAssess(context.Background(), "x", nil)
	if err == nil || v.Risky {
		t.Fatalf("chain should surface error when nothing risky: %+v %v", v, err)
	}
}

func TestWamSafeBrowsing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "k" {
			t.Error("api key not sent")
		}
		w.Write([]byte(`{"matches":[{"threatType":"SOCIAL_ENGINEERING","threat":{"url":"http://phish.example/x"}}]}`))
	}))
	defer srv.Close()
	sb := WamSafeBrowsing{APIKey: "k", Endpoint: srv.URL}
	v, err := sb.WamAssess(context.Background(), "", []string{"http://phish.example/x"})
	if err != nil || !v.Risky || v.Category != "malicious_url" {
		t.Fatalf("%+v %v", v, err)
	}
}
