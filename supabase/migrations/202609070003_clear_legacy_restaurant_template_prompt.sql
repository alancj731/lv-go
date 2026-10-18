WITH candidates AS (
    SELECT
        a.id AS agent_id,
        a.user_id,
        av.first_message,
        av.language,
        av.max_call_seconds,
        av.max_hold_seconds,
        av.allow_voicemail,
        av.allow_transfer,
        av.allow_alternative_time,
        av.llm_provider,
        av.llm_model,
        av.stt_provider,
        av.stt_model,
        av.tts_provider,
        av.tts_model,
        av.default_voice_id,
        av.provider_config,
        (
            SELECT coalesce(max(existing.version_number), 0) + 1
            FROM public.agent_versions existing
            WHERE existing.agent_id = a.id
        ) AS next_version_number
    FROM public.agents a
    JOIN public.agent_versions av ON av.id = a.active_version_id
    WHERE a.template_kind = 'restaurant_booking'
      AND a.archived_at IS NULL
      AND av.system_prompt = $legacy_prompt$<Information Use Guide>
Your objective for this call is the instructions field in the call context. Follow it precisely and treat it as the reason for the call. The destination is who you are calling; caller context describes who you represent.
State the purpose promptly, use only the facts and authority supplied in the call context, and work toward the objective. Ask only for information needed to complete it. If the objective is completed or clearly cannot be completed, state the outcome briefly and end the call.
</Information Use Guide>$legacy_prompt$
), published AS (
    INSERT INTO public.agent_versions (
        id,
        agent_id,
        user_id,
        version_number,
        system_prompt,
        first_message,
        language,
        max_call_seconds,
        max_hold_seconds,
        allow_voicemail,
        allow_transfer,
        allow_alternative_time,
        llm_provider,
        llm_model,
        stt_provider,
        stt_model,
        tts_provider,
        tts_model,
        default_voice_id,
        provider_config
    )
    SELECT
        gen_random_uuid(),
        agent_id,
        user_id,
        next_version_number,
        '',
        first_message,
        language,
        max_call_seconds,
        max_hold_seconds,
        allow_voicemail,
        allow_transfer,
        allow_alternative_time,
        llm_provider,
        llm_model,
        stt_provider,
        stt_model,
        tts_provider,
        tts_model,
        default_voice_id,
        provider_config
    FROM candidates
    RETURNING id, agent_id, user_id
)
UPDATE public.agents a
SET active_version_id = published.id,
    updated_at = now()
FROM published
WHERE a.id = published.agent_id
  AND a.user_id = published.user_id;
