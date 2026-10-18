-- Snapshot the policy on each call. Existing (including in-flight) calls keep
-- their original accounting; only calls inserted after this migration opt in.
ALTER TABLE public.calls
    ADD COLUMN billing_policy text NOT NULL DEFAULT 'connected',
    ADD COLUMN human_confirmed_at timestamptz,
    ADD CONSTRAINT calls_billing_policy_check
        CHECK (billing_policy IN ('connected', 'confirmed_human')),
    ADD CONSTRAINT calls_human_confirmed_check CHECK (
        human_confirmed_at IS NULL OR
        (answered_at IS NOT NULL AND human_confirmed_at >= answered_at)
    );

ALTER TABLE public.calls ALTER COLUMN billing_policy SET DEFAULT 'confirmed_human';

COMMENT ON COLUMN public.calls.answered_at IS 'SIP connection time, including machines; not proof of a live person.';
COMMENT ON COLUMN public.calls.human_confirmed_at IS 'First backend receipt of a trusted live-person confirmation; billing starts here under confirmed_human policy.';
