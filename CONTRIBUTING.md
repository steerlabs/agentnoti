# Contributing

Thanks for helping improve AgentNoti.

## Development

Requirements:

- Go 1.22 or newer
- A patched Go toolchain for releases and CI

Run the checks before opening a pull request:

```bash
go test ./...
go vet ./...
gofmt -w .
```

## Pull Requests

- Keep changes focused.
- Add or update tests for behavior changes.
- Do not commit local config, webhook URLs, tokens, passwords, phone numbers, or other secrets.
- Use `agentnoti.example.toml` for examples.

## Security

Please do not open a public issue for security problems. See `SECURITY.md`.
