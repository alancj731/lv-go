-- name: CreateScheduledCall :one
INSERT INTO scheduled_calls (id, user_id, scheduled_for, timezone)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(scheduled_for), sqlc.arg(timezone))
RETURNING *;

-- name: SetEventBridgeSchedule :one
UPDATE scheduled_calls
SET eventbridge_schedule_id = sqlc.arg(eventbridge_schedule_id)
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND status = 'pending'
RETURNING *;

-- name: GetCallScheduleForOutbox :one
SELECT sc.*, c.id AS call_id, c.status AS call_status
FROM calls c
JOIN scheduled_calls sc
  ON sc.id = c.scheduled_call_id AND sc.user_id = c.user_id
WHERE c.id = sqlc.arg(call_id);

-- name: ExpireMissedScheduledCall :one
WITH failed_call AS (
    UPDATE calls c
    SET status = 'failed', ended_at = now(),
        failure_code = sqlc.arg(failure_code),
        failure_reason = sqlc.arg(failure_reason)
    WHERE c.id = sqlc.arg(call_id)
      AND c.user_id = sqlc.arg(user_id)
      AND c.scheduled_call_id = sqlc.arg(schedule_id)
      AND c.status = 'scheduled'
      AND EXISTS (
          SELECT 1
          FROM scheduled_calls pending
          WHERE pending.id = sqlc.arg(schedule_id)
            AND pending.user_id = sqlc.arg(user_id)
            AND pending.status = 'pending'
      )
    RETURNING c.*
), failed_schedule AS (
    UPDATE scheduled_calls sc
    SET status = 'failed', failure_reason = sqlc.arg(failure_reason)
    FROM failed_call c
    WHERE sc.id = sqlc.arg(schedule_id)
      AND sc.user_id = sqlc.arg(user_id)
      AND sc.status = 'pending'
    RETURNING sc.id
)
SELECT failed_call.*
FROM failed_call
JOIN failed_schedule ON true;

-- name: CancelScheduledCall :one
UPDATE scheduled_calls
SET status = 'canceled', canceled_at = now()
WHERE id = $1 AND user_id = $2 AND status = 'pending'
RETURNING *;

-- name: CreateCall :one
INSERT INTO calls (
    id, user_id, agent_version_id, caller_profile_id, voice_id, contact_id,
    outbound_phone_number_id, scheduled_call_id, to_phone_e164,
    from_phone_e164, instructions, caller_context_fields, caller_snapshot,
    contact_snapshot, voice_snapshot, idempotency_key, request_fingerprint, status,
    do_not_call_override_reason
) VALUES (
    sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(agent_version_id),
    sqlc.arg(caller_profile_id), sqlc.arg(voice_id), sqlc.narg(contact_id),
    sqlc.narg(outbound_phone_number_id), sqlc.narg(scheduled_call_id),
    sqlc.arg(to_phone_e164), sqlc.arg(from_phone_e164), sqlc.narg(instructions),
    sqlc.arg(caller_context_fields), convert_from(sqlc.arg(caller_snapshot), 'UTF8')::jsonb,
    convert_from(sqlc.arg(contact_snapshot), 'UTF8')::jsonb, convert_from(sqlc.arg(voice_snapshot), 'UTF8')::jsonb,
    sqlc.arg(idempotency_key), sqlc.arg(request_fingerprint), sqlc.arg(status),
    sqlc.narg(do_not_call_override_reason)
)
RETURNING *;

-- name: GetCallByIdempotencyKey :one
SELECT * FROM calls WHERE user_id = $1 AND idempotency_key = $2;

-- name: GetCallForUser :one
SELECT c.*, sc.scheduled_for
FROM calls c
LEFT JOIN scheduled_calls sc
  ON sc.id = c.scheduled_call_id AND sc.user_id = c.user_id
WHERE c.id = $1 AND c.user_id = $2;

-- name: GetCallForDispatch :one
SELECT c.*, av.system_prompt, av.first_message, av.language,
       settings.max_call_seconds, settings.max_hold_seconds,
       settings.llm_provider, settings.voice_llm_model AS llm_model,
       av.stt_provider, settings.stt_model, av.tts_provider,
       settings.tts_model, av.provider_config
