---
name: database-change
description: Change Supabase PostgreSQL schema, migrations, RLS policies, handwritten SQL, sqlc output, and pgx transaction behavior. Use for tables, columns, indexes, constraints, ownership policies, backend-go database queries, or database-backed billing and call state.
---

# Database change

Treat `supabase/migrations/` as the schema source of truth. Keep handwritten application queries in `backend-go/db/queries/`; let sqlc write Go code under `backend-go/internal/database/generated/`.

## Workflow

1. Inspect the latest migrations, affected queries, `backend-go/sqlc.yaml`, and calling Go code.
2. Plan changes affecting ownership, authentication, billing, call history, destructive constraints, or existing data.
3. Add a new timestamped migration. Assume checked-in migrations may already be applied; do not edit their history.
4. Define foreign keys, uniqueness, checks, indexes, nullability, timestamps, and deletion behavior deliberately.
5. Enable and test RLS for user-accessible tables. Bind policies to `auth.uid()` through the actual ownership path.
6. Update SQL in `backend-go/db/queries/`, run `pnpm db:generate`, and review generated method names, parameters, and nullability. Never edit generated files.
7. Validate locally with `pnpm exec supabase db reset` when Supabase is available, then run `go test ./...` from `backend-go/`.

## Preserve safety and domain rules

- Never run `supabase db reset --linked`.
- Require explicit user approval before running `pnpm supabase:push` against the linked remote database.
- Use numeric or decimal-safe types for money and an append-only ledger for auditable credit changes.
- Put balance updates, ledger records, and outbox events in one transaction. Protect retry paths with unique idempotency keys.
- Preserve immutable call snapshots and historical billing inputs.
- Index ownership columns, foreign keys, queue claim fields, and frequent status or time filters based on actual access paths.

Follow [backend-feature](../backend-feature/SKILL.md) for behavior around the schema. Follow [testing](../testing/SKILL.md) for test strategy.
