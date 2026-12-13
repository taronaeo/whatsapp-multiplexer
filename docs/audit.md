# Audit log

Every action is written to `wam_audit_log`, an append-only table.

- **Hash chain:** `hash = SHA-256(prev_hash ␟ ts ␟ actor ␟ action ␟ target ␟ details)`. The first row's `prev_hash` is 64 zeros. Changing or removing any row breaks every hash after it.
- **Triggers** reject `UPDATE` and `DELETE` on the table.
- **Actors:** a staff email, `hook:<name>`, or `system`.

## Events

| Action | Actor | Target | Notes |
| --- | --- | --- | --- |
| `server.started` / `server.stopped` | system | | |
| `auth.login` / `auth.logout` | email | email | IP address, admin flag |
| `access.granted` / `access.revoked` | admin email | the email allowed or revoked | Settings → Sign-in access |
| `auth.denied` | email or empty | email | reason: `not_in_allowlist`, `hosted_domain_mismatch`, `email_not_verified`, `state_mismatch`, … |
| `auth.admin_denied` | email | path | Non-admin hit an admin endpoint |
| `message.send` / `message.edit` / `message.revoke` / `message.react` | email or hook | `chat/msgid` | Payload SHA-256, length, quoted ID, original sender for revokes |
| `message.<action>_failed` | email or hook | `chat/msgid` | WhatsApp error |
| `message.vote` / `message.rsvp` | email | `chat/msgid` | Poll vote options; event response |
| `chat.read` | email or hook | chat | Number of messages marked read |
| `scheduled.created` / `scheduled.cancelled` | email | `chat/scheduled/<id>` | Send time and attachment; cancels record who scheduled it |
| `scheduled.sent` / `scheduled.failed` | the email that scheduled it | `chat/scheduled/<id>` | Sent by the scheduler on their behalf; `msg_id` on success, the error on failure |
| `call.rejected` / `call.reject_failed` | `hook:reject-calls` | caller or group JID | Call ID, video and group flags |
| `wa.pairing_started`, `wa.pair_phone_requested`, `wa.paired`, `wa.pairing_ended`, `wa.logout`, `wa.logged_out` | admin email or system | JID | Linking lifecycle |
| `hook.error` / `hook.timeout` / `hook.dropped` | hook | `chat/msgid` | |
| `hook.enabled` / `hook.disabled` / `hook.enable_failed` | admin email | hook name | Settings → Hooks; failures include the error |
| `hook.start_failed` | system | hook name | A hook that was on couldn't start when the server started |
| `moderation.chat_enabled`, `moderation.chat_disabled` | admin email | chat JID | An admin switched AI moderation for a chat |
| `moderation.flagged`, `moderation.revoked`, `moderation.flagged_no_admin`, `moderation.revoke_failed`, `moderation.error`, `moderation.review` | `hook:moderation` | `chat/msgid` | See [moderation.md](moderation.md) |
| `contacts.imported` | admin email | | Created, updated and skipped counts |
| `contacts.saved` / `contacts.deleted` | admin email | contact JID | Name; whether the save created a new contact |
| `audit.exported` | admin email | | CSV export |

## Attribution vs audit

- `wam_outgoing_actions` is the **accounting** table: one row per outgoing action, with the actor's email and OIDC subject. The UI shows "sent by" labels from it, and *Message → Info* lists it.
- `wam_audit_log` is the **security** record of everything, including logins and failures.

Neither is ever sent to WhatsApp.

## Viewing, verifying and exporting

The **Audit log** page (admins only: side rail on desktop, or the ⋮ menu on the chat list) provides:

- Filtering by actor (exact) and action prefix (`message.`, `moderation.`).
- **Verify chain**, which calls `GET /api/admin/audit/verify` and returns `{ok, checked, broken_at, reason}`.
- **Export CSV**, which calls `GET /api/admin/audit.csv` with the same filters. Cells are escaped against formula injection.

Offline queries, using the `sqlite3` CLI on a copy:

```sql
SELECT datetime(ts/1000,'unixepoch'), actor, action, target, details
FROM wam_audit_log WHERE action LIKE 'moderation.%' ORDER BY id DESC LIMIT 50;

-- Who sent what, per staff member, last 30 days
SELECT actor, action, COUNT(*) FROM wam_outgoing_actions
WHERE created_at > (strftime('%s','now') - 30*86400) * 1000 GROUP BY 1, 2;
```

For stronger tamper evidence, periodically copy the latest `hash` somewhere outside the VM, such as a ticket or a log sink. Anyone who rewrites the whole chain would then also need to change that external copy.
