---
name: ui-change
description: Implement Next.js visual, responsive, accessibility, and interaction changes without altering the backend contract. Use for pages, components, forms, layouts, design-system work, loading and error states, or browser-based visual verification in web-nextjs.
---

# UI change

Treat `web-nextjs/DESIGN.md` as the web design authority.

## Workflow

1. Read the relevant design guidance and inspect nearby routes, components, tokens, and patterns.
2. Identify affected states: default, hover or focus, loading, empty, validation, error, disabled, success, and responsive layouts as relevant.
3. Reuse established primitives and tokens. Extract reusable behavior only when it has a real second use or improves clarity.
4. Preserve semantic HTML, visible focus, keyboard access, labels, useful error association, and sufficient contrast.
5. Add or update interaction tests when a configured harness exists. Do not add artificial tests for a static styling edit.
6. Run the web package's configured lint, typecheck, test, and build scripts.
7. When the app can run, inspect mobile and desktop widths and capture a screenshot when it materially helps review.

Do not expose Supabase service-role, LiveKit, telephony, model-provider, or payment secrets in client code. Follow [fullstack-ui-feature](../fullstack-ui-feature/SKILL.md) when the API contract must change.
