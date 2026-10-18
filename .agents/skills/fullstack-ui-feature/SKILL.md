---
name: fullstack-ui-feature
description: Build user-facing features spanning a Go backend contract and the Next.js application. Use when a web flow requires new or changed APIs, authenticated data, Supabase schema or queries, call actions, billing behavior, or coordinated backend and UI work.
---

# Full-stack UI feature

## Workflow

1. Trace the user journey. Inspect `architecture.md`, `web-nextjs/DESIGN.md`, existing Next.js routes and components, and the relevant Go endpoint or use case.
2. Define the contract first: authenticated identity, request fields, response shape, errors, pagination, idempotency, and loading behavior.
3. Plan before changing schema, billing, call lifecycle, authentication, or multiple packages.
4. Implement and test backend behavior. Follow [database-change](../database-change/SKILL.md) when changing schema or queries.
5. Implement the Next.js flow with established component and data-fetching patterns. Send the Supabase access token to protected backend routes; never send service credentials to the browser.
6. Cover success, validation, unauthorized, empty, loading, error, and retry states as applicable.
7. Run focused backend tests and the web package's configured typecheck, lint, test, and build scripts. Visually inspect responsive layouts when the page can run locally.

## Complete the feature

- Enforce ownership on the server and, where applicable, with RLS.
- Convert API failures into useful user-facing states without leaking provider details.
- Give forms labels, keyboard support, clear validation, and safe double-submit behavior.
- Make mutations that can place calls or spend credits idempotent and clearly confirmed.
- Follow `web-nextjs/DESIGN.md` instead of introducing a parallel design language.

Follow [ui-change](../ui-change/SKILL.md) for frontend-specific details.
