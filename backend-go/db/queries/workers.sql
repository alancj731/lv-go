-- name: InsertIntegrationEvent :one
INSERT INTO integration_events (
    id, provider, external_event_id, event_type, payload
) VALUES (
    sqlc.arg(id), sqlc.arg(provider), sqlc.arg(external_event_id),
    sqlc.arg(event_type), convert_from(sqlc.arg(payload), 'UTF8')::jsonb
)
ON CONFLICT (provider, external_event_id) DO NOTHING
RETURNING *;

-- name: ClaimIntegrationEvent :one
UPDATE integration_events
SET status = 'processing', attempt_count = attempt_count + 1
WHERE id = $1 AND status IN ('pending', 'failed')
RETURNING *;

-- name: CompleteIntegrationEvent :exec
UPDATE integration_events
SET status = 'processed', processed_at = now(), last_error = NULL
WHERE id = $1 AND status = 'processing';

-- name: FailIntegrationEvent :exec
UPDATE integration_events
SET status = 'failed', last_error = $2
WHERE id = $1 AND status = 'processing';

-- name: CreateOutboxEvent :one
INSERT INTO outbox_events (
    id, event_type, aggregate_type, aggregate_id, payload,
    available_at, idempotency_key
) VALUES (
    sqlc.arg(id), sqlc.arg(event_type), sqlc.arg(aggregate_type),
    sqlc.narg(aggregate_id), convert_from(sqlc.arg(payload), 'UTF8')::jsonb, sqlc.arg(available_at),
    sqlc.arg(idempotency_key)
)
RETURNING *;

-- name: ClaimOutboxEvents :many
WITH claimable AS (
    SELECT id
    FROM outbox_events
    WHERE event_type = ANY(sqlc.arg(event_types)::text[])
      AND available_at <= now()
      AND (status IN ('pending', 'failed') OR
           (status = 'processing' AND locked_at < now() - sqlc.arg(lease_seconds)::integer * interval '1 second'))
    ORDER BY available_at, created_at
    LIMIT sqlc.arg(batch_size)
    FOR UPDATE SKIP LOCKED
)
UPDATE outbox_events o
SET status = 'processing', locked_at = now(), attempt_count = attempt_count + 1
FROM claimable
WHERE o.id = claimable.id
RETURNING o.*;

-- name: PublishOutboxEvent :exec
UPDATE outbox_events
SET status = 'published', published_at = now(), locked_at = NULL,
    last_error = NULL
WHERE id = $1 AND status = 'processing';

-- name: FailOutboxEvent :exec
UPDATE outbox_events
SET status = 'failed', available_at = sqlc.arg(retry_at), locked_at = NULL,
    last_error = sqlc.arg(last_error)
WHERE id = sqlc.arg(id) AND status = 'processing';
