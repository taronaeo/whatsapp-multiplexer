// Package scheduler sends messages staff scheduled for later.
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
	"github.com/taronaeo/whatsapp-multiplexer/internal/store"
	"github.com/taronaeo/whatsapp-multiplexer/internal/wa"
)

// WamSender is what the scheduler needs from the WhatsApp client.
type WamSender interface {
	WamSendText(ctx context.Context, actor core.WamActor, chat, text, quotedID string) (*core.WamMessage, error)
	WamSendMedia(ctx context.Context, actor core.WamActor, chat, caption, quotedID string, att core.WamAttachment) (*core.WamMessage, error)
	WamStatus() wa.WamStatus
}

// WamScheduler checks for due messages every Interval.
type WamScheduler struct {
	Store    *store.WamStore
	Sender   WamSender
	Auditor  core.WamAuditor
	Sink     core.WamEventSink
	Log      *slog.Logger
	Interval time.Duration
}

// WamRun loops until ctx ends.
func (s *WamScheduler) WamRun(ctx context.Context) {
	if n, err := s.Store.WamRecoverScheduled(ctx); err != nil {
		s.Log.Error("recover scheduled messages", "err", err)
	} else if n > 0 {
		s.Log.Warn("scheduled messages interrupted by a restart were marked failed", "count", n)
	}
	interval := s.Interval
	if interval <= 0 {
		interval = 15 * time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		s.WamTick(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// WamTick sends every message that is due. It waits while WhatsApp is not
// connected, so messages go out late rather than failing.
func (s *WamScheduler) WamTick(ctx context.Context, now time.Time) {
	if s.Sender.WamStatus().State != wa.WamStateConnected {
		return
	}
	due, atts, err := s.Store.WamClaimDueScheduled(ctx, now, 20)
	if err != nil {
		s.Log.Error("claim scheduled messages", "err", err)
		return
	}
	for i, sc := range due {
		s.wamSend(ctx, sc, atts[i])
	}
}

func (s *WamScheduler) wamSend(ctx context.Context, sc *core.WamScheduled, att *core.WamAttachment) {
	actor := core.WamActor{Email: sc.CreatedBy, Sub: sc.CreatedSub} // attributed to whoever scheduled it
	sctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var m *core.WamMessage
	var err error
	if att != nil {
		m, err = s.Sender.WamSendMedia(sctx, actor, sc.ChatJID, sc.Text, sc.QuotedID, *att)
	} else {
		m, err = s.Sender.WamSendText(sctx, actor, sc.ChatJID, sc.Text, sc.QuotedID)
	}
	if errors.Is(err, wa.WamErrNotConnected) {
		_ = s.Store.WamRequeueScheduled(ctx, sc.ID) // try again once reconnected
		return
	}
	msgID := ""
	if m != nil {
		msgID = m.ID
	}
	if ferr := s.Store.WamFinishScheduled(ctx, sc.ID, msgID, err); ferr != nil {
		s.Log.Error("record scheduled result", "id", sc.ID, "err", ferr)
	}
	target := fmt.Sprintf("%s/scheduled/%d", sc.ChatJID, sc.ID)
	if err != nil {
		s.Log.Warn("scheduled message failed", "id", sc.ID, "err", err)
		_ = s.Auditor.WamWrite(ctx, actor, "scheduled.failed", target, map[string]any{"error": err.Error()})
		s.Sink.WamPublish(core.WamEvent{Type: core.WamEvtAlert, Data: map[string]any{
			"chat_jid": sc.ChatJID, "text": fmt.Sprintf("A scheduled message (by %s) couldn't be sent: %v", sc.CreatedBy, err),
		}})
	} else {
		_ = s.Auditor.WamWrite(ctx, actor, "scheduled.sent", target, map[string]any{"msg_id": msgID, "scheduled_for": sc.SendAt})
	}
	s.Sink.WamPublish(core.WamEvent{Type: core.WamEvtScheduled, Data: map[string]any{"chat_jid": sc.ChatJID}})
}
