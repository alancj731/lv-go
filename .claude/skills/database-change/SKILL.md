---
name: database-change
description: Change Supabase PostgreSQL schema, RLS policies, handwritten SQL, sqlc output, or pgx transaction behavior.
---

# Database change

The migration files in `supabase/migrations/` are the schema source of truth. Handwritten application queries live in `backend-go/db/queries/`; sqlc writes Go code under `backend-go/internal/database/generated/`.

## Workflow

1. Inspect the latest migrations, affected queries, `backend-go/sqlc.yaml`, and calling Go code.
2. Plan changes that affect ownership, authentication, billing, call history, destructive constraints, or existing data.
3. Add a new timestamped migration. Assume checked-in migrations may already be applied and do not edit their history.
4. Define foreign keys, uniqueness, checks, indexes, nullability, timestamps, and deletion behavior deliberately.
5. Enable and test RLS for user-accessible tables. Policies must bind rows to `auth.uid()` through the actual ownership path.
6. Update SQL in `backend-go/db/queries/`, run `pnpm db:generate`, and review generated method names, parameters, and nullability. Never hand-edit generated files.
7. Validate locally with `pnpm exec supabase db reset` when local Supabase is available, then run `go test ./...` from `backend-go/`.

## Safety and domain rules

- Never run `supabase db reset --linked`.
- `pnpm supabase:push` changes the linked remote database; require explicit user approval for that deployment step.
- Use numeric/decimal-safe types for money and an append-only ledger for auditable credit changes.
- Put balance updates, ledger records, and outbox events in one transaction and protect retry paths with unique idempotency keys.
- Preserve immutable call snapshots and historical billing inputs.
- Index ownership columns, foreign keys, queue claim fields, and frequent status/time filters based on actual access paths.

For behavior around the schema, also follow [backend-feature](../backend-feature/SKILL.md). For test strategy, see [testing](../testing/SKILL.md).