FROM calls c
JOIN agent_versions av ON av.id = c.agent_version_id
CROSS JOIN platform_settings settings
WHERE c.id = $1;

-- name: GetCallForLifecycle :one
SELECT * FROM calls WHERE id = $1 FOR UPDATE;

-- name: ListCalls :many
SELECT c.*, sc.scheduled_for
FROM calls c
LEFT JOIN scheduled_calls sc
  ON sc.id = c.scheduled_call_id AND sc.user_id = c.user_id
WHERE c.user_id = sqlc.arg(user_id)
  AND (sqlc.narg(status)::text IS NULL OR c.status = sqlc.narg(status)::text)
  AND (
    sqlc.narg(phone_search)::text IS NULL
    OR c.to_phone_e164 LIKE '%' || sqlc.narg(phone_search)::text || '%'
  )
ORDER BY c.created_at DESC, c.id
LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);

-- name: CancelCall :one
UPDATE calls SET status = 'canceled', ended_at = now()
WHERE id = $1 AND user_id = $2 AND status IN ('queued', 'scheduled')
RETURNING *;

-- name: GetCallTranscript :one
SELECT * FROM call_transcripts WHERE call_id = $1 AND user_id = $2;

-- name: GetCallAnalysis :one
SELECT * FROM call_analysis WHERE call_id = $1 AND user_id = $2;

-- name: GetCallRecording :one
SELECT * FROM recordings WHERE call_id = $1 AND user_id = $2;

-- name: GetScheduledCall :one
SELECT * FROM scheduled_calls WHERE id = $1 AND user_id = $2;

-- name: ListScheduledCalls :many
SELECT * FROM scheduled_calls WHERE user_id = $1
ORDER BY scheduled_for DESC, id LIMIT $2 OFFSET $3;

-- name: GetCallBySchedule :one
SELECT * FROM calls WHERE scheduled_call_id = $1 AND user_id = $2;

-- name: ClaimCallForDispatch :one
WITH claimed AS (
    UPDATE calls c
    SET status = 'starting',
        livekit_room = COALESCE(c.livekit_room, sqlc.arg(livekit_room))
    WHERE c.id = sqlc.arg(id)
      AND (
          c.status IN ('queued', 'scheduled')
          OR (
              c.status = 'starting'
              AND c.updated_at < now() - sqlc.arg(reclaim_seconds)::integer * interval '1 second'
          )
      )
    RETURNING c.*
), triggered AS (
    UPDATE scheduled_calls sc
    SET status = 'triggered', triggered_at = COALESCE(triggered_at, now())
    FROM claimed c
    WHERE sc.id = c.scheduled_call_id AND sc.status = 'pending'
    RETURNING sc.id
)
SELECT claimed.*
FROM claimed
LEFT JOIN triggered ON true;

-- name: MarkCallRinging :one
UPDATE calls
SET status = 'ringing', livekit_room = sqlc.arg(livekit_room),
    sip_participant_id = sqlc.arg(sip_participant_id), dialed_at = now()
WHERE id = sqlc.arg(id) AND status = 'starting'
RETURNING *;

-- name: MarkCallActive :one
UPDATE calls SET status = 'active', answered_at = now()
WHERE id = $1 AND status = 'ringing'
RETURNING *;

-- name: MarkCallActiveFromLifecycle :one
UPDATE calls
SET status = 'active', answered_at = COALESCE(answered_at, sqlc.arg(answered_at))
WHERE id = sqlc.arg(id) AND status IN ('starting', 'ringing')
RETURNING *;

-- name: ConfirmCallHuman :one
UPDATE calls c
SET human_confirmed_at = COALESCE(c.human_confirmed_at,
    GREATEST(c.answered_at, sqlc.arg(confirmed_at)::timestamptz))
WHERE c.id = sqlc.arg(id)
  AND c.status = 'active' AND c.answered_at IS NOT NULL
  AND EXISTS (SELECT 1 FROM credit_reservations r WHERE r.call_id = c.id AND r.status = 'active')
RETURNING c.*;

