# API reference

All `/api` routes require a session cookie (`wam_session`). Non-GET requests must send the header `X-Requested-With: wam`, which acts as CSRF protection. Chat JIDs in paths are URL-encoded, e.g. `6591234567%40s.whatsapp.net`.

## Auth

| Method | Path | Description |
| --- | --- | --- |
| GET | `/auth/login` | Redirects to the identity provider |
| GET | `/auth/callback` | OIDC redirect target; creates the session and redirects to `/` (or `/?error=forbidden`) |
| POST | `/auth/logout` | Ends the session |
| GET | `/api/config/public` | `{org_name, logo_url, provider_name, moderation_active, moderation_scope, drive}` (no auth). `drive` is `{client_id, api_key, app_id}` when Google Drive is configured, else `null`. |
| GET | `/api/me` | `{email, name, is_admin}` |

## Chats & messages

| Method | Path | Body | Description |
| --- | --- | --- | --- |
| GET | `/api/chats` | | Chats by recent activity, with `unread` counts |
| GET | `/api/chats/{jid}/messages?before=<unix ms>&limit=50` | | Oldest-first page |
| POST | `/api/chats/{jid}/messages` | `{text, quoted_id?}`, or multipart `text`, `quoted_id`, `file` | Send text, or a file with an optional caption (16 MB max; 413 if larger). JPEG/PNG go as photos, MP4/3GP as videos, audio without a caption as a voice note, anything else as a document. Returns the message. |
| POST | `/api/chats/{jid}/polls` | `{question, options, multiple}` | Create a poll (2–12 options) |
| POST | `/api/chats/{jid}/messages/{id}/vote` | `{options}` | Vote as the shared number; `[]` withdraws the vote |
| POST | `/api/chats/{jid}/events` | `{name, description?, location?, join_link?, start, end?}` | Create an event (times in RFC 3339) |
| POST | `/api/chats/{jid}/messages/{id}/rsvp` | `{response}` | `going`, `maybe` or `not_going` |
| POST | `/api/chats/{jid}/contact-cards` | `{name, phone}` | Share a contact card (vCard) |
| GET | `/api/chats/{jid}/info` | | `{jid, is_group, phone?, about?, business?, description?, created_at?, participants?, size?, we_are_admin?, live}`. `live` is false while WhatsApp is disconnected, when only local details are returned. |
| GET | `/api/chats/{jid}/media?kind=media\|docs\|links` | | The chat's photos and videos, documents, or messages with links, newest first (60 max) |
| GET | `/api/calls` | | Call log: the missed-call notes left by the reject-calls hook, newest first |
| PATCH | `/api/chats/{jid}/messages/{id}` | `{text}` | Edit your own message (within 15 minutes) |
| DELETE | `/api/chats/{jid}/messages/{id}` | | Delete for everyone |
| POST | `/api/chats/{jid}/messages/{id}/react` | `{emoji}` | React; `""` removes your reaction |
| POST | `/api/chats/{jid}/read` | | Mark chat read (sends read receipts) |
| GET | `/api/chats/{jid}/messages/{id}/attribution` | | Internal attribution rows |
| GET | `/api/wa/status` | | `{state, jid, push_name}` |

### Scheduled messages

| Method | Path | Body | Description |
| --- | --- | --- | --- |
| GET | `/api/scheduled?chat_jid=` | | Pending, sending and failed scheduled messages |
| POST | `/api/chats/{jid}/scheduled` | multipart `text`, `quoted_id`, `file`, `send_at` | `send_at` is RFC 3339, in the future and within a year. Text or a file is required. Audited as `scheduled.created`. |
| DELETE | `/api/scheduled/{id}` | | Cancel (or dismiss a failed one). 409 if it's already sending or sent. |

A background job sends due messages every 15 seconds while WhatsApp is connected, attributed to whoever scheduled them. Messages due while disconnected go out after reconnecting. One that fails stays in the list as `failed` and raises an `alert`.

### Message fields

Besides `chat_jid, id, sender_jid, sender_name, from_me, is_group, timestamp, kind, text, quoted_id, quoted_text, status, read, edited_at, revoked_at, has_media, sent_by, mentions`, a message may carry:

| Field | When |
| --- | --- |
| `reactions` | `[{emoji, count, mine, senders}]` |
| `poll` | kind `poll` (`text` is the question): `{options: [{name, count, voters: [{jid, name, at}], mine}], selectable, voters}` |
| `event` | kind `event` (`text` is the name): `{description, location, join_link, start, end, canceled, going, maybe, not_going, mine}` |
| `contacts` | kind `contact`: `[{name, phones: [{number, jid?, label?}]}]` |
| `location` | kind `location`: `{lat, lng, name, address, url, thumb, live}` (`thumb` is a JPEG data URL) |
| `forwarded` | WhatsApp's forwarding score: 1–4 shows "Forwarded", 5+ "Forwarded many times" |

Kind `call` is a missed-call note left by the reject-calls hook.

Errors return `{"error": "..."}` with these status codes: 401 when not signed in, 403 when forbidden (not group admin, not your message), 404 when the message is unknown, 409 when outside the edit window, and 503 when WhatsApp is not connected.

