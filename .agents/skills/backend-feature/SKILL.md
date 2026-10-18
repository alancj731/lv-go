---
name: backend-feature
description: Implement Go APIs, background workers, call orchestration, billing behavior, and external provider integrations in backend-go. Use for backend features involving Supabase authentication, pgx/sqlc persistence, LiveKit, telephony, payments, or call lifecycle behavior.
---

# Backend feature

Implement changes centered in `backend-go/`, including LiveKit or telephony orchestration that crosses into `livekit-agent-ts/`.

## Workflow

1. Read `architecture.md`, the affected Go packages, and relevant database queries.
2. Present a concise plan before changing authentication, billing, call state, public API contracts, or multiple packages.
3. Define observable behavior and add focused tests first when practical. Validate configuration or scaffolding directly.
4. Implement the smallest complete vertical slice:
   - validate transport input;
   - derive identity from the verified Supabase JWT;
   - orchestrate the use case in application code;
   - use sqlc/pgx for persistence;
   - isolate LiveKit, telephony, model, and payment APIs behind adapters.
5. Run focused Go tests, then run `go test ./...` from `backend-go/` when practical.

## Preserve invariants

- Scope every user-owned query to the authenticated user; never use request-supplied ownership as authorization.
- Use a `pgx` transaction for state changes that must succeed together. Keep billing ledger, credit balance, and outbox effects atomic.
- Make commands, webhooks, and workers idempotent. Claim queued work atomically and design for retries.
- Persist call-time snapshots where later edits must not change historical calls.
- Pass `context.Context` through boundaries and avoid leaking secrets or raw provider errors.
- Keep call statuses and transitions explicit and validated.

Follow [database-change](../database-change/SKILL.md) for persistence changes. Follow [fullstack-ui-feature](../fullstack-ui-feature/SKILL.md) for an accompanying UI.
