# AgentNoti Remote Backend Protocol

AgentNoti is local-first. Remote mode lets a hosted agent platform keep the same
CLI contract while resolving destinations, routes, credentials, delivery, retries,
and provider setup on its own server.

The agent-facing command does not change:

```bash
agentnoti send --plain "Task complete." --to work
agentnoti send --json '{"to":["urgent"],"plain":"Build failed."}'
agentnoti status
agentnoti test --to work
```

## Environment

Hosted platforms should inject these variables into their agent runtime:

```bash
AGENTNOTI_MODE=remote
AGENTNOTI_REMOTE_URL=https://api.example.com/agentnoti
AGENTNOTI_TOKEN=short-lived-scoped-token
AGENTNOTI_CONTEXT_JSON='{"agent_id":"agent-123","run_id":"run-456"}'
```

`AGENTNOTI_MODE=cloud` is accepted as an alias for `remote`.

The default mode is `auto`:

1. If both `AGENTNOTI_REMOTE_URL` and `AGENTNOTI_TOKEN` are present, remote mode
   is used.
2. If neither is present, local TOML config is used.
3. If only one is present, AgentNoti fails fast.

Remote mode never falls back to local delivery after a remote failure.

## Authentication

AgentNoti sends the token as a bearer token:

```http
Authorization: Bearer <AGENTNOTI_TOKEN>
```

The token should be scoped by the hosting platform to the current user, agent,
workspace, and/or run. The token should be short-lived and should not contain
provider credentials.

## Send

```http
POST /v1/send
Accept: application/json, application/problem+json
Content-Type: application/json
Authorization: Bearer <token>
```

Request:

```json
{
  "version": "v1",
  "request": {
    "to": ["work"],
    "plain": "Task complete."
  },
  "context": {
    "agent_id": "agent-123",
    "run_id": "run-456"
  }
}
```

`request` is the same small notification request agents use locally. `to` is
optional; when omitted, the remote server should use the authenticated user's
default route.

Response:

```json
{
  "ok": true,
  "sent": [
    {
      "to": "work",
      "provider": "slack.app",
      "id": "delivery-123"
    }
  ],
  "failed": []
}
```

If delivery partially fails, return `ok: false` with successful deliveries in
`sent` and per-destination failures in `failed`.

## Status

```http
GET /v1/status
Accept: application/json, application/problem+json
Authorization: Bearer <token>
```

Response:

```json
{
  "ok": true,
  "service": "Example Cloud",
  "default": ["work"],
  "destinations": [
    {
      "name": "work",
      "provider": "slack.app",
      "status": "ok"
    }
  ],
  "routes": [
    {
      "name": "urgent",
      "to": ["work", "phone"]
    }
  ]
}
```

Status responses must not include secrets, raw webhooks, tokens, SMTP passwords,
phone numbers that the user has not already chosen to display, or other sensitive
provider config.

## Errors

For non-2xx responses, hosts may return:

- `application/problem+json`
- `{"error":"..."}`
- `{"message":"..."}`
- plain text

AgentNoti prefers RFC 9457 problem `detail`, then problem `title`, then the
legacy JSON fields above.

## Provider IDs

Remote providers can use local provider IDs when they represent BYO user
credentials:

- `slack.webhook`
- `discord.webhook`
- `telegram`
- `email.smtp`
- `webhook`

Managed cloud providers should use explicit IDs:

- `slack.app`
- `discord.bot`
- `telegram.bot`
- `whatsapp.business`
- `email.managed`
- `in_app`

Agents should not depend on provider IDs. Agents should use destination and route
names.
