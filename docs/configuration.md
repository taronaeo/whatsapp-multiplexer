# Configuration

The server reads `config.json`. The path comes from `-config` or the `WAM_CONFIG` env var, and defaults to `./config.json`. Unknown fields are rejected, so typos fail fast. Start from [`config.example.json`](../config.example.json).

## `org`

| Field | Default | Description |
| --- | --- | --- |
| `name` | `WhatsApp Multiplexer` | Shown on the login screen and in the tab title |
| `logo_url` | `""` | Optional logo on the login screen |

## `server`

| Field | Default | Description |
| --- | --- | --- |
| `listen` | `:8080` | Listen address. Use `127.0.0.1:8080` behind Caddy. Env: `WAM_LISTEN` |
| `public_url` | **required** | External URL, e.g. `https://wa.acme.com`. Used for the OAuth redirect URI (`<public_url>/auth/callback`), the WebSocket origin check, and the `Secure` cookie flag when it is https. Env: `WAM_PUBLIC_URL` |
| `db_path` | `data/app.db` | SQLite file. Env: `WAM_DB_PATH` |
| `session_ttl_hours` | `12` | How long a sign-in lasts |
| `log_level` | `info` | `debug`, `info`, `warn` or `error` |

## `oidc`

| Field | Default | Description |
| --- | --- | --- |
| `issuer` | **required** | `https://accounts.google.com` for Google. Any OIDC issuer works (Keycloak, Entra ID, Okta). |
| `client_id` | **required** | OAuth client ID |
| `client_secret` | | Client secret. Prefer `client_secret_env`. |
| `client_secret_env` | | Name of the env var that holds the secret, e.g. `WAM_OIDC_CLIENT_SECRET` |
| `scopes` | `openid email profile` | Must include `openid` |
| `hosted_domain` | `""` | Google Workspace domain. When set, the ID token's `hd` claim must match it, except for emails named individually (admins, `allowed_emails`, or added in Settings), and `hd=` is sent as a hint that makes Google's account picker show only that domain. Leave it empty if people sign in with personal gmail.com accounts. |
| `provider_name` | `Google` / org name | Label on the sign-in button |

The login uses Authorization Code + PKCE, with `state` bound to a cookie and an ID-token `nonce`. `email_verified` must be true.

## `authz`

Authorization is **email based**. No roles or groups are needed from the identity provider.

| Field | Description |
| --- | --- |
| `allowed_domains` | Anyone with a verified email in these domains may use the app. Leave empty to allow only listed emails. |
| `allowed_emails` | Extra individual emails, e.g. contractors on gmail.com. Usually left empty: admins add people in Settings instead. |
| `admin_emails` | **At least one required.** Admins can link or unlink WhatsApp, manage sign-in access, and view and export the audit log. Admins are always allowed in. |

**Settings → Sign-in access.** Admins can allow more emails from the app, without editing the config or restarting. They're stored in the database (`wam_allowed_emails`), listed with who added them and when, and can be revoked there. Revoking deletes the person's sessions and disconnects their open tabs straight away. Grants and revocations are audited as `access.granted` and `access.revoked`. Emails set in `config.json` are shown there too, but can only be changed in the config.

A minimal setup lets only the admins in at first, and they add everyone else in Settings:

```json
"authz": { "allowed_domains": [], "allowed_emails": [], "admin_emails": ["it-lead@acme.com"] }
```

Matching is case-insensitive. Authorization is re-checked on every request. To remove someone set in the config, delete them from the config and restart, and their existing sessions stop working.

## `moderation`

See [moderation.md](moderation.md).

| Field | Default | Description |
| --- | --- | --- |
| `enabled` | `false` | Turns the moderation hook on |
| `scope` | `selected` | Which chats are moderated if no admin has switched them on or off with the shield button in the chat header. `selected`: none (only chats switched on). `groups`: all groups. `all`: groups and one-to-one chats. |
| `provider` | `ollama` | `ollama` or `openai` (OpenAI-compatible, e.g. vLLM) |
| `endpoint` | | Base URL of the model server. Empty means only URL checks run. |
| `model` | | e.g. `granite3-guardian:2b` (Ollama) or `ibm-granite/granite-guardian-3.3-8b` (vLLM) |
| `api_key_env` | | Env var holding a bearer token for the model server |
| `risks` | `harm, profanity` | Granite Guardian risk names to check |
| `threshold` | `0.5` | Score at or above which a message is risky |
| `timeout_ms` | `5000` | Per-call timeout |
| `fail_mode` | `open` | What happens when the model is unreachable: `open` lets the message through, `closed` alerts staff for manual review |
| `action` | `revoke` | `revoke` deletes for everyone; `flag` only alerts staff |
| `notice_text` | `""` | Optional message posted to the group after a deletion |
| `url_blocklist` | `[]` | Domains that are always malicious (subdomains included) |
| `url_allowlist` | `[]` | Domains that are never checked |
| `safe_browsing_api_key_env` | | Env var with a Google Safe Browsing API key, to enable URL reputation checks |

## `hooks`

| Field | Default | Description |
| --- | --- | --- |
| `workers` | `4` | Concurrent hook executions |
| `timeout_ms` | `15000` | Per-hook deadline |
| `queue_size` | `256` | Pending hook jobs. When the queue is full, jobs are dropped and audited as `hook.dropped`. |

## `whatsapp`

These fields control how the server appears on the shared phone under *Linked devices*. WhatsApp reads them only when the device is linked, so after changing them, an admin must unlink and relink in **Settings**.

| Field | Default | Description |
| --- | --- | --- |
| `device_name` | `org.name` | The device name shown on the phone, e.g. `"Samsung"`. Up to 50 characters. |
| `platform` | `desktop` | The device type and icon. One of `desktop`, `chrome`, `firefox`, `safari`, `edge`, `ipad`, `android_tablet`. WhatsApp doesn't accept phone types for linked devices. |
