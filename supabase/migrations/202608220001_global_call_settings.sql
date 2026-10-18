-- Administrators choose the OpenAI model and time limits used across the platform.
-- Calls read this singleton directly rather than copying the values into each call row.
ALTER TABLE public.platform_settings
    ADD COLUMN openai_model text NOT NULL DEFAULT 'gpt-5.6-luna',
    ADD COLUMN max_call_seconds integer NOT NULL DEFAULT 600,
    ADD COLUMN max_hold_seconds integer NOT NULL DEFAULT 120,
    ADD CONSTRAINT platform_settings_openai_model_check CHECK (
        openai_model IN ('gpt-5.6-luna', 'gpt-5.6-terra', 'gpt-5.6-sol')
    ),
    ADD CONSTRAINT platform_settings_max_call_check CHECK (
        max_call_seconds BETWEEN 30 AND 14400
    ),
    ADD CONSTRAINT platform_settings_max_hold_check CHECK (
        max_hold_seconds BETWEEN 0 AND max_call_seconds
    );
