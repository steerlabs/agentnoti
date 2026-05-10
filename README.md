# agentnoti

`agentnoti` is a tiny local-first notification CLI for AI agents.

The current agent-facing contract is intentionally small:

```json
{
  "to": ["default"],
  "plain": "The task finished successfully."
}
```

`to` is optional. When it is omitted, `agentnoti` sends to the config `default`.

## Usage

```bash
agentnoti send --json '{"plain":"Task complete."}'
agentnoti send --file payload.json
printf '{"to":["work"],"plain":"Build failed."}' | agentnoti send -
agentnoti test --to work
agentnoti setup
agentnoti setup email
agentnoti setup imessage
agentnoti setup macos
agentnoti status
agentnoti config path
agentnoti config check
```

Commands return compact JSON so agents can parse the result:

```json
{
  "ok": true,
  "sent": [
    {
      "to": "work",
      "provider": "slack.webhook"
    }
  ],
  "failed": []
}
```

## Config

Install locally from this repo:

```bash
go install ./cmd/agentnoti
```

Make sure Go's bin directory is on your `PATH`:

```bash
export PATH="$(go env GOPATH)/bin:$PATH"
```

For installed/global use, put config at:

```text
~/.config/agentnoti/config.toml
```

That path works no matter which directory an agent is running from.

Config lookup order:

1. `--config /path/to/config.toml`
2. `AGENTNOTI_CONFIG=/path/to/config.toml`
3. `$XDG_CONFIG_HOME/agentnoti/config.toml`
4. `~/.config/agentnoti/config.toml`
5. `./agentnoti.toml`

Use this to see the exact path and search order on your machine:

```bash
agentnoti config path
```

The easiest setup path is interactive:

```bash
agentnoti setup
agentnoti status
```

Setup writes config to `~/.config/agentnoti/config.toml` by default and stores
pasted secrets as `file:` references under `~/.config/agentnoti/secrets/`.

```toml
default = ["work"]

[[destinations]]
name = "work"
provider = "slack.webhook"
url = "env:SLACK_WEBHOOK_URL"

[[destinations]]
name = "phone"
provider = "telegram"
bot_token = "env:TELEGRAM_BOT_TOKEN"
chat_id = "123456789"

[[destinations]]
name = "discord"
provider = "discord.webhook"
url = "env:DISCORD_WEBHOOK_URL"

[[destinations]]
name = "email"
provider = "email.smtp"
host = "smtp.gmail.com"
port = 587
username = "you@example.com"
password = "file:/Users/you/.config/agentnoti/secrets/email-smtp-password"
from = "you@example.com"
to = ["you@example.com"]
tls = "auto"

[[destinations]]
name = "imessage"
provider = "imessage.imsg"
cli_path = "imsg"
to = ["+15555550123"]
service = "auto"
region = "US"

[[destinations]]
name = "macos"
provider = "macos.notification"

[[routes]]
name = "all"
to = ["work", "phone", "discord", "email", "imessage", "macos"]
```

Agents should reference destination or route names. Secrets live in config/env,
not in agent prompts.

## Remote mode for hosted agents

AgentNoti can also run as a thin client for a hosted notification service. This
keeps the agent-facing CLI exactly the same while letting the host own account
setup, bots, OAuth installs, encrypted credentials, retries, delivery logs, and
provider-specific rules.

```bash
AGENTNOTI_MODE=remote
AGENTNOTI_REMOTE_URL=https://api.example.com/agentnoti
AGENTNOTI_TOKEN=short-lived-scoped-token
AGENTNOTI_CONTEXT_JSON='{"agent_id":"agent-123","run_id":"run-456"}'

agentnoti send --plain "Task complete." --to work
agentnoti status
```

`AGENTNOTI_MODE=cloud` is accepted as an alias for `remote`. The default mode is
`auto`: if both `AGENTNOTI_REMOTE_URL` and `AGENTNOTI_TOKEN` are present,
AgentNoti uses the remote backend; otherwise it uses the local TOML config. If
only one remote variable is present, AgentNoti fails fast.

Remote mode never falls back to local delivery after a remote failure.

Hosted platforms should implement the small HTTP protocol in
[`docs/remote-backend.md`](docs/remote-backend.md). The remote server resolves
destination and route names for the authenticated user. Agents should not pass
webhook URLs, Slack tokens, SMTP passwords, phone numbers, or provider secrets.

## Providers

Built in providers:

- `slack.webhook`
- `discord.webhook`
- `telegram`
- `email.smtp`
- `imessage.imsg`
- `macos.notification`
- `webhook`

The architecture is deliberately adapter-based: the CLI parses `{to, plain}`,
config resolves named destinations, core fans out delivery, and providers own
platform-specific delivery details, chunking, and receipts.

In remote mode, provider setup is owned by the remote server. That server might
use managed providers such as `slack.app`, `discord.bot`, `telegram.bot`,
`whatsapp.business`, `email.managed`, or `in_app`, while local AgentNoti keeps
focusing on direct local providers.

### Email

`email.smtp` is the local-first email provider. It supports normal SMTP over
STARTTLS, implicit TLS on port 465, or no TLS for local relay servers.
For Gmail, use `smtp.gmail.com` with port `587` and TLS. For Fastmail, use
`smtp.fastmail.com` with port `465`. Both commonly require app-specific
passwords for SMTP clients.

### iMessage

`imessage.imsg` uses the external `imsg` CLI over JSON-RPC, the same lightweight
shape OpenClaw uses for native iMessage. On macOS, Messages must be signed in,
and the process running `agentnoti`/`imsg` may need Full Disk Access and
Automation permission.

### macOS

`macos.notification` posts a local Notification Center notification on the Mac
where `agentnoti` is running. It uses the built-in `osascript` command and
AppleScript Standard Additions, so there is no separate helper app to install.
The first test send may make macOS ask for notification permission for the app
running the CLI, such as Terminal, iTerm, or Codex.

## Project

- License: [MIT](LICENSE)
- Contributing: [CONTRIBUTING.md](CONTRIBUTING.md)
- Security reports: [SECURITY.md](SECURITY.md)
