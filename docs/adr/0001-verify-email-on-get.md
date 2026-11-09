# Verification Link verifies on a plain GET

`GET /auth/verify` marks the User Verified as soon as it is requested, with no confirmation step. Mail scanners that pre-fetch links can therefore verify an account whose owner never clicked, for example when someone registers with another person's address. We accepted this because Verified currently gates nothing, and a two-step flow (a button that sends a POST) would cost frontend work.

## Consequences

Until verification becomes two-step, **Verified must not be used as a trust anchor**: not for account linking, password reset, or unlocking features. Moving to a two-step flow later means existing Verified flags can no longer be trusted, so they would need to be reset.

## Considered options

- Two-step confirmation (the link opens a page, a button sends a POST): the usual defence against pre-fetching, and the more rigorous option. Rejected for now for cost.
- One-time tokens: rejected, because a scanner would use the token up and the real user would fail.
