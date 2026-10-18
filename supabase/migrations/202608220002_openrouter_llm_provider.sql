-- Route platform-wide LLM traffic through OpenRouter. Keep provider and model generic so
-- another provider can be added later without another provider-specific column rename.
ALTER TABLE public.platform_settings
    DROP CONSTRAINT platform_settings_openai_model_check;

ALTER TABLE public.platform_settings
    RENAME COLUMN openai_model TO llm_model;

ALTER TABLE public.platform_settings
    ADD COLUMN llm_provider text NOT NULL DEFAULT 'openrouter',
    ALTER COLUMN llm_model SET DEFAULT 'openai/gpt-4.1-mini';

-- The previous values were internal OpenAI labels rather than OpenRouter model slugs.
UPDATE public.platform_settings
SET llm_model = 'openai/gpt-4.1-mini';

ALTER TABLE public.platform_settings
    ADD CONSTRAINT platform_settings_llm_provider_check CHECK (
        llm_provider = 'openrouter'
    ),
    ADD CONSTRAINT platform_settings_llm_model_check CHECK (
        char_length(llm_model) BETWEEN 3 AND 200
        AND llm_model ~ '^[a-z0-9][a-z0-9._~-]*/[a-z0-9][a-z0-9._~:-]*$'
    );
