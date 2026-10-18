-- name: GetPlatformSettings :one
SELECT * FROM platform_settings WHERE id;

-- name: UpdatePlatformSettings :one
UPDATE platform_settings
SET recording_url_ttl_seconds = sqlc.arg(recording_url_ttl_seconds),
    llm_provider = sqlc.arg(llm_provider),
    voice_llm_model = sqlc.arg(voice_llm_model),
    analyze_llm_model = sqlc.arg(analyze_llm_model),
    stt_model = sqlc.arg(stt_model),
    tts_model = sqlc.arg(tts_model),
    max_call_seconds = sqlc.arg(max_call_seconds),
    max_hold_seconds = sqlc.arg(max_hold_seconds),
    updated_at = now()
WHERE id
RETURNING *;

-- name: GetAnalysisModelSettings :one
SELECT llm_provider, analyze_llm_model
FROM platform_settings
WHERE id;
