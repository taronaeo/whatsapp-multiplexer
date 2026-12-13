// Package hooks runs message hooks: small pieces of Go code that react to
// incoming messages through a WamCtx (reply, react, delete, edit, mark read,
// audit). Hooks run asynchronously on a bounded worker pool with a per-hook
// timeout, so a slow or crashing hook never blocks message intake.
package hooks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

// WamMessage is the message type hooks receive.
type WamMessage = core.WamMessage

// WamHook is implemented by every hook.
type WamHook interface {
	// WamName is a short unique identifier; actions are attributed to "hook:<name>".
	WamName() string
	// WamMatch is a cheap filter evaluated before queuing the hook.
	WamMatch(msg *WamMessage) bool
	// WamHookMessage does the work. ctx carries the deadline and the actions.
	WamHookMessage(ctx *WamCtx, msg *WamMessage) error
}

// WamActions is what hooks are allowed to do. It is implemented by *wa.WamClient.
type WamActions interface {
	WamSendText(ctx context.Context, actor core.WamActor, chat, text, quotedID string) (*core.WamMessage, error)
	WamEditText(ctx context.Context, actor core.WamActor, chat, id, text string) error
	WamRevoke(ctx context.Context, actor core.WamActor, chat, id string) error
	WamReact(ctx context.Context, actor core.WamActor, chat, id, emoji string) error
	WamMarkRead(ctx context.Context, actor core.WamActor, chat string) error
	WamIsGroupAdmin(ctx context.Context, chat string) (bool, error)
}

// WamCtx is passed to WamHookMessage. It embeds context.Context (deadline/cancel)
// and exposes actions scoped to the message being handled.
type WamCtx struct {
	context.Context
	hook    string
	msg     *WamMessage
	actions WamActions
	auditor core.WamAuditor
	sink    core.WamEventSink
	log     *slog.Logger
}

func (c *WamCtx) wamActor() core.WamActor { return core.WamActor{Hook: c.hook} }

// WamReply sends a text reply quoting the current message.
func (c *WamCtx) WamReply(text string) (*WamMessage, error) {
	return c.actions.WamSendText(c, c.wamActor(), c.msg.ChatJID, text, c.msg.ID)
}

// WamSend sends a text message to the current chat without quoting.
func (c *WamCtx) WamSend(text string) (*WamMessage, error) {
	return c.actions.WamSendText(c, c.wamActor(), c.msg.ChatJID, text, "")
}

// WamReact reacts to the current message ("" removes the reaction).
func (c *WamCtx) WamReact(emoji string) error {
	return c.actions.WamReact(c, c.wamActor(), c.msg.ChatJID, c.msg.ID, emoji)
}

// WamDelete revokes the current message for everyone. For other people's
// messages this needs the shared number to be a group admin (wa.WamErrNotGroupAdmin otherwise).
func (c *WamCtx) WamDelete() error {
	return c.actions.WamRevoke(c, c.wamActor(), c.msg.ChatJID, c.msg.ID)
}

// WamEdit edits the current message (only our own messages, within 15 minutes).
func (c *WamCtx) WamEdit(text string) error {
	return c.actions.WamEditText(c, c.wamActor(), c.msg.ChatJID, c.msg.ID, text)
}

// WamMarkRead marks the current chat as read.
func (c *WamCtx) WamMarkRead() error {
	return c.actions.WamMarkRead(c, c.wamActor(), c.msg.ChatJID)
}

// WamCanDelete reports whether WamDelete can succeed for the current message.
func (c *WamCtx) WamCanDelete() (bool, error) {
	if c.msg.FromMe {
		return true, nil
	}
	if !c.msg.IsGroup {
		return false, nil
	}
	return c.actions.WamIsGroupAdmin(c, c.msg.ChatJID)
}

// WamMessage returns the message being handled.
func (c *WamCtx) WamMessage() *WamMessage { return c.msg }

// WamAudit writes an audit entry attributed to this hook.
func (c *WamCtx) WamAudit(action string, details any) {
	_ = c.auditor.WamWrite(context.WithoutCancel(c), c.wamActor(), action, c.msg.ChatJID+"/"+c.msg.ID, details)
}

// WamNotifyStaff shows an alert to every signed-in user.
func (c *WamCtx) WamNotifyStaff(text string) {
	c.sink.WamPublish(core.WamEvent{Type: core.WamEvtAlert, Data: map[string]any{
		"hook": c.hook, "chat_jid": c.msg.ChatJID, "id": c.msg.ID, "text": text,
	}})
}

