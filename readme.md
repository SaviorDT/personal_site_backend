Use `go mod tidy` to install dependencies and use `air` to run and it will hot reload.

First time use:
1. Setup .env

## Logs

The server writes one JSON entry per line: errors to stderr, everything else to stdout. `LOG_LEVEL` and `LOG_FORMAT` change this (see `.env.example`). What may be logged is decided in `docs/adr/0003-keep-personal-data-out-of-logs.md`.

With Docker's `journald` log driver:

```bash
# Errors only
journalctl CONTAINER_NAME=<container> -p err -o cat | jq

# Everything about one request; the ID is in the X-Request-ID response header
journalctl CONTAINER_NAME=<container> -o cat | jq -R 'fromjson? | select(.request_id == "<id>")'

# Failed logins today
journalctl CONTAINER_NAME=<container> --since today -o cat | jq -R 'fromjson? | select(.event == "auth.login_failed")'
```
