---
name: fullstack-ui-feature
description: Build a user-facing feature spanning a Go backend contract and the Next.js application.
---

# Full-stack UI feature

## Workflow

1. Trace the user journey and inspect `architecture.md`, `web-nextjs/DESIGN.md`, the existing Next.js routes/components, and the relevant Go endpoint or use case.
2. Agree on the contract first: authenticated identity, request fields, response shape, errors, pagination, idempotency, and loading behavior.
3. Plan before implementation when the work changes schema, billing, call lifecycle, authentication, or multiple packages.
4. Implement and test the backend behavior. If schema or queries change, follow [database-change](../database-change/SKILL.md).
5. Implement the Next.js flow using the established component and data-fetching patterns. Send the Supabase access token to protected backend routes; never send service credentials to the browser.
6. Cover success, validation, unauthorized, empty, loading, error, and retry states as applicable.
7. Run focused backend tests plus the web package's actual typecheck, lint, test, and build scripts. Visually inspect the page at responsive sizes when it can run locally.

## Completion checks

- Ownership is enforced on the server and, where applicable, by RLS.
- API failures become useful user-facing states without leaking provider details.
- Forms have labels, keyboard support, clear validation, and safe double-submit behavior.
- Mutations that can place calls or spend credits are idempotent and clearly confirmed.
- UI follows `web-nextjs/DESIGN.md` rather than introducing a parallel design language.

For frontend-only details, see [ui-change](../ui-change/SKILL.md).