// WamLogger returns a logger tagged with the hook name.
func (c *WamCtx) WamLogger() *slog.Logger { return c.log }

type wamJob struct {
	hook WamHook
	msg  *WamMessage
}

// WamDispatcher queues matching hooks and runs them on a worker pool.
type WamDispatcher struct {
	mu      sync.RWMutex
	hooks   []WamHook
	actions WamActions
	auditor core.WamAuditor
	sink    core.WamEventSink
	log     *slog.Logger
	timeout time.Duration
	queue   chan wamJob
	wg      sync.WaitGroup
	closed  bool
}

// WamNewDispatcher creates a dispatcher; call WamStart to run workers.
func WamNewDispatcher(actions WamActions, auditor core.WamAuditor, sink core.WamEventSink, log *slog.Logger, workers, queueSize int, timeout time.Duration) *WamDispatcher {
	d := &WamDispatcher{actions: actions, auditor: auditor, sink: sink, log: log, timeout: timeout, queue: make(chan wamJob, queueSize)}
	d.wg.Add(workers)
	for range workers {
		go d.wamWorker()
	}
	return d
}

// WamRegisterHook adds a hook. Names must be unique.
func (d *WamDispatcher) WamRegisterHook(h WamHook) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, existing := range d.hooks {
		if existing.WamName() == h.WamName() {
			return fmt.Errorf("hook %q already registered", h.WamName())
		}
	}
	d.hooks = append(d.hooks, h)
	d.log.Info("hook registered", "hook", h.WamName())
	return nil
}

// WamDispatch queues every matching hook for msg. It never blocks: if the
// queue is full the job is dropped and audited.
func (d *WamDispatcher) WamDispatch(msg *WamMessage) {
	// The read lock is held while queuing (sends never block) so WamClose cannot
	// close the queue underneath us.
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.closed {
		return
	}
	for _, h := range d.hooks {
		if !d.wamSafeMatch(h, msg) {
			continue
		}
		select {
		case d.queue <- wamJob{hook: h, msg: msg}:
		default:
			d.log.Error("hook queue full; dropping", "hook", h.WamName(), "msg", msg.ID)
			_ = d.auditor.WamWrite(context.Background(), core.WamActor{Hook: h.WamName()}, "hook.dropped", msg.ChatJID+"/"+msg.ID, map[string]any{"reason": "queue_full"})
		}
	}
}

func (d *WamDispatcher) wamSafeMatch(h WamHook, msg *WamMessage) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			d.log.Error("hook match panicked", "hook", h.WamName(), "panic", r)
			ok = false
		}
	}()
	return h.WamMatch(msg)
}

func (d *WamDispatcher) wamWorker() {
	defer d.wg.Done()
	for job := range d.queue {
		d.wamRun(job)
	}
}

func (d *WamDispatcher) wamRun(job wamJob) {
	name := job.hook.WamName()
	ctx, cancel := context.WithTimeout(context.Background(), d.timeout)
	defer cancel()
	hctx := &WamCtx{Context: ctx, hook: name, msg: job.msg, actions: d.actions, auditor: d.auditor, sink: d.sink, log: d.log.With("hook", name)}
	target := job.msg.ChatJID + "/" + job.msg.ID
	actor := core.WamActor{Hook: name}

	done := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- fmt.Errorf("panic: %v\n%s", r, debug.Stack())
			}
		}()
		done <- job.hook.WamHookMessage(hctx, job.msg)
	}()
	select {
	case err := <-done:
		if err != nil && !errors.Is(err, WamErrSkip) {
			d.log.Error("hook failed", "hook", name, "err", err)
			_ = d.auditor.WamWrite(context.Background(), actor, "hook.error", target, map[string]any{"error": wamTrim(err.Error(), 2000)})
		}
	case <-ctx.Done():
		d.log.Error("hook timed out", "hook", name, "timeout", d.timeout)
		_ = d.auditor.WamWrite(context.Background(), actor, "hook.timeout", target, map[string]any{"timeout_ms": d.timeout.Milliseconds()})
	}
}

// WamClose stops accepting jobs and waits for workers to finish.
func (d *WamDispatcher) WamClose() {
	d.mu.Lock()
	if !d.closed {
		d.closed = true
		close(d.queue)
	}
	d.mu.Unlock()
	d.wg.Wait()
}

func wamTrim(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// WamErrSkip can be returned by hooks to indicate deliberate no-op (not audited as an error).
var WamErrSkip = errors.New("skip")
