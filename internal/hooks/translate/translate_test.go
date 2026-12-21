package translate

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/config"
	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
	"github.com/taronaeo/whatsapp-multiplexer/internal/hooks"
	"github.com/taronaeo/whatsapp-multiplexer/internal/store"
)

type wamSink chan core.WamEvent

func (s wamSink) WamPublish(e core.WamEvent) { s <- e }

type wamNoAudit struct{}

func (wamNoAudit) WamWrite(context.Context, core.WamActor, string, string, any) error { return nil }

func TestWamTranslateHook(t *testing.T) {
	ctx := context.Background()
	var prompt string
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct{ Messages []struct{ Content string } }
		_ = json.Unmarshal(body, &req)
		prompt = req.Messages[len(req.Messages)-1].Content
		answer := "ENGLISH"
		if strings.Contains(prompt, "MESSAGE:\nSudah sampai") {
			answer = "I have arrived"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": answer}})
	}))
	defer ai.Close()

	st, err := store.WamOpen(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.WamClose()
	at := time.Now()
	add := func(id, text string) *core.WamMessage {
		at = at.Add(time.Second)
		m := &core.WamMessage{ChatJID: "1@s.whatsapp.net", ID: id, SenderJID: "1@s.whatsapp.net", SenderName: "Secret Name", Kind: "text", Text: text, Timestamp: at}
		if _, err := st.WamUpsertMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	add("A", "Where are you?")
	msg := add("B", "Sudah sampai")

	if _, err := wamNewHook(config.WamTranslation{Provider: "ollama", Endpoint: ai.URL, Model: "granite3-guardian:2b"}, st); err == nil {
		t.Fatal("a Guardian model should be refused")
	}
	h, err := wamNewHook(config.WamTranslation{Provider: "ollama", Endpoint: ai.URL, Model: "chat", TimeoutMS: 5000, ContextMessages: 10}, st)
	if err != nil {
		t.Fatal(err)
	}
	sink := make(wamSink, 4)
	d := hooks.WamNewDispatcher(nil, wamNoAudit{}, sink, slog.New(slog.NewTextHandler(io.Discard, nil)), 1, 4, 5*time.Second)
	if err := d.WamRegisterHook(h); err != nil {
		t.Fatal(err)
	}
	d.WamDispatch(msg)
	d.WamClose()

	if len(sink) != 1 {
		t.Fatalf("events = %d", len(sink))
	}
	if !strings.Contains(prompt, "Person 1: Where are you?") || strings.Contains(prompt, "Secret Name") {
		t.Fatalf("context = %q", prompt)
	}
	if got, _ := st.WamGetMessage(ctx, msg.ChatJID, "B"); got.Translation != "I have arrived" {
		t.Fatalf("translation = %q", got.Translation)
	}
	// An edit drops the old translation, and a stale one can't be saved over it.
	if err := st.WamMarkEdited(ctx, msg.ChatJID, "B", "Belum sampai", time.Now()); err != nil {
		t.Fatal(err)
	}
	if ok, _ := st.WamSetTranslation(ctx, msg.ChatJID, "B", "Sudah sampai", "I have arrived"); ok {
		t.Fatal("stale translation saved")
	}
	if got, _ := st.WamGetMessage(ctx, msg.ChatJID, "B"); got.Translation != "" {
		t.Fatalf("translation after edit = %q", got.Translation)
	}
}
