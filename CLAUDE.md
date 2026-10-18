# AI Outbound Calling Platform — Repository Guide

This repository contains a user-owned AI outbound calling platform. A user manages contacts, chooses a voice, launches calls, and is billed for usage. Contacts may be people or businesses such as restaurants and clinics.

## Working agreement

1. Inspect the affected package and its current conventions before changing it.
2. Propose a short plan before high-impact changes involving schema, authentication, billing, call lifecycle, public APIs, or multiple packages.
3. Add or update tests for behavioral changes. Documentation, configuration, and scaffolding changes should be validated directly rather than given artificial tests.
4. Make the smallest complete change and preserve unrelated user work in the working tree.
5. Run the narrowest relevant checks first, followed by broader checks when practical.

Use the repository skills when the task matches:

- [Backend feature](.claude/skills/backend-feature/SKILL.md)
- [Bug fix](.claude/skills/bug-fix/SKILL.md)
- [Database change](.claude/skills/database-change/SKILL.md)
- [Full-stack UI feature](.claude/skills/fullstack-ui-feature/SKILL.md)
- [Testing](.claude/skills/testing/SKILL.md)
- [UI change](.claude/skills/ui-change/SKILL.md)

## Project map

- `backend-go/`: Go API and background workers. PostgreSQL access uses `pgx` through sqlc-generated code.
- `supabase/`: Supabase configuration and ordered PostgreSQL migrations, including RLS policies.
- `web-nextjs/`: Next.js App Router web application. `web-nextjs/DESIGN.md` is the UI design authority.
- `livekit-agent-ts/`: TypeScript LiveKit voice agent and realtime call integration.
- `android-app/`: planned Android client; treat details as provisional until it is scaffolded.

Do not assume a package, test runner, or service exists merely because it appears in the architecture. Confirm it in the working tree first.

## Sources of truth

- Product boundaries and system design: `architecture.md`
- Database schema and policies: `supabase/migrations/`
- Handwritten application SQL: `backend-go/db/queries/`
- sqlc configuration: `backend-go/sqlc.yaml`
- Generated database code: `backend-go/internal/database/generated/` — never edit manually
- Web visual and interaction rules: `web-nextjs/DESIGN.md`
- Setup and developer commands: `README.md`

If prose conflicts with an executable migration or checked-in configuration, call out the discrepancy and resolve it deliberately.

## Common commands

Run root commands from the repository root unless noted otherwise.

```bash
pnpm install
pnpm supabase:link
pnpm supabase:push
pnpm exec supabase start
pnpm exec supabase db reset
pnpm db:generate
pnpm build
pnpm lint
pnpm typecheck
```

Run Go checks from `backend-go/`:

```bash
go test ./...
```

Use the root scripts rather than inventing package-specific commands. Some clients are still being scaffolded, so a root command may intentionally skip a package that has no implementation yet.

## Database workflow

For a schema or RLS change:

1. Add a new ordered migration under `supabase/migrations/`. Do not rewrite a migration that may already have been applied remotely.
2. Validate locally with Supabase when available. `pnpm exec supabase db reset` is local-only; never add `--linked`.
3. Update SQL in `backend-go/db/queries/`.
4. Run `pnpm db:generate` and review the generated Go API.
5. Run `go test ./...` from `backend-go/`.

`pnpm supabase:push` mutates the linked remote database. Run it only when the user explicitly asks to deploy or approve the remote migration.

## Data and security rules

- Authenticate API requests with a verified Supabase JWT and derive the user ID from its subject. Never trust a `user_id` supplied in a request body or query string.
- Scope all user-owned reads and writes by `user_id`, and enforce the same ownership with RLS where clients can access Supabase directly.
- Keep the Supabase service-role key and telephony, LiveKit, model-provider, and payment credentials on trusted servers only.
- Never commit secrets or print secret values in logs, tests, examples, or command output.
- Store immutable call-time snapshots for details that must survive later edits, such as destination, voice, prompt/script, and pricing inputs.
- Keep credit debits, billing ledger entries, and related outbox events in one PostgreSQL transaction. Use idempotency keys for retries and webhook processing.
- Workers must claim jobs atomically and tolerate retries without placing duplicate calls or charging twice.

## Backend conventions

- Pass `context.Context` through request, database, and provider boundaries.
- Prefer sqlc-generated query methods and `pgx` transactions over ad hoc SQL in handlers.
- Keep transport validation, application orchestration, and provider adapters separate enough to test independently.
- Return stable, documented errors without leaking provider responses or secrets.
- Treat call state transitions as a constrained state machine, not arbitrary string updates.

## Frontend conventions

- Follow `web-nextjs/DESIGN.md` for layout, components, color, typography, and interaction decisions.
- Use Supabase Auth for the user session and send its access token to authenticated backend endpoints.
- Do not expose service-role or provider credentials to browser code.
- Include accessible labels and keyboard behavior plus loading, empty, error, and responsive states.
- When the app can run locally, inspect the changed UI in the browser and capture a screenshot for visual verification when useful.

## Testing expectations

- Behavioral changes need tests at the closest useful layer.
- Go: run focused package tests, then `go test ./...` when practical.
- Database: validate migrations and RLS locally; test ownership boundaries and transaction behavior.
- TypeScript/Next.js/LiveKit: use the scripts and test framework actually present in that package.
- Do not claim coverage from a test harness that has not been scaffolded. Record what was and was not run.

## Git hygiene

- The normal base branch is `dev`.
- Preserve unrelated edits and untracked files.
- Do not use destructive resets, forced pushes, broad cleanup commands, or rewrite shared history.
- Review `git diff --check` and the scoped diff before handing work back.
