---
name: ui-change
description: Implement a Next.js visual, responsive, accessibility, or interaction change without changing the backend contract.
---

# UI change

`web-nextjs/DESIGN.md` is the design authority for the web application.

## Workflow

1. Read the relevant part of `web-nextjs/DESIGN.md` and inspect nearby routes, components, tokens, and patterns.
2. Identify every affected state: default, hover/focus, loading, empty, validation, error, disabled, success, and responsive layouts as relevant.
3. Reuse established primitives and tokens. Keep route components focused and extract reusable behavior only when it has a real second use or improves clarity.
4. Preserve semantic HTML, visible focus, keyboard access, labels, useful error association, and sufficient contrast.
5. Add or update interaction tests when a configured harness exists. Do not add artificial tests for a purely static styling edit.
6. Run the web package's actual lint, typecheck, test, and build scripts that exist in the repository.
7. If the app can run, inspect the changed screen at mobile and desktop widths and capture a screenshot when it materially helps review.

Do not expose Supabase service-role, LiveKit, telephony, model-provider, or payment secrets in client code. If the API contract must change, switch to [fullstack-ui-feature](../fullstack-ui-feature/SKILL.md).
