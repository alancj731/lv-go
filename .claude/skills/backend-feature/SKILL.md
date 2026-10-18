---
name: backend-feature
description: Implement Go APIs, workers, call orchestration, billing behavior, or external provider integrations.
---

# Backend feature

Use this workflow for changes centered in `backend-go/`, including LiveKit or telephony orchestration that crosses into `livekit-agent-ts/`.

## Workflow

1. Read `architecture.md`, the affected Go packages, and the relevant database queries before designing the change.
2. For changes to authentication, billing, call state, public API contracts, or multiple packages, present a concise plan before implementation.
3. Define the observable behavior and add focused tests first when practical. Do not create artificial tests for configuration or scaffolding.
4. Implement the smallest complete vertical slice:
   - validate transport input;
   - derive identity from the verified Supabase JWT;
   - orchestrate the use case in application code;
   - use sqlc/pgx for persistence;
   - isolate LiveKit, telephony, model, and payment APIs behind adapters.
5. Run focused Go tests and then `go test ./...` from `backend-go/` when practical.

## Invariants

- Never accept request-supplied ownership as authorization. Every user-owned query must be scoped to the authenticated user.
- Use a `pgx` transaction for state changes that must succeed together. Billing ledger, credit balance, and outbox effects must not drift apart.
- Make commands, webhook handlers, and workers idempotent. Claim queued work atomically and design for retries.
- Persist call-time snapshots where later edits must not change historical calls.
- Pass `context.Context` through boundaries and avoid leaking secrets or raw provider errors.
- Keep call statuses and transitions explicit and validated.

If persistence changes are required, follow [database-change](../database-change/SKILL.md). For an accompanying UI, follow [fullstack-ui-feature](../fullstack-ui-feature/SKILL.md).
