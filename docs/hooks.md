# Message hooks

A hook is Go code that runs for each live message: incoming messages, messages sent from the phone, and edits. History-sync messages are excluded. Hooks are compiled into the binary. Each hook lives in its own file (or package) and **registers itself** from `init()`, so it appears in **Settings → Hooks**, where admins switch it on and off at any time.

## Settings → Hooks

- Every registered hook is listed with its title, description and an on/off switch. Only admins see this section.
- **Switching on** builds the hook and, if it implements `hooks.WamChecker`, runs its `WamCheck`. If either fails, the hook stays off, the error appears as a toast straight away and stays under the hook until it's switched on successfully.
- Switches are saved in the database (`wam_hook_switches`), so they survive restarts. Until an admin switches a hook, its `DefaultOn` decides.
- If a hook that was on fails to start when the server starts, it stays off, its error is shown in Settings, and the failure is audited as `hook.start_failed`.
- Audited as `hook.enabled`, `hook.disabled` and `hook.enable_failed`.

## Built-in hooks

| Name | Title | Default | What it does |
| --- | --- | --- | --- |
| `moderation` | Moderation | `moderation.enabled` | Checks messages in the chats you pick for harmful text and bad links, and deletes them. See [moderation.md](moderation.md). |
| `reject-calls` | Reject incoming calls | on | Declines every incoming voice and video call, leaves a missed-call note in the chat (and the Calls tab), and audits `call.rejected`. |

## Call hooks

A hook can also handle incoming calls by implementing `hooks.WamCallHook`:

```go
type WamCallHook interface {
    WamHookCall(ctx context.Context, call *hooks.WamCall, act hooks.WamCallActions) error
}
```

`WamCall` has `ID`, `ChatJID`, `From`, `Video`, `Group` and `At`. `act.WamRejectCall(ctx, actor, call)` declines it. Call hooks run immediately (not queued) because the phone is ringing, with the same timeout and panic recovery as message hooks.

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

Make it known, in the same file:

```go
func init() {
    hooks.WamRegister(hooks.WamHookInfo{
        Name:        "office-hours", // must match WamName()
        Title:       "Office hours auto-reply",
        Description: "Replies to direct messages outside 9am–6pm.",
        DefaultOn:   func(*config.WamConfig) bool { return false },
        Build: func(env hooks.WamHookEnv) (hooks.WamHook, error) {
            return WamOfficeHours{}, nil // return an error saying what to fix if it can't run
        },
    })
}
```

Then compile it in by adding a blank import to `cmd/server/hooks.go`:

```go
import (
    _ "github.com/taronaeo/whatsapp-multiplexer/internal/hooks/moderation"
    _ "github.com/taronaeo/whatsapp-multiplexer/internal/myhooks"
)
```

`Build` gets `env.Config`, `env.Store` and `env.Log`. To check an external service when the hook is switched on, implement `WamCheck(ctx context.Context) error` on the hook. `WamRegister` panics on a duplicate name, so mistakes show up at start-up.
```

## Testing hooks

`hooks.WamNewDispatcher` accepts any `hooks.WamActions`, so you can pass a fake that records calls. See `internal/hooks/hooks_test.go` and `internal/hooks/moderation/moderation_test.go`.
