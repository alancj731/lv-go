-- Voice generation and post-call analysis have different latency and capability needs.
-- Preserve the currently selected model as the initial value for both global roles.
ALTER TABLE public.platform_settings
    DROP CONSTRAINT platform_settings_llm_model_check;

ALTER TABLE public.platform_settings
    RENAME COLUMN llm_model TO voice_llm_model;

ALTER TABLE public.platform_settings
    ADD COLUMN analyze_llm_model text;

UPDATE public.platform_settings
SET analyze_llm_model = voice_llm_model;

ALTER TABLE public.platform_settings
    ALTER COLUMN voice_llm_model SET DEFAULT 'openai/gpt-4.1-mini',
    ALTER COLUMN analyze_llm_model SET DEFAULT 'openai/gpt-4.1-mini',
    ALTER COLUMN analyze_llm_model SET NOT NULL,
    ADD CONSTRAINT platform_settings_voice_llm_model_check CHECK (
        char_length(voice_llm_model) BETWEEN 3 AND 200
        AND voice_llm_model ~ '^[a-z0-9][a-z0-9._~-]*/[a-z0-9][a-z0-9._~:-]*$'
    ),
    ADD CONSTRAINT platform_settings_analyze_llm_model_check CHECK (
        char_length(analyze_llm_model) BETWEEN 3 AND 200
        AND analyze_llm_model ~ '^[a-z0-9][a-z0-9._~-]*/[a-z0-9][a-z0-9._~:-]*$'
    );
