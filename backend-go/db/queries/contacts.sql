-- name: CreateContact :one
INSERT INTO contacts (
    id, user_id, kind, display_name, business_category, description,
    phone_e164, website, timezone, address_line1, address_line2, locality,
    region, postal_code, country_code, formatted_address, latitude, longitude
) VALUES (
    sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(kind), sqlc.arg(display_name),
    sqlc.narg(business_category), sqlc.narg(description), sqlc.arg(phone_e164),
    sqlc.narg(website), sqlc.narg(timezone), sqlc.narg(address_line1),
    sqlc.narg(address_line2), sqlc.narg(locality), sqlc.narg(region),
    sqlc.narg(postal_code), sqlc.narg(country_code), sqlc.narg(formatted_address),
    sqlc.narg(latitude), sqlc.narg(longitude)
)
RETURNING *;

-- name: GetContact :one
SELECT * FROM contacts
WHERE id = $1 AND user_id = $2 AND archived_at IS NULL;

-- name: GetContactByPhone :one
SELECT * FROM contacts
WHERE user_id = $1 AND phone_e164 = $2 AND archived_at IS NULL
ORDER BY do_not_call_at DESC NULLS LAST, created_at DESC
LIMIT 1;

-- name: ListContacts :many
SELECT * FROM contacts
WHERE user_id = sqlc.arg(user_id)
  AND archived_at IS NULL
  AND (
      sqlc.narg(search)::text IS NULL OR
      display_name ILIKE '%' || sqlc.narg(search)::text || '%' OR
      business_category ILIKE '%' || sqlc.narg(search)::text || '%' OR
      phone_e164 = sqlc.narg(search)::text
  )
ORDER BY display_name, id
LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);

-- name: ListContactsByRecentCall :many
SELECT contacts.* FROM contacts
WHERE contacts.user_id = sqlc.arg(user_id)
  AND contacts.archived_at IS NULL
  AND (
      sqlc.narg(search)::text IS NULL OR
      contacts.display_name ILIKE '%' || sqlc.narg(search)::text || '%' OR
      contacts.business_category ILIKE '%' || sqlc.narg(search)::text || '%' OR
      contacts.phone_e164 = sqlc.narg(search)::text
  )
ORDER BY (
    SELECT max(calls.created_at)
    FROM calls
    WHERE calls.contact_id = contacts.id
      AND calls.user_id = contacts.user_id
) DESC NULLS LAST, contacts.display_name, contacts.id
LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);

-- name: MarkContactDoNotCall :one
UPDATE contacts
SET do_not_call_at = now(), do_not_call_reason = sqlc.arg(reason)
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id)
RETURNING *;

-- name: ClearContactDoNotCall :one
UPDATE contacts
SET do_not_call_at = NULL, do_not_call_reason = NULL
WHERE id = $1 AND user_id = $2
RETURNING *;

-- name: ArchiveContact :exec
UPDATE contacts SET archived_at = now()
WHERE id = $1 AND user_id = $2 AND archived_at IS NULL;

-- name: UpdateContact :one
UPDATE contacts
SET kind = sqlc.arg(kind), display_name = sqlc.arg(display_name),
    business_category = sqlc.narg(business_category), description = sqlc.narg(description),
    phone_e164 = sqlc.arg(phone_e164), website = sqlc.narg(website),
    timezone = sqlc.narg(timezone), address_line1 = sqlc.narg(address_line1),
    address_line2 = sqlc.narg(address_line2), locality = sqlc.narg(locality),
    region = sqlc.narg(region), postal_code = sqlc.narg(postal_code),
    country_code = sqlc.narg(country_code), formatted_address = sqlc.narg(formatted_address),
    latitude = sqlc.narg(latitude), longitude = sqlc.narg(longitude)
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND archived_at IS NULL
RETURNING *;

-- name: CreatePhoneNumber :one
INSERT INTO phone_numbers (
    id, user_id, carrier, carrier_number_id, phone_e164, label,
    status, capabilities, verified_at
) VALUES (
    sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(carrier),
    sqlc.arg(carrier_number_id), sqlc.arg(phone_e164), sqlc.narg(label),
    sqlc.arg(status), convert_from(sqlc.arg(capabilities), 'UTF8')::jsonb, sqlc.narg(verified_at)
)
RETURNING *;

-- name: ListPhoneNumbers :many
SELECT * FROM phone_numbers
WHERE user_id = $1 AND archived_at IS NULL
ORDER BY created_at DESC;

-- name: ListActiveOutboundPhoneNumbers :many
SELECT * FROM phone_numbers
WHERE status = 'active'
  AND archived_at IS NULL
  AND COALESCE((capabilities ->> 'outbound')::boolean, true)
ORDER BY created_at ASC, id ASC;

-- name: GetDefaultOutboundPhoneNumber :one
SELECT * FROM phone_numbers
WHERE status = 'active'
  AND archived_at IS NULL
  AND COALESCE((capabilities ->> 'outbound')::boolean, true)
ORDER BY created_at ASC, id ASC
LIMIT 1;

-- name: GetPhoneNumber :one
SELECT * FROM phone_numbers
WHERE id = $1 AND user_id = $2 AND archived_at IS NULL;

-- name: UpdatePhoneNumberStatus :one
UPDATE phone_numbers
SET status = sqlc.arg(status), capabilities = convert_from(sqlc.arg(capabilities), 'UTF8')::jsonb,
    verified_at = sqlc.narg(verified_at), archived_at = sqlc.narg(archived_at)
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id)
RETURNING *;
