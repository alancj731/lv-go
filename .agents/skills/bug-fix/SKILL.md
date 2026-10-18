---
name: bug-fix
description: Reproduce, diagnose, fix, and verify defects across the Go, Supabase, Next.js, and LiveKit packages. Use for reported bugs, regressions, incorrect behavior, duplicate calls or charges, and failures requiring root-cause analysis.
---

# Bug fix

## Workflow

1. Capture the reported behavior, expected behavior, and narrowest available reproduction.
2. Trace the real execution path across UI, API, database, workers, and providers as needed. Inspect logs without exposing credentials or personal data.
3. Identify the root cause before editing. Distinguish it from downstream symptoms.
4. Add a regression test that fails for the defect when a suitable harness exists. Otherwise, define a deterministic manual check.
5. Apply the smallest fix that preserves public contracts and data invariants.
6. Run the regression test, nearby tests, and relevant typecheck, lint, or build commands.

## Guardrails

- Do not weaken authentication, RLS, ownership filters, validation, or idempotency.
- Do not rewrite historical migrations to repair deployed data; add a new migration.
- Treat duplicate calls and duplicate charges as high-severity failures and verify retry behavior.
- Preserve unrelated work in a dirty tree.

Follow [database-change](../database-change/SKILL.md) when changing schema, RLS, or generated queries. Follow [testing](../testing/SKILL.md) for broader coverage work.
