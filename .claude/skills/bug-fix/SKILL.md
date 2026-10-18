---
name: bug-fix
description: Reproduce, diagnose, fix, and verify a defect in any package without broad unrelated changes.
---

# Bug fix

## Workflow

1. Capture the reported behavior, expected behavior, and the narrowest reproduction available.
2. Trace the real execution path across UI, API, database, workers, and providers as needed. Inspect logs safely without exposing credentials or personal data.
3. Identify the root cause before editing. Distinguish the cause from downstream symptoms.
4. Add a regression test that fails for the defect when a suitable harness exists. If it does not, document a deterministic manual check.
5. Apply the smallest fix that preserves public contracts and data invariants.
6. Run the regression test, nearby tests, and the relevant typecheck/lint/build command.

## Guardrails

- Do not weaken authentication, RLS, ownership filters, validation, or idempotency to make the symptom disappear.
- Do not rewrite historical migrations to repair deployed data; use a new migration.
- Treat duplicate calls and duplicate charges as high-severity failures and verify retry behavior.
- Preserve unrelated work in a dirty tree.

Escalate to [database-change](../database-change/SKILL.md) if the fix changes schema, RLS, or generated queries, and to [testing](../testing/SKILL.md) for broader coverage work.