## Linked account

Shown on the Settings page to every signed-in user. Linking and unlinking are admin-only (see Admin).

| Method | Path | Description |
| --- | --- | --- |
| GET | `/api/wa/profile` | `{state, jid?, phone?, name?, about?, picture_id?}`. Fetched from WhatsApp and cached for 10 minutes. While disconnected, only the locally known fields are returned. |
| GET | `/api/wa/profile/photo` | The profile photo, or 404 if there is none. The server downloads it so browsers never contact WhatsApp's CDN. |
| GET | `/api/chats/{jid}/photo` | A chat's profile photo thumbnail (person or group), or 404. Fetched by the server, cached in the database for 24 hours and refreshed only when WhatsApp reports a new picture. At most 3 lookups run at once. |
| PUT | `/api/chats/{jid}/moderation` | Admin only. Body `{"enabled": true\|false}`. Switches AI moderation for the chat, and returns the chat with `moderation` set. Audited as `moderation.chat_enabled` or `moderation.chat_disabled`. |
| GET | `/api/chats/{jid}/participants` | Group members for the @mention picker: `[{token, jid, phone?, name?, is_admin?}]`. |
| GET | `/api/wa/contacts` | Contacts saved on the linked phone: `[{jid, phone, name}]` (read-only). |
| GET | `/api/chats/{jid}/messages/{id}/media?download=1` | A message's sticker, photo, video, voice note or document. The server downloads and decrypts it from WhatsApp, and caches files up to 5 MB in `wam_media`. If WhatsApp has deleted it, the server asks the phone to upload it again (waiting up to 30 seconds). Images, video and audio are served inline; anything else, or `download=1`, is sent as an attachment. Status codes: 404 when there's nothing to show (including animated Lottie stickers), 410 when the file is gone, 413 when it's over 16 MB, 503 while disconnected. |

## Contacts

Contacts are the organisation's address book. Every signed-in user can list them; only admins can change them. See [contacts.md](contacts.md).

| Method | Path | Description |
| --- | --- | --- |
| GET | `/api/contacts` | All contacts, sorted by name |
| POST | `/api/contacts` | Admin. `{phone, name, notes?}` creates or updates the contact with that phone |
| POST | `/api/contacts/import?dry_run=1` | Admin. The body is the CSV text (5 MB max). Returns `{created, updated, skipped: [{line, reason}], dry_run}`. A dry run writes nothing and also returns `preview` (the first 5 contacts). |
| DELETE | `/api/contacts/{jid}` | Admin. Delete one contact |

## Admin

| Method | Path | Description |
| --- | --- | --- |
| POST | `/api/admin/wa/pair` | Start QR pairing. QR codes arrive as `wa.status` events with `qr` (a PNG data URL). |
| POST | `/api/admin/wa/pair-phone` | `{phone}` → `{code}` for phone-number linking (pairing must be in progress) |
| POST | `/api/admin/wa/logout` | Unlink the WhatsApp account |
| GET | `/api/admin/hooks` | Registered hooks: `[{name, title, description, on, error?}]` |
| PUT | `/api/admin/hooks/{name}` | Body `{"on": true\|false}`. Switches a hook and returns the list. 422 with the reason if it can't start; the hook stays off. Broadcasts `hooks.updated` `{name: on}`. |
| GET | `/api/admin/access` | Who may sign in: `{admin_emails, config_emails, allowed_domains, emails: [{email, added_by, added_at}]}` |
| POST | `/api/admin/access` | Body `{"email": "..."}`. Allows an email to sign in, then returns the list. 400 for an invalid address, 409 if it's already allowed. |
| DELETE | `/api/admin/access/{email}` | Revokes an email added in Settings, signs it out and disconnects its tabs, then returns the list. 409 for emails set in `config.json`. |
| GET | `/api/admin/audit?actor=&action=&before_id=&limit=` | Audit entries, newest first |
| GET | `/api/admin/audit.csv` | CSV export |
| GET | `/api/admin/audit/verify` | Hash chain verification |

## WebSocket `/ws`

Authenticated by the session cookie, with an Origin check against `public_url`. The server only pushes. Each frame is `{"type": ..., "data": ...}`:

| Type | Data |
| --- | --- |
| `wa.status` | `{state, jid, push_name, qr?}`. Sent on connect and on every change. `qr` is only sent to admins. |
| `message.new` | message |
| `message.edited` | message |
| `message.revoked` | `{chat_jid, id, revoked_by?}` |
| `receipt` | `{chat_jid, ids, status}` |
| `chat.updated` | chat |
| `chats.resync` | Reload chats and the open conversation |
| `contacts.updated` | None. Reload `/api/contacts` |
| `alert` | `{hook, chat_jid, id, text}` |
| `reactions` | `{chat_jid, id, reactions}` |
| `poll.updated` | `{chat_jid, id, poll}` |
| `event.updated` | `{chat_jid, id, event}` |
| `scheduled.updated` | `{chat_jid}`. Reload that chat's scheduled messages |
| `hooks.updated` | `{name: on}` |

Events missed while disconnected are not replayed. The SPA reloads chats after reconnecting.