-- name: CompleteCall :one
UPDATE calls
SET status = 'completed', ended_at = sqlc.arg(ended_at),
    duration_seconds = sqlc.arg(duration_seconds),
    ring_seconds = sqlc.arg(ring_seconds),
    conversation_seconds = sqlc.arg(conversation_seconds),
    hold_seconds = sqlc.arg(hold_seconds), hold_count = sqlc.arg(hold_count)
WHERE id = sqlc.arg(id) AND status IN ('starting', 'ringing', 'active')
RETURNING *;

-- name: FailCall :one
UPDATE calls
SET status = 'failed', ended_at = now(), failure_code = sqlc.arg(failure_code),
    failure_reason = sqlc.arg(failure_reason)
WHERE id = sqlc.arg(id)
  AND status IN ('scheduled', 'queued', 'starting', 'ringing', 'active')
RETURNING *;

-- name: ListStuckCalls :many
SELECT id, user_id, status FROM calls
WHERE status IN ('starting', 'ringing', 'active')
  AND updated_at < now() - sqlc.arg(older_than_seconds)::integer * interval '1 second'
ORDER BY updated_at;

-- name: FinalizeCallFromLifecycle :one
UPDATE calls
SET status = sqlc.arg(status), ended_at = sqlc.arg(ended_at),
    duration_seconds = sqlc.arg(duration_seconds),
    ring_seconds = sqlc.arg(ring_seconds),
    conversation_seconds = sqlc.arg(conversation_seconds),
    hold_seconds = sqlc.arg(hold_seconds), hold_count = sqlc.arg(hold_count),
    failure_code = sqlc.narg(failure_code), failure_reason = sqlc.narg(failure_reason)
WHERE id = sqlc.arg(id)
  AND status IN ('scheduled', 'queued', 'starting', 'ringing', 'active')
RETURNING *;

-- name: UpsertCallTranscript :one
INSERT INTO call_transcripts (
    call_id, user_id, schema_version, source, document, finalized_at
) VALUES (
    sqlc.arg(call_id), sqlc.arg(user_id), sqlc.arg(schema_version),
    sqlc.arg(source), convert_from(sqlc.arg(document), 'UTF8')::jsonb, sqlc.narg(finalized_at)
)
ON CONFLICT (call_id) DO UPDATE SET
    schema_version = EXCLUDED.schema_version,
    source = EXCLUDED.source,
    document = EXCLUDED.document,
    finalized_at = EXCLUDED.finalized_at
RETURNING *;

-- name: UpsertCallAnalysis :one
INSERT INTO call_analysis (
    call_id, user_id, status, outcome, goal_completed, confidence, summary,
    callback_required, do_not_call, model_provider, model_name,
    structured_result, attempt_count, last_error, analyzed_at
) VALUES (
    sqlc.arg(call_id), sqlc.arg(user_id), sqlc.arg(status), sqlc.narg(outcome),
    sqlc.narg(goal_completed), sqlc.narg(confidence), sqlc.narg(summary),
    sqlc.arg(callback_required), sqlc.arg(do_not_call),
    sqlc.narg(model_provider), sqlc.narg(model_name), convert_from(sqlc.arg(structured_result), 'UTF8')::jsonb,
    sqlc.arg(attempt_count), sqlc.narg(last_error), sqlc.narg(analyzed_at)
)
ON CONFLICT (call_id) DO UPDATE SET
    status = EXCLUDED.status,
    outcome = EXCLUDED.outcome,
    goal_completed = EXCLUDED.goal_completed,
    confidence = EXCLUDED.confidence,
    summary = EXCLUDED.summary,
    callback_required = EXCLUDED.callback_required,
    do_not_call = EXCLUDED.do_not_call,
    model_provider = EXCLUDED.model_provider,
    model_name = EXCLUDED.model_name,
    structured_result = EXCLUDED.structured_result,
    attempt_count = EXCLUDED.attempt_count,
    last_error = EXCLUDED.last_error,
    analyzed_at = EXCLUDED.analyzed_at
RETURNING *;

-- name: GetCallOwner :one
SELECT id, user_id, livekit_room FROM calls WHERE id = $1;
