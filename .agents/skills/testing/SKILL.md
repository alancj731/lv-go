---
name: testing
description: Add or improve focused tests for Go, Supabase PostgreSQL, Next.js, and LiveKit TypeScript behavior. Use for regression coverage, authorization and RLS checks, transaction or idempotency tests, worker behavior, UI interactions, and test strategy.
---

# Testing

Use the test framework actually present in the affected package. Do not invent commands or claim coverage from an unscaffolded harness.

## Strategy

1. State the behavior or invariant and choose the lowest layer that proves it reliably.
2. For a regression, make the test fail for the original defect before applying the fix when practical.
3. Keep fixtures minimal and deterministic. Avoid real provider calls, timing-sensitive sleeps, shared remote databases, and secret-dependent tests.
4. Test observable outcomes instead of implementation details.
5. Run focused tests first, then the broader package suite and relevant lint, typecheck, or build checks.

## Cover relevant areas

- Go: validation, authorization, orchestration, state transitions, transactions, idempotency, worker claims, and adapter error mapping.
- Database: migration application, constraints, RLS ownership boundaries, query semantics, ledger or outbox atomicity, and concurrent claims.
- Next.js: critical component states and user interactions with configured test tools; use browser-level checks for important flows when available.
- LiveKit TypeScript: event handling, tool input validation, retries, and provider adapters with fakes.

Use `cd backend-go && go test ./...` as the broad Go check. Root `pnpm lint`, `pnpm typecheck`, and `pnpm build` cover only packages wired into those scripts; inspect `package.json` before relying on them.

Document skipped checks and the exact missing prerequisite. Validate documentation, formatting, configuration, and scaffolding directly without artificial tests.
