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

// WamAttachments is implemented by actions that can fetch a message's file.
type WamAttachments interface {
	WamMedia(ctx context.Context, chat, id string) (data []byte, mime, name string, err error)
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

// WamAttachment downloads the current message's file.
func (c *WamCtx) WamAttachment() (data []byte, mime, name string, err error) {
	a, ok := c.actions.(WamAttachments)
	if !ok {
		return nil, "", "", errors.New("attachments are not available")
	}
	return a.WamMedia(c, c.msg.ChatJID, c.msg.ID)
}

// WamPublish sends a live update to every signed-in user.
func (c *WamCtx) WamPublish(event string, data any) {
	c.sink.WamPublish(core.WamEvent{Type: event, Data: data})
}

// WamLogger returns a logger tagged with the hook name.
func (c *WamCtx) WamLogger() *slog.Logger { return c.log }

type wamJob struct {
	hook WamHook
	msg  *WamMessage
}

// WamDispatcher queues matching hooks and runs them on a worker pool. Hooks
// can be switched on and off while it runs (Settings → Hooks).
type WamDispatcher struct {
	mu      sync.RWMutex
	entries []*wamEntry
	actions WamActions
	auditor core.WamAuditor
	sink    core.WamEventSink
	log     *slog.Logger
	timeout time.Duration
	queue   chan wamJob
	wg      sync.WaitGroup
	closed  bool
	toggle  sync.Mutex // serialises switching, so two admins can't race a build
}

type wamEntry struct {
	info    WamHookInfo
	hook    WamHook // nil while off
	lastErr string  // why the last attempt to switch it on failed
}

// WamHookStatus is a hook as shown in Settings.
type WamHookStatus struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	On          bool   `json:"on"`
	Error       string `json:"error,omitempty"`
}

// WamErrUnknownHook is returned when switching a hook that isn't registered.
var WamErrUnknownHook = errors.New("unknown hook")

// WamNewDispatcher creates a dispatcher and starts its workers.
func WamNewDispatcher(actions WamActions, auditor core.WamAuditor, sink core.WamEventSink, log *slog.Logger, workers, queueSize int, timeout time.Duration) *WamDispatcher {
	d := &WamDispatcher{actions: actions, auditor: auditor, sink: sink, log: log, timeout: timeout, queue: make(chan wamJob, queueSize)}
	d.wg.Add(workers)
	for range workers {
		go d.wamWorker()
	}
	return d
}

// WamRegisterHook adds an already-built hook that is on. Names must be unique.
// Hooks meant to be switched in Settings use WamRegister + WamLoad instead.
func (d *WamDispatcher) WamRegisterHook(h WamHook) error {
	return d.wamAdd(WamHookInfo{Name: h.WamName(), Title: h.WamName(), Build: func(WamHookEnv) (WamHook, error) { return h, nil }}, h)
}

func (d *WamDispatcher) wamAdd(info WamHookInfo, h WamHook) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, e := range d.entries {
		if e.info.Name == info.Name {
			return fmt.Errorf("hook %q already registered", info.Name)
		}
	}
	d.entries = append(d.entries, &wamEntry{info: info, hook: h})
	return nil
}

func (d *WamDispatcher) wamFind(name string) *wamEntry {
	for _, e := range d.entries {
		if e.info.Name == name {
			return e
		}
	}
	return nil
}

// WamLoad adds every registered hook. saved holds the admins' switches by hook
// name; hooks without one use DefaultOn. A hook that fails to start stays off,
// with its error shown in Settings.
func (d *WamDispatcher) WamLoad(ctx context.Context, env WamHookEnv, saved map[string]bool) error {
	for _, info := range WamRegistered() {
		if err := d.wamAdd(info, nil); err != nil {
			return err
		}
		on, ok := saved[info.Name]
		if !ok {
			on = info.DefaultOn != nil && info.DefaultOn(env.Config)
		}
		if !on {
			d.log.Info("hook off", "hook", info.Name)
			continue
		}
		if err := d.WamEnable(ctx, env, info.Name); err != nil {
			d.log.Error("hook failed to start; it stays off until fixed", "hook", info.Name, "err", err)
			_ = d.auditor.WamWrite(ctx, core.WamSystemActor, "hook.start_failed", info.Name, map[string]any{"error": wamTrim(err.Error(), 2000)})
		}
	}
	return nil
}

// WamEnable builds and checks a hook, then switches it on. On error the hook
// stays off and the error is kept for Settings.
func (d *WamDispatcher) WamEnable(ctx context.Context, env WamHookEnv, name string) error {
	d.toggle.Lock()
	defer d.toggle.Unlock()
	d.mu.RLock()
	e := d.wamFind(name)
	d.mu.RUnlock()
	if e == nil {
		return WamErrUnknownHook
	}
	h, err := wamBuild(ctx, e.info, env, d.timeout)
	d.mu.Lock()
	defer d.mu.Unlock()
	if err != nil {
		e.lastErr = err.Error()
		return err
	}
	e.hook, e.lastErr = h, ""
	d.log.Info("hook on", "hook", name)
	return nil
}

func wamBuild(ctx context.Context, info WamHookInfo, env WamHookEnv, timeout time.Duration) (h WamHook, err error) {
	defer func() {
		if r := recover(); r != nil {
			h, err = nil, fmt.Errorf("hook crashed while starting: %v", r)
		}
	}()
	h, err = info.Build(env)
	if err != nil {
		return nil, err
	}
	if h == nil {
		return nil, errors.New("hook returned nothing to run")
	}
	if c, ok := h.(WamChecker); ok {
		cctx, cancel := context.WithTimeout(ctx, max(timeout, 10*time.Second))
		defer cancel()
		if err := c.WamCheck(cctx); err != nil {
			return nil, err
		}
	}
	return h, nil
}

// WamDisable switches a hook off. Jobs already queued still finish.
func (d *WamDispatcher) WamDisable(name string) error {
	d.toggle.Lock()
	defer d.toggle.Unlock()
	d.mu.Lock()
	defer d.mu.Unlock()
	e := d.wamFind(name)
	if e == nil {
		return WamErrUnknownHook
	}
	e.hook, e.lastErr = nil, ""
	d.log.Info("hook off", "hook", name)
	return nil
}

// WamIsOn reports whether a hook is running.
func (d *WamDispatcher) WamIsOn(name string) bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	e := d.wamFind(name)
	return e != nil && e.hook != nil
}

// WamStatuses lists every hook for Settings.
func (d *WamDispatcher) WamStatuses() []WamHookStatus {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]WamHookStatus, 0, len(d.entries))
	for _, e := range d.entries {
		out = append(out, WamHookStatus{Name: e.info.Name, Title: e.info.Title, Description: e.info.Description, On: e.hook != nil, Error: e.lastErr})
	}
	return out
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
	for _, e := range d.entries {
		h := e.hook
		if h == nil {
			continue
		}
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
