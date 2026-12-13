# WhatsApp Multiplexer

A WhatsApp Web-style inbox that lets many staff members operate **one shared organisation WhatsApp number**.
Staff sign in with the organisation's OAuth2/OIDC provider (Google first) instead of scanning a QR code.

- **Internal attribution:** every message sent, edited or deleted through the app is recorded against the staff member's email. WhatsApp never sees this.
- **WhatsApp features:** photos, videos, voice notes and documents (send up to 16 MB, or attach from Google Drive), polls with votes, events with RSVPs, contact cards, received locations, emoji reactions, replies, @mentions, and "Forwarded" labels. Expired media is re-requested from the phone, like WhatsApp Web.
- **Scheduled messages:** queue a message (with an attachment) for a date and time; anyone on the team can cancel it.
- **Chat info:** tap a chat's header for the contact or group details, shared media/docs/links, scheduled messages and group members.
- **Hooks:** Go code that reacts to messages (`WamReply`, `WamDelete`, `WamEdit`, `WamReact`, …) or incoming calls. Each hook registers itself and admins switch it on or off in the app. Built in: AI moderation, and rejecting incoming calls (the shared number only makes calls).
- **AI moderation:** a built-in hook scans group messages with IBM Granite Guardian (or any compatible model) plus URL checks, and deletes abusive or malicious messages for everyone.
- **Contacts:** import the organisation's address book from CSV so chats and group senders show real names instead of WhatsApp profile names.
- **Audit log:** an append-only, hash-chained record of every action, with tamper verification and CSV export.
- **Small footprint:** a single static Go binary (whatsmeow + pure-Go SQLite) with an embedded mobile-first Svelte SPA (Tailwind CSS v4 + shadcn-svelte, about 145 KB gzipped including CSS). Built to run on a GCP e2-micro.

## Quickstart (local)

Requirements: Go 1.26+ and Node 20+.

```bash
cp config.example.json config.json      # then edit client_id and admin_emails
export WAM_OIDC_CLIENT_SECRET=...       # from the GCP OAuth client
make build
./bin/whatsapp-multiplexer -config config.json
```

1. Create the Google OAuth client by following [docs/gcp-oauth-setup.md](docs/gcp-oauth-setup.md), with redirect URI `http://localhost:8080/auth/callback`.
2. Open <http://localhost:8080> and sign in with an email listed in `authz.admin_emails`.
3. Sign in as an admin, open **Settings → Link WhatsApp**, click **Generate QR code** and scan it with the phone that owns the shared number (*Settings → Linked devices*).
4. Chats sync in, and every allowed user can now send and receive messages.

For frontend hot reload, run `make dev`. Vite starts on :5173 and proxies to the Go server on :8080.

## Documentation

| Doc | What's in it |
| --- | --- |
| [architecture.md](docs/architecture.md) | Components, data flow, DB schema, naming conventions |
| [configuration.md](docs/configuration.md) | Every `config.json` field and env override |
| [gcp-oauth-setup.md](docs/gcp-oauth-setup.md) | Creating the Google OAuth client and consent screen |
| [hooks.md](docs/hooks.md) | Writing and registering message hooks |
| [moderation.md](docs/moderation.md) | Granite Guardian setup, URL checks, fail modes |
| [contacts.md](docs/contacts.md) | Contacts CSV format, phone number rules, who can import |
| [audit.md](docs/audit.md) | Audit events, hash chain verification, export |
| [api.md](docs/api.md) | REST + WebSocket API reference |
| [deployment-gcp.md](docs/deployment-gcp.md) | e2-micro deployment with systemd and Caddy |

## Status

Working: login and sign-in access management, admin pairing, 1:1 and group chats, history sync, text, media, documents, polls, events, contact cards, received locations, reactions, reply, edit, delete for everyone, read receipts, scheduled messages, call rejection, attribution, audit, switchable hooks, moderation.

Planned: sending locations, typing/presence, group management, multiple numbers.

> **Note:** whatsmeow is an unofficial WhatsApp Web client. Using it is subject to WhatsApp's terms, and accounts that send bulk or automated messages risk being banned.
