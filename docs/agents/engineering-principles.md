# Engineering Principles

Standing requirements from the repo owner. They apply to every change, design discussion, grilling session, and review in this repo.

## Project profile

A small-to-medium backend (Go) that will be **publicly deployed** and **maintained long term**. Treat it as production software, not a prototype: anything exposed to the internet will be probed, and anything written today will be read and changed by someone else (or by you in a year).

## Priorities

Every change must weigh these three. The default order when they conflict is security > maintainability > extensibility, but **do not resolve a conflict silently**: ask the owner how to trade off, recommending this order, and afterwards state which trade-off you made and why.

1. **Security**
   - Treat all external input (request bodies, query params, headers, uploaded files, third-party responses) as untrusted: validate and bound it.
   - Authentication is JWT. Whether a new endpoint requires it is decided case by case: ask the owner when it is unclear, or decide yourself when it is obvious, and say which you chose. Whenever an endpoint is protected, enforce authorization too and check resource ownership, not just login state.
   - Never hard-code or log secrets, tokens, passwords, or personal data in code. Config comes from environment variables; keep `.env.example` current.
   - Use parameterized queries / the ORM, safe file paths (no traversal), and explicit error messages that don't leak internals.
   - Prefer well-maintained libraries over hand-rolled crypto or auth.
2. **Maintainability**
   - Keep the existing layering (routers -> controllers -> models/database) and naming conventions; don't bypass layers. Routers only do routing and parameter binding; business logic lives in `controllers/`.
   - Wrap third-party services (e.g. Resend) behind an interface so they can be swapped or faked.
   - Write clean code: small, focused functions and clear names. Comment only what the code alone cannot tell a reader (a non-obvious reason, an ordering constraint, a security boundary), and keep it brief. No comments that restate a name or narrate steps, tests included.
   - Handle and propagate errors explicitly; no silent failures.
   - Add or update tests for behavior changes, and update `api_document.md` when endpoints change.
   - `tests/api` and `tests/integration` serve different purposes and neither is primary: pick the one that fits the change, or both. Tests must never call real external services; always use a fake (e.g. never actually send mail).
   - Avoid clever or one-off patterns; match what the codebase already does unless there is a stated reason to change it.
3. **Extensibility**
   - Put new behavior behind clear seams (interfaces, config, separate modules) so adding a feature doesn't require editing unrelated code.
   - Avoid hard-coded values; avoid coupling features to each other.
   - Don't over-engineer: build for the next plausible requirement, not every imaginary one.

## Deployment facts and deferred work

- All production traffic goes through a **Caddy** reverse proxy with a plain proxy configuration: it does no rate limiting and sets no request-size limit.
- **Backend rate limiting and request-size limits are deliberately deferred** by the owner (to be implemented together later). Do not add them unless asked. When you add a high-abuse-risk endpoint (mail, upload, auth), mention that nothing enforces these limits yet so the gap stays visible.

## How agents should apply this

- When designing or grilling, raise security, maintainability, and extensibility implications as explicit questions rather than assuming them away.
- When a request would trade one of these away (e.g. a quick hack that skips validation), say so and propose the safer alternative before proceeding.
- Record hard-to-reverse trade-offs as ADRs in `docs/adr/`.
