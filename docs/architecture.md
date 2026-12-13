# Architecture

```
 Browser (Svelte SPA) ──HTTPS/WSS──► Go server (single binary)
                                     ├─ internal/api      REST, WebSocket hub, embedded SPA
                                     ├─ internal/auth     OIDC login, sessions, email authz
                                     ├─ internal/wa       whatsmeow client: events in, actions out
                                     ├─ internal/hooks    async hook dispatcher + WamCtx
                                     │   └─ moderation    built-in moderation hook
                                     ├─ internal/moderation  Granite Guardian / URL checkers
                                     ├─ internal/audit    hash-chained audit log
                                     ├─ internal/store    app tables
                                     └─ internal/config   config.json
                                            │
                                     SQLite (data/app.db, WAL): whatsmeow device store + app tables
                                            │
                                     WhatsApp servers (multi-device protocol via whatsmeow)
```

## Data flow

**Incoming message**

1. whatsmeow emits `events.Message`, and `wa.wamHandleMessage` normalises it into `core.WamMessage`. A DM addressed by LID is mapped to its phone-number JID.
2. The message is stored in `wam_messages` and the chat preview in `wam_chats` is updated.
3. `message.new` and `chat.updated` events are published to the WebSocket hub, which reaches every signed-in browser.
4. The message is passed to `hooks.WamDispatcher.WamDispatch`. Each matching hook is queued and runs on a worker pool with a timeout.

Edits and deletions from WhatsApp arrive as protocol messages and update the stored row. Edited messages go through the hooks again, so moderation re-checks them.

History sync (`events.HistorySync`) is stored but **not** dispatched to hooks and not broadcast message by message. A single `chats.resync` event is sent at the end.

**Outgoing action** (staff member or hook)

```
API handler / WamCtx ─► wa.WamClient.WamSendText|WamEditText|WamRevoke|WamReact|WamMarkRead
                          ├─ whatsmeow SendMessage
                          ├─ store: message row
                          ├─ store: wam_outgoing_actions row  (actor email / hook:<name>)
                          ├─ audit: message.<action>
                          └─ hub: message.* / chat.updated
```

Humans and hooks take exactly the same path, so attribution and audit cannot be skipped.

## Database schema (app tables)

| Table | Purpose |
| --- | --- |
| `wam_chats` | One row per chat: name, group flag, last-message preview |
| `wam_messages` | Messages: text, kind, quoted ID, status, read flag, edited/revoked timestamps. Deleted messages keep their text internally; the API hides it. |
| `wam_outgoing_actions` | **Attribution**: `wa_msg_id, chat_jid, action, actor, actor_sub, payload_hash, created_at` |
| `wam_sessions` | Browser sessions. Only the SHA-256 of the session token is stored. |
| `wam_audit_log` | Append-only audit chain. UPDATE and DELETE are blocked by triggers. |
| `wam_media` | Downloaded media up to 5 MB, so files aren't fetched from WhatsApp twice |
| `wam_reactions` | One emoji per person per message |
| `wam_polls` / `wam_poll_votes` | Poll options (and the addressing WhatsApp used, needed to encrypt votes); everyone's current vote. Event RSVPs are stored as votes too. |
| `wam_scheduled` | Scheduled messages, with the attachment until it's sent or cancelled |
| `wam_hook_switches` | Admins' on/off switch per hook |
| `wam_allowed_emails` | Emails admins allowed to sign in |

`wam_messages.media` keeps the WhatsApp media details needed to download a file later, and `wam_messages.extra` (JSON) holds structured content: locations, contact cards, event details and the forwarding score.

whatsmeow's own tables (`whatsmeow_*`) live in the same SQLite file and hold the device keys. **Back up `data/` and keep it private.**

## Conventions

- Every function we write is prefixed with `wam` (unexported) or `Wam` (exported), for example `wamHandleMessage` and `WamSendText`. JavaScript helpers follow the same rule: `wamConnectSocket`, `wamFetchChats`.
- Shared domain types live in `internal/core` so packages don't import each other only for types.
- Docs in `docs/` are updated as part of every change.

## Resource notes

- Pure-Go SQLite (`modernc.org/sqlite`) means no CGO and a fully static binary.
- Run with `GOMEMLIMIT=300MiB`. Expect roughly 40–80 MB RSS when idle with one linked account.
- No JavaScript runs on the server. The SPA is static and embedded with `embed.FS`.

## Frontend

`web/` is a static Svelte 5 SPA built with Vite and embedded in the binary (`web/embed.go`).

- **UI kit:** Tailwind CSS v4 + [shadcn-svelte](https://shadcn-svelte.com) (bits-ui). Generated components live in `web/src/lib/components/ui/`. They are owned source, so edit them freely. Add more with `npx shadcn-svelte@latest add <name>` from `web/`. Theme tokens are in `web/src/app.css`; the app-specific ones are `--chat`, `--bubble-in`, `--bubble-out`, `--brand-soft`, `--brand-text`, `--tick-read` and `--warning`.
- **Layout is mobile-first:**
  - Base: one screen at a time. The chat list is full screen, a conversation is full screen with a back button, and a floating "liquid glass" tab bar has **Calls, Chats, You** (You is the settings screen). Contacts open from the chat list's New chat button.
  - `md`: an icon rail (Calls, Chats, Contacts, You, and Audit log for admins), plus the list and conversation side by side. Chat info opens as a side panel.
  - `lg`: the rail gains labels.
- **App code:**
  - `web/src/components/*.svelte` (screens).
  - `web/src/lib/{api,state.svelte,socket,format,session}.js` (data, state, WebSocket).
  - Our own functions keep the `wam` prefix.

## Phone numbers and LIDs

WhatsApp sometimes addresses a person by a private ID (`…@lid`) instead of their phone number. Messages are stored under the phone-number JID whenever the mapping is known. Chats or group senders that arrived before the mapping was known are merged into the phone-number chat:
- at startup,
- on connect,
- after each history sync,

using whatsmeow's `whatsmeow_lid_map` table (`store.WamMergeLIDs`). This stops one person appearing as two chats, and lets contact names match group senders.

