# Message hooks

A hook is Go code that runs for each live message: incoming messages, messages sent from the phone, and edits. History-sync messages are excluded. Hooks are compiled into the binary and registered in `cmd/server/main.go` → `wamRegisterHooks`.

## Interface

```go
type WamHook interface {
    WamName() string                                    // unique; actions attributed to "hook:<name>"
    WamMatch(msg *hooks.WamMessage) bool                // cheap filter, runs inline
    WamHookMessage(ctx *hooks.WamCtx, msg *hooks.WamMessage) error  // runs on the worker pool
}
```

`hooks.WamMessage` is `core.WamMessage`. Its fields include `ChatJID`, `ID`, `SenderJID`, `SenderName`, `FromMe`, `IsGroup`, `Timestamp`, `Kind`, `Text`, `QuotedID` and `EditedAt`.

## `WamCtx`

`*WamCtx` embeds `context.Context`, so you can pass it to anything that takes a context. It carries the hook's deadline.

| Method | Description |
| --- | --- |
| `WamReply(text) (*WamMessage, error)` | Sends a reply that quotes the current message |
| `WamSend(text) (*WamMessage, error)` | Sends a message to the same chat |
| `WamReact(emoji) error` | Reacts to the message (`""` removes the reaction) |
| `WamDelete() error` | Deletes the message for everyone. For other people's messages, the shared number must be a **group admin**; otherwise it returns `wa.WamErrNotGroupAdmin`. |
| `WamCanDelete() (bool, error)` | Checks whether `WamDelete` can succeed |
| `WamEdit(text) error` | Edits the message (own messages only, within 15 minutes) |
| `WamMarkRead() error` | Marks the chat as read |
| `WamAudit(action, details)` | Writes an audit entry as `hook:<name>` |
| `WamNotifyStaff(text)` | Shows a toast to everyone signed in |
| `WamLogger() *slog.Logger` | Logger tagged with the hook name |
| `WamMessage() *WamMessage` | The message being handled |

Every action is attributed to `hook:<name>` in `wam_outgoing_actions` and audited (`message.send`, `message.revoke`, …), exactly like a human action.

## Execution model

- `WamMatch` runs inline during event handling. Keep it cheap, with no I/O.
- Matching hooks are queued and run on `hooks.workers` goroutines, each with a `hooks.timeout_ms` deadline.
- Errors are audited as `hook.error`, timeouts as `hook.timeout`, and panics are recovered and audited as `hook.error`. Return `hooks.WamErrSkip` to stop without an error entry.
- When the queue is full, jobs are dropped and audited as `hook.dropped`, so intake never blocks.
- Hooks also run for messages you send from the linked phone (`FromMe == true`). Filter them in `WamMatch` if needed.

## Example: auto-reply outside office hours

```go
package myhooks

import (
    "time"

    "github.com/taronaeo/whatsapp-multiplexer/internal/hooks"
)

type WamOfficeHours struct{}

func (WamOfficeHours) WamName() string { return "office-hours" }

func (WamOfficeHours) WamMatch(m *hooks.WamMessage) bool {
    return !m.FromMe && !m.IsGroup && m.EditedAt == nil
}

func (WamOfficeHours) WamHookMessage(ctx *hooks.WamCtx, m *hooks.WamMessage) error {
    h := time.Now().Hour()
    if h >= 9 && h < 18 {
        return nil
    }
    _, err := ctx.WamReply("Thanks! Our team replies between 9am and 6pm.")
    return err
}
```

Register it:

```go
// cmd/server/main.go, in wamRegisterHooks
if err := d.WamRegisterHook(myhooks.WamOfficeHours{}); err != nil {
    return err
}
```

## Testing hooks

`hooks.WamNewDispatcher` accepts any `hooks.WamActions`, so you can pass a fake that records calls. See `internal/hooks/hooks_test.go` and `internal/hooks/moderation/moderation_test.go`.
