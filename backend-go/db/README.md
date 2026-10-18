# Database

Supabase Postgres is the source of truth for the outbound-calling platform. The
schema uses direct user ownership; there are no organization or membership
tables.

## Files

- `../../supabase/migrations/` is the immutable migration history applied by
  the Supabase CLI.
- `queries/` contains handwritten SQL compiled by sqlc.

## Workflow

From the repository root:

```sh
pnpm supabase:link
pnpm supabase:push --dry-run
pnpm supabase:push
pnpm db:generate
```

Use `pnpm exec supabase migration new <name>` for changes. The repository
scripts load the hosted project credentials from the ignored root `.env` file.

Do not edit a migration after it has been applied. Create and review a new
migration, preview it with `pnpm supabase:push --dry-run`, apply it to Supabase
Cloud, and then regenerate the sqlc package. sqlc is pinned as a Go tool
dependency in `backend-go/go.mod`; no global installation is required.
