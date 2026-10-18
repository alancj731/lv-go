-- name: CreateCreditAccount :one
INSERT INTO credit_accounts (user_id)
VALUES ($1)
ON CONFLICT (user_id) DO NOTHING
RETURNING *;

-- name: GetCreditAccount :one
SELECT * FROM credit_accounts WHERE user_id = $1;

-- name: ListCreditLedger :many
SELECT * FROM credit_ledger_entries WHERE user_id = $1
ORDER BY created_at DESC, id LIMIT $2 OFFSET $3;

-- name: ListCreditUsageLedger :many
SELECT e.id, e.entry_type, e.amount_cents, e.balance_after_cents, e.created_at,
       c.to_phone_e164,
       COALESCE((e.metadata->>'billable_seconds')::int, 0)::int AS billable_seconds
FROM credit_ledger_entries e
LEFT JOIN calls c ON c.id = e.call_id AND c.user_id = e.user_id
WHERE e.user_id = $1 AND e.entry_type = 'call_debit'
ORDER BY e.created_at DESC, e.id LIMIT $2 OFFSET $3;

-- name: ListCreditPaymentLedger :many
SELECT * FROM credit_ledger_entries
WHERE user_id = $1 AND entry_type <> 'call_debit'
ORDER BY created_at DESC, id LIMIT $2 OFFSET $3;

-- name: GetCreditAccountForUpdate :one
SELECT * FROM credit_accounts WHERE user_id = $1 FOR UPDATE;

-- name: ReserveCreditBalance :one
UPDATE credit_accounts
SET reserved_cents = reserved_cents + sqlc.arg(amount_cents)
WHERE user_id = sqlc.arg(user_id)
  AND balance_cents - reserved_cents >= sqlc.arg(amount_cents)
RETURNING *;

-- name: CreateCreditReservation :one
INSERT INTO credit_reservations (
    id, user_id, call_id, reserved_cents, rate_snapshot
) VALUES (
    sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(call_id),
    sqlc.arg(reserved_cents), convert_from(sqlc.arg(rate_snapshot), 'UTF8')::jsonb
)
RETURNING *;

-- name: GetCreditReservationForUpdate :one
SELECT * FROM credit_reservations WHERE call_id = $1 FOR UPDATE;

-- name: UpdateActiveCreditReservation :one
UPDATE credit_reservations
SET reserved_cents = sqlc.arg(reserved_cents),
    rate_snapshot = convert_from(sqlc.arg(rate_snapshot), 'UTF8')::jsonb
WHERE call_id = sqlc.arg(call_id) AND status = 'active'
RETURNING *;

-- name: ReleaseReservedBalance :one
UPDATE credit_accounts
SET reserved_cents = reserved_cents - sqlc.arg(amount_cents)
WHERE user_id = sqlc.arg(user_id) AND reserved_cents >= sqlc.arg(amount_cents)
RETURNING *;

-- name: DebitSettledCall :one
UPDATE credit_accounts
SET balance_cents = balance_cents - sqlc.arg(charged_cents),
    reserved_cents = reserved_cents - sqlc.arg(reserved_cents)
WHERE user_id = sqlc.arg(user_id)
  AND reserved_cents >= sqlc.arg(reserved_cents)
  AND balance_cents >= sqlc.arg(charged_cents)
RETURNING *;

-- name: SettleCreditReservation :one
UPDATE credit_reservations
SET status = 'settled', settled_cents = sqlc.arg(settled_cents), settled_at = now()
WHERE call_id = sqlc.arg(call_id) AND status = 'active'
RETURNING *;

-- name: ReleaseCreditReservation :one
UPDATE credit_reservations
SET status = 'released', released_at = now()
WHERE call_id = $1 AND status = 'active'
RETURNING *;

-- name: CreateCreditPurchase :one
INSERT INTO credit_purchases (
    id, user_id, amount_cents, checkout_idempotency_key
) VALUES (
    sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(amount_cents),
    sqlc.arg(checkout_idempotency_key)
)
ON CONFLICT (user_id, checkout_idempotency_key)
    WHERE checkout_idempotency_key IS NOT NULL
DO UPDATE SET user_id = EXCLUDED.user_id
RETURNING *;

-- name: SetCreditPurchaseCheckoutSession :one
UPDATE credit_purchases
SET stripe_checkout_session_id = sqlc.arg(stripe_checkout_session_id),
    stripe_checkout_url = sqlc.arg(stripe_checkout_url)
WHERE id = sqlc.arg(id)
  AND user_id = sqlc.arg(user_id)
  AND status = 'pending'
  AND stripe_checkout_session_id IS NULL
RETURNING *;

-- name: GetCreditPurchaseByIdempotencyKey :one
SELECT * FROM credit_purchases
WHERE user_id = sqlc.arg(user_id)
  AND checkout_idempotency_key = sqlc.arg(checkout_idempotency_key);

-- name: GetCreditPurchaseForUpdate :one
SELECT * FROM credit_purchases WHERE id = $1 FOR UPDATE;

