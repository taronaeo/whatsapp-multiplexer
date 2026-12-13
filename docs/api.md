# API reference

All `/api` routes require a session cookie (`wam_session`). Non-GET requests must send the header `X-Requested-With: wam`, which acts as CSRF protection. Chat JIDs in paths are URL-encoded, e.g. `6591234567%40s.whatsapp.net`.

## Auth

| Method | Path | Description |
| --- | --- | --- |
| GET | `/auth/login` | Redirects to the identity provider |
| GET | `/auth/callback` | OIDC redirect target; creates the session and redirects to `/` (or `/?error=forbidden`) |
| POST | `/auth/logout` | Ends the session |
| GET | `/api/config/public` | `{org_name, logo_url, provider_name}` (no auth) |
| GET | `/api/me` | `{email, name, is_admin}` |

## Chats & messages

| Method | Path | Body | Description |
| --- | --- | --- | --- |
| GET | `/api/chats` | | Chats by recent activity, with `unread` counts |
| GET | `/api/chats/{jid}/messages?before=<unix ms>&limit=50` | | Oldest-first page |
| POST | `/api/chats/{jid}/messages` | `{text, quoted_id?}` | Send text. Returns the message. |
| PATCH | `/api/chats/{jid}/messages/{id}` | `{text}` | Edit your own message (within 15 minutes) |
| DELETE | `/api/chats/{jid}/messages/{id}` | | Delete for everyone |
| POST | `/api/chats/{jid}/messages/{id}/react` | `{emoji}` | React |
| POST | `/api/chats/{jid}/read` | | Mark chat read (sends read receipts) |
| GET | `/api/chats/{jid}/messages/{id}/attribution` | | Internal attribution rows |
| GET | `/api/wa/status` | | `{state, jid, push_name}` |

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
| GET | `/api/chats/{jid}/messages/{id}/media` | A message's sticker or photo. The server downloads and decrypts it from WhatsApp, and caches files up to 5 MB in `wam_media`. Status codes: 404 when there's nothing to show (including animated Lottie stickers), 410 when WhatsApp no longer has the file, 503 while disconnected. |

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

Events missed while disconnected are not replayed. The SPA reloads chats after reconnecting.
