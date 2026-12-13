# Moderation

The built-in `moderation` hook checks live messages in the chats where it is switched on, and deletes risky ones for everyone.

## Choosing chats

Admins switch moderation on or off per chat with the **shield button** in the chat header. A green shield means it is on. Non-admins see the shield only when moderation is on, and can't change it. Each switch is audited as `moderation.chat_enabled` or `moderation.chat_disabled`.

Chats nobody has switched follow `moderation.scope`:
- `selected` (default): off.
- `groups`: on for every group.
- `all`: on for every chat.

The button only has an effect while the **Moderation** hook is on in **Settings → Hooks**. Switching it on needs a checker configured in `config.json` (an endpoint, a URL blocklist or a Safe Browsing key). It also sends one harmless test message to the model server, so a wrong endpoint or model name is reported straight away.

## Pipeline

Checks run in order. The first risky verdict wins.

1. **URL blocklist** (`url_blocklist`): local, instant, no network.
2. **Google Safe Browsing** (optional, `safe_browsing_api_key_env`): URL reputation for malware and phishing.
3. **Granite Guardian** (optional, `endpoint`): one call per entry in `risks`, for example `harm`, `profanity`, `social_bias`, `violence` or `jailbreak`.

Links are extracted from the text with or without a scheme (`evil.xyz/login` counts). Domains in `url_allowlist` are skipped.

## When a message is flagged

| Situation | What happens | Audit entries |
| --- | --- | --- |
| `action: "flag"` | Staff see a toast | `moderation.flagged` |
| Number is group admin | Message deleted for everyone, optional `notice_text` posted | `moderation.flagged`, `message.revoke` (actor `hook:moderation`), `moderation.revoked` |
| Number is **not** group admin | Staff alerted; WhatsApp does not allow deleting others' messages | `moderation.flagged`, `moderation.flagged_no_admin` |
| Model unreachable, `fail_mode: open` | Message left alone | `moderation.error` |
| Model unreachable, `fail_mode: closed` | Staff alerted for manual review | `moderation.error`, `moderation.review` |

Audit details hold the category, score, checker, sender, the text's SHA-256 and the URL hosts. The raw text is not copied into the audit log; it stays in `wam_messages`.

> **Make the shared number an admin** of every group you want moderated. Without admin rights, moderation can only alert.

## Running Granite Guardian

Granite Guardian needs roughly 3–6 GB of RAM even when quantised, so it **will not fit on the e2-micro**. Run it on a separate machine reachable from the VM: a larger VM, a GPU box, or on-prem.

### Ollama

```bash
ollama pull granite3-guardian:2b      # or granite3-guardian:8b
OLLAMA_HOST=0.0.0.0 ollama serve
```

```json
"moderation": {
  "enabled": true,
  "provider": "ollama",
  "endpoint": "http://10.0.0.5:11434",
  "model": "granite3-guardian:2b",
  "risks": ["harm", "profanity", "social_bias"]
}
```

The Ollama adapter sends the risk name as the system prompt and reads the model's `Yes`/`No` answer (score 1 or 0).

### vLLM (OpenAI-compatible)

```bash
vllm serve ibm-granite/granite-guardian-3.3-8b --port 8000
```

```json
"moderation": {
  "enabled": true,
  "provider": "openai",
  "endpoint": "http://10.0.0.5:8000",
  "model": "ibm-granite/granite-guardian-3.3-8b",
  "risks": ["harm", "profanity"],
  "threshold": 0.6
}
```

The OpenAI adapter passes the risk through `chat_template_kwargs.guardian_config.risk_name` and requests logprobs, so the score is a probability (P(yes) / (P(yes) + P(no))) and `threshold` is meaningful.

Keep the model server on a private network or behind auth (`api_key_env`), because message text is sent to it.

## Swapping providers

Implement `moderation.WamModerator`:

```go
type WamModerator interface {
    WamAssess(ctx context.Context, text string, urls []string) (WamVerdict, error)
}
```

Build the hook with `hooks/moderation.WamNew(cfg, yourModerator)`. A `moderation.WamChain` combines several checkers. watsonx.ai or any other HTTP model fits behind this interface.
