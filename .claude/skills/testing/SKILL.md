---
name: testing
description: Add or improve focused tests for Go, Supabase PostgreSQL, Next.js, or LiveKit TypeScript behavior.
---

# Testing

Use the test framework that is actually present in the affected package. Do not invent commands or claim coverage from an unscaffolded harness.

## Strategy

1. State the behavior or invariant under test and choose the lowest layer that proves it reliably.
2. For a regression, make the test fail for the original defect before applying the fix when practical.
3. Keep fixtures minimal and deterministic. Avoid real provider calls, timing-sensitive sleeps, shared remote databases, and secret-dependent tests.
4. Test observable outcomes rather than implementation details.
5. Run focused tests first, then the broader package suite and relevant lint/typecheck/build checks.

## Areas to cover

- Go: validation, authorization, use-case orchestration, state transitions, transactions, idempotency, worker claims, and adapter error mapping.
- Database: migration application, constraints, RLS ownership boundaries, query semantics, ledger/outbox atomicity, and concurrent claims.
- Next.js: critical component states and user interactions using the test tools already configured; use browser-level checks for important flows when available.
- LiveKit TypeScript: event handling, tool input validation, retries, and provider adapters with fakes.

`cd backend-go && go test ./...` is the current broad Go check. Root `pnpm lint`, `pnpm typecheck`, and `pnpm build` cover only packages wired into those scripts; inspect `package.json` before relying on them.

Document skipped checks and the exact missing prerequisite. Documentation, formatting, configuration, and scaffolding changes may be validated directly without artificial tests.
