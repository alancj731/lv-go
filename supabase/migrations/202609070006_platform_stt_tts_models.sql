-- Make the speech-to-text and text-to-speech models platform-wide settings, matching how
-- the voice LLM model and call-time limits already override each agent version at dispatch.
-- Providers stay on the agent version: Deepgram STT and ElevenLabs TTS are fixed, and the
-- TTS provider is coupled to the selected voice by existing triggers. Only the model name
-- is administrator-configurable, and these are plain provider model names rather than
-- OpenRouter vendor/model slugs.
ALTER TABLE public.platform_settings
    ADD COLUMN stt_model text NOT NULL DEFAULT 'nova-3',
    ADD COLUMN tts_model text NOT NULL DEFAULT 'eleven_flash_v2_5',
    ADD CONSTRAINT platform_settings_stt_model_check CHECK (
        char_length(stt_model) BETWEEN 1 AND 200
    ),
    ADD CONSTRAINT platform_settings_tts_model_check CHECK (
        char_length(tts_model) BETWEEN 1 AND 200
    );
