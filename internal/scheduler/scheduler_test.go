package scheduler

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
	"github.com/taronaeo/whatsapp-multiplexer/internal/store"
	"github.com/taronaeo/whatsapp-multiplexer/internal/wa"
)

type wamFakeSender struct {
	state string
	fail  error
	sent  []string
	actor core.WamActor
}

func (f *wamFakeSender) WamSendText(_ context.Context, a core.WamActor, chat, text, q string) (*core.WamMessage, error) {
	if f.fail != nil {
		return nil, f.fail
	}
	f.actor = a
	f.sent = append(f.sent, "text:"+text)
	return &core.WamMessage{ID: "T1"}, nil
}
func (f *wamFakeSender) WamSendMedia(_ context.Context, a core.WamActor, chat, caption, q string, att core.WamAttachment) (*core.WamMessage, error) {
	f.sent = append(f.sent, "file:"+att.Name+":"+string(att.Data))
	return &core.WamMessage{ID: "F1"}, nil
}
func (f *wamFakeSender) WamStatus() wa.WamStatus { return wa.WamStatus{State: f.state} }

type wamNopAudit struct{ actions []string }

func (a *wamNopAudit) WamWrite(_ context.Context, _ core.WamActor, action, _ string, _ any) error {
	a.actions = append(a.actions, action)
	return nil
}

func TestWamScheduler(t *testing.T) {
	ctx := context.Background()
	st, _ := store.WamOpen(ctx, ":memory:")
	defer st.WamClose()
	now := time.Now()
	add := func(text string, at time.Time, att *core.WamAttachment) int64 {
		sc, err := st.WamAddScheduled(ctx, &core.WamScheduled{ChatJID: "1@g.us", Text: text, SendAt: at, CreatedBy: "a@x.com", CreatedSub: "s"}, att)
		if err != nil {
			t.Fatal(err)
		}
		return sc.ID
	}
	due := add("hello", now.Add(-time.Second), nil)
	withFile := add("pic", now.Add(-time.Second), &core.WamAttachment{Name: "a.jpg", Mime: "image/jpeg", Data: []byte("JPEG")})
	later := add("later", now.Add(time.Hour), nil)

	snd := &wamFakeSender{state: wa.WamStateDisconnected}
	aud := &wamNopAudit{}
	var events []core.WamEvent
	s := &WamScheduler{Store: st, Sender: snd, Auditor: aud, Sink: core.WamEventSinkFunc(func(e core.WamEvent) { events = append(events, e) }),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}

	s.WamTick(ctx, now)
	if len(snd.sent) != 0 {
		t.Fatal("must wait while WhatsApp is disconnected")
	}
	snd.state = wa.WamStateConnected
	s.WamTick(ctx, now)
	if len(snd.sent) != 2 || snd.sent[0] != "text:hello" || snd.sent[1] != "file:a.jpg:JPEG" || snd.actor.Email != "a@x.com" {
		t.Fatalf("sent = %v actor = %v", snd.sent, snd.actor)
	}
	for _, id := range []int64{due, withFile} {
		if sc, _ := st.WamGetScheduled(ctx, id); sc.Status != "sent" || sc.SentMsgID == "" {
			t.Fatalf("scheduled %d = %+v", id, sc)
		}
	}
	if sc, _ := st.WamGetScheduled(ctx, later); sc.Status != "pending" {
		t.Fatalf("future message = %s", sc.Status)
	}
	s.WamTick(ctx, now)
	if len(snd.sent) != 2 {
		t.Fatal("a message must be sent once")
	}

	// A failure is recorded and staff are alerted.
	failing := add("oops", now.Add(-time.Second), nil)
	snd.fail = errors.New("chat not found")
	s.WamTick(ctx, now)
	if sc, _ := st.WamGetScheduled(ctx, failing); sc.Status != "failed" || sc.Error != "chat not found" {
		t.Fatalf("failed = %+v", sc)
	}
	alerted := false
	for _, e := range events {
		alerted = alerted || e.Type == core.WamEvtAlert
	}
	if !alerted {
		t.Fatal("a failed scheduled message must alert staff")
	}

	// Disconnected mid-send: back in the queue, not failed.
	requeue := add("retry", now.Add(-time.Second), nil)
	snd.fail = wa.WamErrNotConnected
	s.WamTick(ctx, now)
	if sc, _ := st.WamGetScheduled(ctx, requeue); sc.Status != "pending" {
		t.Fatalf("requeue = %s", sc.Status)
	}
}

func TestWamReactionsStore(t *testing.T) {
	ctx := context.Background()
	st, _ := store.WamOpen(ctx, ":memory:")
	defer st.WamClose()
	t0 := time.Now()
	_ = st.WamSetReaction(ctx, "c", "m1", "a", "👍", t0)
	_ = st.WamSetReaction(ctx, "c", "m1", "a", "😂", t0.Add(-time.Minute)) // older: ignored
	_ = st.WamSetReaction(ctx, "c", "m1", "b", "❤️", t0)
	rs, _ := st.WamReactionsFor(ctx, "c", []string{"m1"})
	if len(rs) != 2 || rs[0].Emoji == "😂" {
		t.Fatalf("reactions = %+v", rs)
	}
	_ = st.WamSetReaction(ctx, "c", "m1", "a", "", t0.Add(time.Second))
	if rs, _ := st.WamReactionsFor(ctx, "c", []string{"m1"}); len(rs) != 1 {
		t.Fatalf("after removal = %+v", rs)
	}
}

func TestWamPollStore(t *testing.T) {
	ctx := context.Background()
	st, _ := store.WamOpen(ctx, ":memory:")
	defer st.WamClose()
	_ = st.WamPutPoll(ctx, "c", "p", store.WamPollDef{Options: []string{"A", "B"}, Selectable: 1, WAChat: "c", WASender: "s"})
	def, err := st.WamGetPoll(ctx, "c", "p")
	if err != nil || len(def.Options) != 2 || def.WASender != "s" {
		t.Fatalf("def = %+v %v", def, err)
	}
	t0 := time.Now()
	_ = st.WamSetPollVote(ctx, "c", "p", "v1", []string{"A"}, t0)
	_ = st.WamSetPollVote(ctx, "c", "p", "v1", []string{"B"}, t0.Add(-time.Minute)) // stale
	_ = st.WamSetPollVote(ctx, "c", "p", "v2", nil, t0)
	votes, _ := st.WamPollVotes(ctx, "c", "p")
	by := map[string][]string{}
	for _, v := range votes {
		by[v.VoterJID] = v.Options
	}
	if len(votes) != 2 || len(by["v1"]) != 1 || by["v1"][0] != "A" || len(by["v2"]) != 0 {
		t.Fatalf("votes = %+v", votes)
	}
}

func TestWamExtraRoundTrip(t *testing.T) {
	ctx := context.Background()
	st, _ := store.WamOpen(ctx, ":memory:")
	defer st.WamClose()
	m := &core.WamMessage{ChatJID: "c@s.whatsapp.net", ID: "F1", Kind: "text", Text: "hi", Timestamp: time.Now(), WamExtra: core.WamExtra{Forwarded: 7}}
	if _, err := st.WamUpsertMessage(ctx, m); err != nil {
		t.Fatal(err)
	}
	got, err := st.WamGetMessage(ctx, m.ChatJID, "F1")
	if err != nil || got.Forwarded != 7 {
		t.Fatalf("got %+v %v", got, err)
	}
}