-- name: MarkCreditPurchasePaid :one
UPDATE credit_purchases
SET status = 'paid', stripe_payment_intent_id = sqlc.arg(stripe_payment_intent_id),
    paid_at = sqlc.arg(paid_at)
WHERE id = sqlc.arg(id)
  AND stripe_checkout_session_id = sqlc.arg(stripe_checkout_session_id)
  AND status = 'pending'
RETURNING *;

-- name: AddCreditBalance :one
UPDATE credit_accounts
SET balance_cents = balance_cents + sqlc.arg(amount_cents)
WHERE user_id = sqlc.arg(user_id)
RETURNING *;

-- name: CreateLedgerEntry :one
INSERT INTO credit_ledger_entries (
    id, user_id, entry_type, amount_cents, balance_after_cents, call_id,
    purchase_id, coupon_id, idempotency_key, metadata
) VALUES (
    sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(entry_type),
    sqlc.arg(amount_cents), sqlc.arg(balance_after_cents), sqlc.narg(call_id),
    sqlc.narg(purchase_id), sqlc.narg(coupon_id), sqlc.arg(idempotency_key),
    convert_from(sqlc.arg(metadata), 'UTF8')::jsonb
)
RETURNING *;

-- name: GetCouponByCodeForUpdate :one
SELECT * FROM coupons
WHERE upper(btrim(code)) = upper(btrim(sqlc.arg(code)))
FOR UPDATE;

-- name: GetAutomaticOnboardingCouponForUpdate :one
SELECT * FROM coupons
WHERE redemption_mode = 'automatic'
  AND eligibility = 'new_user'
  AND status = 'active'
  AND starts_at <= now()
  AND (ends_at IS NULL OR ends_at > now())
  AND (max_total_redemptions IS NULL OR redemption_count < max_total_redemptions)
ORDER BY starts_at DESC, id
LIMIT 1
FOR UPDATE;

-- name: IncrementCouponRedemptionCount :one
UPDATE coupons
SET redemption_count = redemption_count + 1
WHERE id = $1
  AND status = 'active'
  AND starts_at <= now()
  AND (ends_at IS NULL OR ends_at > now())
  AND (max_total_redemptions IS NULL OR redemption_count < max_total_redemptions)
RETURNING *;

-- name: CreateCouponRedemption :one
INSERT INTO coupon_redemptions (
    id, coupon_id, user_id, ledger_entry_id, redemption_source, idempotency_key
) VALUES (
    sqlc.arg(id), sqlc.arg(coupon_id), sqlc.arg(user_id),
    sqlc.arg(ledger_entry_id), sqlc.arg(redemption_source),
    sqlc.arg(idempotency_key)
)
RETURNING *;

-- name: GetCouponRedemption :one
SELECT * FROM coupon_redemptions WHERE coupon_id = $1 AND user_id = $2;

-- name: IsNewCouponUser :one
SELECT NOT EXISTS (SELECT 1 FROM calls c WHERE c.user_id = sqlc.arg(user_id))
   AND NOT EXISTS (
       SELECT 1 FROM credit_purchases cp
       WHERE cp.user_id = sqlc.arg(user_id) AND cp.status = 'paid'
   )
   AND NOT EXISTS (
       SELECT 1 FROM coupon_redemptions cr WHERE cr.user_id = sqlc.arg(user_id)
   ) AS is_new;

-- name: CreateCoupon :one
INSERT INTO coupons (
    id, code, name, description, redemption_mode, eligibility,
    credit_amount_cents, starts_at, ends_at, max_total_redemptions, status
) VALUES (
    sqlc.arg(id), sqlc.narg(code), sqlc.arg(name), sqlc.narg(description),
    sqlc.arg(redemption_mode), sqlc.arg(eligibility), sqlc.arg(credit_amount_cents),
    sqlc.arg(starts_at), sqlc.narg(ends_at), sqlc.narg(max_total_redemptions),
    sqlc.arg(status)
) RETURNING *;

-- name: UpdateCouponStatus :one
UPDATE coupons SET status = $2 WHERE id = $1 RETURNING *;

-- name: CreateUsageRecord :one
INSERT INTO usage_records (
    id, call_id, user_id, ledger_entry_id, billable_seconds,
    carrier_cost_micros, stt_cost_micros, llm_cost_micros, tts_cost_micros,
    total_provider_cost_micros, charged_cents, provider_currency,
    conversion_snapshot, rate_snapshot, finalized_at
) VALUES (
    sqlc.arg(id), sqlc.arg(call_id), sqlc.arg(user_id),
    sqlc.arg(ledger_entry_id), sqlc.arg(billable_seconds),
    sqlc.arg(carrier_cost_micros), sqlc.arg(stt_cost_micros),
    sqlc.arg(llm_cost_micros), sqlc.arg(tts_cost_micros),
    sqlc.arg(total_provider_cost_micros), sqlc.arg(charged_cents),
    sqlc.arg(provider_currency), convert_from(sqlc.arg(conversion_snapshot), 'UTF8')::jsonb,
    convert_from(sqlc.arg(rate_snapshot), 'UTF8')::jsonb, sqlc.arg(finalized_at)
)
RETURNING *;
