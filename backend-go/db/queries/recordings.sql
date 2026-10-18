-- name: CreateRecording :one
-- Claims the recording slot for a call. ON CONFLICT keeps a retried egress start from
-- creating a second row or clobbering a recording that already finished.
INSERT INTO recordings (id, call_id, user_id, object_key, status, mime_type)
VALUES (
    sqlc.arg(id), sqlc.arg(call_id), sqlc.arg(user_id),
    sqlc.arg(object_key), 'pending', sqlc.arg(mime_type)
)
ON CONFLICT (call_id) DO NOTHING
RETURNING *;

-- name: MarkRecordingReady :one
UPDATE recordings
SET status = 'ready', size_bytes = sqlc.narg(size_bytes),
    duration_seconds = sqlc.narg(duration_seconds), updated_at = now()
WHERE call_id = sqlc.arg(call_id) AND status = 'pending'
RETURNING *;

-- name: MarkRecordingFailed :one
UPDATE recordings
SET status = 'failed', updated_at = now()
WHERE call_id = sqlc.arg(call_id) AND status = 'pending'
RETURNING *;
