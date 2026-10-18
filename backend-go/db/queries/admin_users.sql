-- Administrator-only queries that reach across user boundaries. Every statement
-- here is reached through the admin middleware, never from a user-scoped route.

-- Serves both the email search and the browsable account list: an absent search
-- returns every account, following the optional-filter convention used by
-- ListContacts.
-- name: ListUsers :many
SELECT id, email, preferred_name, legal_first_name, legal_last_name, status, created_at
FROM users
WHERE (
    sqlc.narg(search)::text IS NULL OR
    lower(email) LIKE '%' || lower(sqlc.narg(search)::text) || '%'
)
ORDER BY email, id
LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);

-- name: GetUserForPurge :one
SELECT * FROM users WHERE id = $1 FOR UPDATE;

-- Recording object keys are read before the rows are deleted so the storage
-- objects can be removed once the purge transaction commits.
-- name: ListUserRecordingKeys :many
SELECT object_key FROM recordings WHERE user_id = $1;

-- The statements below run in one transaction, in this order. The order is
-- forced by the foreign key graph: every user-reachable FK is ON DELETE
-- RESTRICT, so a parent cannot go before its children.

-- name: DeleteUserUsageRecords :exec
DELETE FROM usage_records WHERE user_id = $1;

-- name: DeleteUserCouponRedemptions :exec
DELETE FROM coupon_redemptions WHERE user_id = $1;

-- name: DeleteUserCreditLedgerEntries :exec
DELETE FROM credit_ledger_entries WHERE user_id = $1;

-- name: DeleteUserCreditReservations :exec
DELETE FROM credit_reservations WHERE user_id = $1;

-- name: DeleteUserCreditPurchases :exec
DELETE FROM credit_purchases WHERE user_id = $1;

-- name: DeleteUserCallTranscripts :exec
DELETE FROM call_transcripts WHERE user_id = $1;

-- name: DeleteUserCallAnalysis :exec
DELETE FROM call_analysis WHERE user_id = $1;

-- name: DeleteUserRecordings :exec
DELETE FROM recordings WHERE user_id = $1;

-- name: DeleteUserNotifications :exec
DELETE FROM notifications WHERE user_id = $1;

-- Outbox rows carry no foreign key, so they never block the purge, but leaving
-- them behind would queue work for an account that no longer exists.
-- name: DeleteUserCallOutboxEvents :exec
DELETE FROM outbox_events
WHERE aggregate_type = 'call'
  AND aggregate_id IN (SELECT id FROM calls WHERE user_id = $1);

-- name: DeleteUserCalls :exec
DELETE FROM calls WHERE user_id = $1;

-- name: DeleteUserScheduledCalls :exec
DELETE FROM scheduled_calls WHERE user_id = $1;

-- name: DeleteUserNotificationEndpoints :exec
DELETE FROM notification_endpoints WHERE user_id = $1;

-- name: DeleteUserConsents :exec
DELETE FROM user_consents WHERE user_id = $1;

-- agents and agent_versions reference each other, so the active pointer is
-- cleared before either side is deleted.
-- name: ClearUserAgentActiveVersions :exec
UPDATE agents SET active_version_id = NULL WHERE user_id = $1;

-- name: DeleteUserAgentVersions :exec
DELETE FROM agent_versions WHERE user_id = $1;

-- name: DeleteUserAgents :exec
DELETE FROM agents WHERE user_id = $1;

-- Caller profiles point at addresses and phone numbers, so they go first.
-- name: DeleteUserCallerProfiles :exec
DELETE FROM caller_profiles WHERE user_id = $1;

-- name: DeleteUserContacts :exec
DELETE FROM contacts WHERE user_id = $1;

-- name: DeleteUserAddresses :exec
DELETE FROM addresses WHERE user_id = $1;

-- name: DeleteUserPhoneNumbers :exec
DELETE FROM phone_numbers WHERE user_id = $1;

-- name: DeleteUserCreditAccount :exec
DELETE FROM credit_accounts WHERE user_id = $1;

-- name: DeleteUserOutboxEvents :exec
DELETE FROM outbox_events WHERE aggregate_type = 'user' AND aggregate_id = $1;
