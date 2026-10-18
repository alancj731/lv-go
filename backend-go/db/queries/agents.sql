-- name: UpsertVoice :one
INSERT INTO voices (
    id, provider, provider_voice_id, display_name, description,
    supported_locales, style_tags, preview_url, compatible_models,
    capabilities, status, synced_at
) VALUES (
    sqlc.arg(id), sqlc.arg(provider), sqlc.arg(provider_voice_id),
    sqlc.arg(display_name), sqlc.narg(description), sqlc.arg(supported_locales),
    sqlc.arg(style_tags), sqlc.narg(preview_url), sqlc.arg(compatible_models),
    convert_from(sqlc.arg(capabilities), 'UTF8')::jsonb, 'active', now()
)
ON CONFLICT (provider, provider_voice_id) DO UPDATE SET
    display_name = EXCLUDED.display_name,
    description = EXCLUDED.description,
    supported_locales = EXCLUDED.supported_locales,
    style_tags = EXCLUDED.style_tags,
    preview_url = EXCLUDED.preview_url,
    compatible_models = EXCLUDED.compatible_models,
    capabilities = EXCLUDED.capabilities,
    status = 'active',
    synced_at = now()
RETURNING *;

-- name: ListVoices :many
SELECT * FROM voices
WHERE status = 'active'
  AND (sqlc.narg(provider)::text IS NULL OR provider = sqlc.narg(provider)::text)
  AND (
      sqlc.narg(locale)::text IS NULL OR
      ARRAY[sqlc.narg(locale)::text] <@ supported_locales
  )
ORDER BY provider, display_name, id;

-- name: GetVoice :one
SELECT * FROM voices WHERE id = $1 AND status = 'active';

-- name: GetDefaultCallingTemplateVoice :one
SELECT * FROM voices
WHERE provider = 'elevenlabs' AND status = 'active'
ORDER BY
    (provider_voice_id = sqlc.arg(preferred_voice_id)) DESC,
    (lower(display_name) = 'elise') DESC,
    (lower(display_name) LIKE 'elise %') DESC,
    (lower(display_name) LIKE 'elise%') DESC,
    display_name,
    id
LIMIT 1;

-- name: DeactivateStaleVoices :exec
UPDATE voices
SET status = 'inactive'
WHERE provider = sqlc.arg(provider)
  AND synced_at < sqlc.arg(sync_started_at)
  AND status = 'active';

-- name: CreateAgent :one
INSERT INTO agents (id, user_id, name, description, is_default, template_kind)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(name), sqlc.narg(description), sqlc.arg(is_default), sqlc.arg(template_kind))
RETURNING *;

-- name: LockAgentOwner :one
SELECT id FROM users WHERE id = $1 FOR UPDATE;

-- name: HasActiveAgents :one
SELECT EXISTS (SELECT 1 FROM agents WHERE user_id = $1 AND archived_at IS NULL);

-- name: ClearDefaultAgents :exec
UPDATE agents SET is_default = false
WHERE user_id = $1 AND is_default AND archived_at IS NULL;

-- name: SetDefaultAgent :one
UPDATE agents SET is_default = true
WHERE id = $1 AND user_id = $2 AND archived_at IS NULL
RETURNING *;

-- name: GetAgent :one
SELECT * FROM agents WHERE id = $1 AND user_id = $2 AND archived_at IS NULL;

-- name: GetAgentForUpdate :one
SELECT * FROM agents WHERE id = $1 AND user_id = $2 AND archived_at IS NULL FOR UPDATE;

-- name: GetRestaurantBookingTemplateForUpdate :one
SELECT * FROM agents
WHERE user_id = $1 AND template_kind = 'restaurant_booking' AND archived_at IS NULL
FOR UPDATE;

-- name: UpdateAgent :one
UPDATE agents SET name = sqlc.arg(name), description = sqlc.narg(description)
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND archived_at IS NULL
RETURNING *;

-- name: ArchiveAgent :execrows
UPDATE agents SET archived_at = now()
WHERE id = $1 AND user_id = $2 AND archived_at IS NULL AND NOT is_default;

-- name: CreateAgentVersion :one
INSERT INTO agent_versions (
    id, agent_id, user_id, version_number, system_prompt, first_message,
    language, max_call_seconds, max_hold_seconds, allow_voicemail,
    allow_transfer, allow_alternative_time, llm_provider, llm_model,
    stt_provider, stt_model, tts_provider, tts_model, default_voice_id,
    provider_config
) VALUES (
    sqlc.arg(id), sqlc.arg(agent_id), sqlc.arg(user_id),
    sqlc.arg(version_number), sqlc.arg(system_prompt), sqlc.narg(first_message),
    sqlc.arg(language), sqlc.arg(max_call_seconds), sqlc.arg(max_hold_seconds),
    sqlc.arg(allow_voicemail), sqlc.arg(allow_transfer),
    sqlc.arg(allow_alternative_time), sqlc.arg(llm_provider),
    sqlc.arg(llm_model), sqlc.arg(stt_provider), sqlc.arg(stt_model),
    sqlc.arg(tts_provider), sqlc.arg(tts_model), sqlc.arg(default_voice_id),
    convert_from(sqlc.arg(provider_config), 'UTF8')::jsonb
)
RETURNING *;

-- name: ActivateAgentVersion :one
UPDATE agents
SET active_version_id = sqlc.arg(version_id)
WHERE id = sqlc.arg(agent_id) AND user_id = sqlc.arg(user_id) AND archived_at IS NULL
RETURNING *;

-- name: GetActiveAgentVersion :one
SELECT av.*
FROM agents a
JOIN agent_versions av ON av.id = a.active_version_id
WHERE a.id = $1 AND a.user_id = $2 AND a.archived_at IS NULL;

-- name: GetNextAgentVersionNumber :one
SELECT COALESCE(MAX(version_number), 0)::integer + 1
FROM agent_versions WHERE agent_id = $1 AND user_id = $2;

-- name: ListAgentVersions :many
SELECT * FROM agent_versions
WHERE agent_id = $1 AND user_id = $2
ORDER BY version_number DESC;

-- name: ListAgents :many
SELECT a.*, av.version_number AS active_version_number,
       v.display_name AS active_voice_name
FROM agents a
LEFT JOIN agent_versions av ON av.id = a.active_version_id
LEFT JOIN voices v ON v.id = av.default_voice_id
WHERE a.user_id = $1 AND a.archived_at IS NULL
ORDER BY a.is_default DESC, a.created_at DESC, a.id;
