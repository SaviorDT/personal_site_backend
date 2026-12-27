# Keep personal data and credentials out of logs

Logs are structured (`log/slog`), written to stdout and stderr, and collected by journald. They are read more widely and copied more easily than the database, so they must not become a second copy of user data. The rules:

- **The access log records the route template, never the real URL.** `/storage/share_file/:share_code` is logged as written. Real URLs carry credentials (Share Codes, verification tokens, OAuth codes) and file names.
- **Never log** email addresses, nicknames, passwords or hashes, tokens, cookies, request bodies, mail subjects or senders, file names, short-link keys or targets. Refer to a record by its database ID.
- **The client IP and user ID are the deliberate exception**, because an attack or a user's report cannot be investigated without them.
- **Errors passed to `slog` are redacted centrally**: MySQL messages are reduced to their number, file paths and URL queries are dropped, email addresses are masked. The message at the call site says what the user was doing. SQL is logged without its values.

## Considered options

- Logging the real path without the query string: still leaks Share Codes and file names.
- Leaving redaction to each call site: one forgotten place leaks, and MySQL's `Duplicate entry '...'` looks harmless in review.

## Consequences

The log can say that a user deleted a file, but not which one. Redaction only covers values of type `error`; anything put into a message or a string field is logged as is.
