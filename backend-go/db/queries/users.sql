-- name: UpsertUser :one
INSERT INTO users (
    id, email, email_verified_at, legal_first_name, legal_middle_name,
    legal_last_name, preferred_name, date_of_birth, personal_phone_e164,
    phone_verified_at, preferred_language, timezone
) VALUES (
    sqlc.arg(id), sqlc.arg(email), sqlc.narg(email_verified_at),
    sqlc.narg(legal_first_name), sqlc.narg(legal_middle_name),
    sqlc.narg(legal_last_name), sqlc.narg(preferred_name),
    sqlc.narg(date_of_birth), sqlc.narg(personal_phone_e164),
    sqlc.narg(phone_verified_at), sqlc.arg(preferred_language), sqlc.arg(timezone)
)
ON CONFLICT (id) DO UPDATE SET
    email = EXCLUDED.email,
    email_verified_at = EXCLUDED.email_verified_at,
    legal_first_name = EXCLUDED.legal_first_name,
    legal_middle_name = EXCLUDED.legal_middle_name,
    legal_last_name = EXCLUDED.legal_last_name,
    preferred_name = EXCLUDED.preferred_name,
    date_of_birth = EXCLUDED.date_of_birth,
    personal_phone_e164 = EXCLUDED.personal_phone_e164,
    phone_verified_at = EXCLUDED.phone_verified_at,
    preferred_language = EXCLUDED.preferred_language,
    timezone = EXCLUDED.timezone
RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: SetStripeCustomerID :one
UPDATE users
SET stripe_customer_id = sqlc.arg(stripe_customer_id)
WHERE id = sqlc.arg(id)
  AND status = 'active'
  AND stripe_customer_id IS NULL
RETURNING *;

-- name: FindUserIDByEmail :one
SELECT id FROM users WHERE lower(email) = lower($1) AND status = 'active';

-- name: UpdateUserProfile :one
UPDATE users
SET legal_first_name = sqlc.narg(legal_first_name),
    legal_middle_name = sqlc.narg(legal_middle_name),
    legal_last_name = sqlc.narg(legal_last_name),
    preferred_name = sqlc.narg(preferred_name),
    date_of_birth = sqlc.narg(date_of_birth),
    personal_phone_e164 = sqlc.narg(personal_phone_e164),
    preferred_language = sqlc.arg(preferred_language),
    timezone = sqlc.arg(timezone)
WHERE id = sqlc.arg(id) AND status = 'active'
RETURNING *;

-- name: CreateAddress :one
INSERT INTO addresses (
    id, user_id, label, address_line1, address_line2, locality, region,
    postal_code, country_code, formatted_address, latitude, longitude, is_default
) VALUES (
    sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(label), sqlc.arg(address_line1),
    sqlc.narg(address_line2), sqlc.arg(locality), sqlc.narg(region),
    sqlc.narg(postal_code), sqlc.arg(country_code), sqlc.arg(formatted_address),
    sqlc.narg(latitude), sqlc.narg(longitude), sqlc.arg(is_default)
)
RETURNING *;

-- name: ListAddresses :many
SELECT * FROM addresses
WHERE user_id = $1
ORDER BY is_default DESC, created_at DESC;

-- name: ClearDefaultAddresses :exec
UPDATE addresses SET is_default = false
WHERE user_id = $1 AND is_default;

-- name: SetDefaultAddress :one
UPDATE addresses SET is_default = true
WHERE id = $1 AND user_id = $2
RETURNING *;

-- name: UpdateAddress :one
UPDATE addresses
SET label = sqlc.arg(label), address_line1 = sqlc.arg(address_line1),
    address_line2 = sqlc.narg(address_line2), locality = sqlc.arg(locality),
    region = sqlc.narg(region), postal_code = sqlc.narg(postal_code),
    country_code = sqlc.arg(country_code), formatted_address = sqlc.arg(formatted_address),
    latitude = sqlc.narg(latitude), longitude = sqlc.narg(longitude)
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id)
RETURNING *;

-- name: DeleteAddress :execrows
DELETE FROM addresses WHERE id = $1 AND user_id = $2;

-- name: CreateCallerProfile :one
INSERT INTO caller_profiles (
    id, user_id, kind, display_name, legal_name, business_name,
    business_category, description, email, callback_phone_e164, website,
    preferred_language, timezone, default_address_id,
    default_phone_number_id, is_default
) VALUES (
    sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(kind), sqlc.arg(display_name),
    sqlc.narg(legal_name), sqlc.narg(business_name), sqlc.narg(business_category),
    sqlc.narg(description), sqlc.narg(email), sqlc.narg(callback_phone_e164),
    sqlc.narg(website), sqlc.arg(preferred_language), sqlc.arg(timezone),
    sqlc.narg(default_address_id), sqlc.narg(default_phone_number_id),
    sqlc.arg(is_default)
)
RETURNING *;

-- name: GetCallerProfile :one
SELECT * FROM caller_profiles
WHERE id = $1 AND user_id = $2 AND archived_at IS NULL;

-- name: ListCallerProfiles :many
SELECT * FROM caller_profiles
WHERE user_id = $1 AND archived_at IS NULL
ORDER BY is_default DESC, created_at DESC;

-- name: UpdateCallerProfile :one
UPDATE caller_profiles
SET kind = sqlc.arg(kind), display_name = sqlc.arg(display_name),
    legal_name = sqlc.narg(legal_name), business_name = sqlc.narg(business_name),
    business_category = sqlc.narg(business_category), description = sqlc.narg(description),
    email = sqlc.narg(email), callback_phone_e164 = sqlc.narg(callback_phone_e164),
    website = sqlc.narg(website), preferred_language = sqlc.arg(preferred_language),
    timezone = sqlc.arg(timezone), default_address_id = sqlc.narg(default_address_id),
    default_phone_number_id = sqlc.narg(default_phone_number_id)
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND archived_at IS NULL
RETURNING *;

-- name: ClearDefaultCallerProfiles :exec
UPDATE caller_profiles SET is_default = false
WHERE user_id = $1 AND is_default AND archived_at IS NULL;

-- name: SetDefaultCallerProfile :one
UPDATE caller_profiles SET is_default = true
WHERE id = $1 AND user_id = $2 AND archived_at IS NULL
RETURNING *;

-- name: ArchiveCallerProfile :exec
UPDATE caller_profiles SET archived_at = now(), is_default = false
WHERE id = $1 AND user_id = $2 AND archived_at IS NULL;

-- name: RecordUserConsent :one
INSERT INTO user_consents (
    id, user_id, consent_type, policy_version, accepted_at, accepted_ip, user_agent
) VALUES (
    sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(consent_type),
    sqlc.arg(policy_version), sqlc.arg(accepted_at), sqlc.narg(accepted_ip),
    sqlc.narg(user_agent)
)
RETURNING *;
