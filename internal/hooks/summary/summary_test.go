package summary

import (
	"archive/zip"
	"bytes"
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

type wamFiles struct {
	hooks.WamActions
	data []byte
}

func (f wamFiles) WamMedia(context.Context, string, string) ([]byte, string, string, error) {
	return f.data, "application/octet-stream", "quote.docx", nil
}

func TestWamSummaryHook(t *testing.T) {
	ctx := context.Background()
	var prompt string
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Messages []struct{ Content string } }
		_ = json.NewDecoder(r.Body).Decode(&req)
		prompt = req.Messages[len(req.Messages)-1].Content
		_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": "A quotation\nfor labour."}})
	}))
	defer ai.Close()

	var docx bytes.Buffer
	z := zip.NewWriter(&docx)
	f, _ := z.Create("word/document.xml")
	_, _ = f.Write([]byte(`<w:document xmlns:w="x"><w:p><w:t>Quotation</w:t></w:p><w:p><w:t>Labour $1,200</w:t></w:p></w:document>`))
	_ = z.Close()

	st, err := store.WamOpen(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.WamClose()
	msg := &core.WamMessage{ChatJID: "1@s.whatsapp.net", ID: "D", Kind: "document", Text: "quote.docx", Timestamp: time.Now()}
	if _, err := st.WamUpsertMessage(ctx, msg); err != nil {
		t.Fatal(err)
	}
	h, err := wamNewHook(config.WamSummary{Provider: "ollama", Endpoint: ai.URL, Model: "chat", TimeoutMS: 5000}, st)
	if err != nil {
		t.Fatal(err)
	}
	sink := make(wamSink, 4)
	d := hooks.WamNewDispatcher(wamFiles{data: docx.Bytes()}, wamNoAudit{}, sink, slog.New(slog.NewTextHandler(io.Discard, nil)), 1, 4, 5*time.Second)
	if err := d.WamRegisterHook(h); err != nil {
		t.Fatal(err)
	}
	d.WamDispatch(msg)
	d.WamClose()

	if !strings.HasSuffix(prompt, "Text:\nQuotation Labour $1,200") {
		t.Fatalf("prompt = %q", prompt)
	}
	if got, _ := st.WamGetMessage(ctx, msg.ChatJID, "D"); got.Summary != "A quotation for labour." || len(sink) != 1 {
		t.Fatalf("summary = %q, events = %d", got.Summary, len(sink))
	}
}
