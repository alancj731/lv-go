-- Platform-wide settings an administrator can change without a redeploy.
-- Exactly one row: the singleton constraint makes "the settings" unambiguous and lets the
-- API read it without a WHERE clause or a seeded UUID to remember.
CREATE TABLE public.platform_settings (
    id boolean PRIMARY KEY DEFAULT true,
    recording_url_ttl_seconds integer NOT NULL DEFAULT 2592000,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT platform_settings_singleton CHECK (id),
    -- One minute is the shortest link worth issuing; 90 days is Supabase-signable and well
    -- past any reasonable playback window. A signed URL is unauthenticated for its whole
    -- lifetime, so the upper bound is a deliberate safety rail, not a technical limit.
    CONSTRAINT platform_settings_recording_ttl_check
        CHECK (recording_url_ttl_seconds BETWEEN 60 AND 7776000)
);

INSERT INTO public.platform_settings (id) VALUES (true)
ON CONFLICT (id) DO NOTHING;

-- Only the API reaches this table, through the service role, which bypasses RLS. Enabling
-- RLS with no policy therefore denies every direct client read, which is what we want:
-- platform configuration is not user data.
ALTER TABLE public.platform_settings ENABLE ROW LEVEL SECURITY;
