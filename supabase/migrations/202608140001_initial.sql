-- Initial user-owned outbound calling platform schema.
CREATE SCHEMA IF NOT EXISTS public;

CREATE OR REPLACE FUNCTION public.set_updated_at()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    NEW.updated_at = now();
    RETURN NEW;
END;
$$;

CREATE TABLE public.users (
    id uuid PRIMARY KEY REFERENCES auth.users(id) ON DELETE CASCADE,
    email text NOT NULL,
    email_verified_at timestamptz,
    legal_first_name text,
    legal_middle_name text,
    legal_last_name text,
    preferred_name text,
    date_of_birth date,
    personal_phone_e164 text,
    phone_verified_at timestamptz,
    preferred_language text NOT NULL DEFAULT 'en',
    timezone text NOT NULL DEFAULT 'UTC',
    status text NOT NULL DEFAULT 'active',
    stripe_customer_id text UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_email_nonempty CHECK (btrim(email) <> ''),
    CONSTRAINT users_date_of_birth_reasonable CHECK (
        date_of_birth IS NULL OR date_of_birth >= DATE '1900-01-01'
    ),
    CONSTRAINT users_phone_e164 CHECK (
        personal_phone_e164 IS NULL OR personal_phone_e164 ~ '^\+[1-9][0-9]{7,14}$'
    ),
    CONSTRAINT users_status_check CHECK (status IN ('active', 'suspended', 'deactivated'))
);

CREATE UNIQUE INDEX users_email_lower_key ON public.users (lower(email));

CREATE TABLE public.addresses (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES public.users(id) ON DELETE RESTRICT,
    label text NOT NULL,
    address_line1 text NOT NULL,
    address_line2 text,
    locality text NOT NULL,
    region text,
    postal_code text,
    country_code text NOT NULL,
    formatted_address text NOT NULL,
    latitude double precision,
    longitude double precision,
    is_default boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, user_id),
    CONSTRAINT addresses_label_nonempty CHECK (btrim(label) <> ''),
    CONSTRAINT addresses_line1_nonempty CHECK (btrim(address_line1) <> ''),
    CONSTRAINT addresses_locality_nonempty CHECK (btrim(locality) <> ''),
    CONSTRAINT addresses_country_code_check CHECK (country_code ~ '^[A-Z]{2}$'),
    CONSTRAINT addresses_latitude_check CHECK (latitude IS NULL OR latitude BETWEEN -90 AND 90),
    CONSTRAINT addresses_longitude_check CHECK (longitude IS NULL OR longitude BETWEEN -180 AND 180),
    CONSTRAINT addresses_coordinates_pair_check CHECK ((latitude IS NULL) = (longitude IS NULL))
);

CREATE UNIQUE INDEX addresses_one_default_per_user
    ON public.addresses (user_id)
    WHERE is_default;
CREATE INDEX addresses_user_created_idx ON public.addresses (user_id, created_at DESC);

CREATE TABLE public.voices (
    id uuid PRIMARY KEY,
    provider text NOT NULL,
    provider_voice_id text NOT NULL,
    display_name text NOT NULL,
    description text,
    supported_locales text[] NOT NULL DEFAULT '{}',
    style_tags text[] NOT NULL DEFAULT '{}',
    preview_url text,
    compatible_models text[] NOT NULL DEFAULT '{}',
    capabilities jsonb NOT NULL DEFAULT '{}',
    status text NOT NULL DEFAULT 'active',
    synced_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (provider, provider_voice_id),
    CONSTRAINT voices_provider_nonempty CHECK (btrim(provider) <> ''),
    CONSTRAINT voices_provider_id_nonempty CHECK (btrim(provider_voice_id) <> ''),
    CONSTRAINT voices_display_name_nonempty CHECK (btrim(display_name) <> ''),
    CONSTRAINT voices_capabilities_object CHECK (jsonb_typeof(capabilities) = 'object'),
    CONSTRAINT voices_status_check CHECK (status IN ('active', 'inactive'))
);

CREATE INDEX voices_catalog_idx ON public.voices (status, provider, display_name);
CREATE INDEX voices_locales_gin_idx ON public.voices USING gin (supported_locales);

CREATE TABLE public.phone_numbers (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES public.users(id) ON DELETE RESTRICT,
    carrier text NOT NULL,
    carrier_number_id text NOT NULL,
    phone_e164 text NOT NULL,
    label text,
    status text NOT NULL DEFAULT 'pending',
    capabilities jsonb NOT NULL DEFAULT '{}',
    verified_at timestamptz,
    archived_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, user_id),
    UNIQUE (carrier, carrier_number_id),
    CONSTRAINT phone_numbers_e164_check CHECK (phone_e164 ~ '^\+[1-9][0-9]{7,14}$'),
    CONSTRAINT phone_numbers_status_check CHECK (status IN ('pending', 'active', 'inactive', 'failed')),
    CONSTRAINT phone_numbers_capabilities_object CHECK (jsonb_typeof(capabilities) = 'object')
);

CREATE UNIQUE INDEX phone_numbers_user_phone_active_key
    ON public.phone_numbers (user_id, phone_e164)
    WHERE archived_at IS NULL;

CREATE TABLE public.caller_profiles (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES public.users(id) ON DELETE RESTRICT,
    kind text NOT NULL,
    display_name text NOT NULL,
    legal_name text,
    business_name text,
    business_category text,
    description text,
    email text,
    callback_phone_e164 text,
    website text,
    preferred_language text NOT NULL DEFAULT 'en',
    timezone text NOT NULL DEFAULT 'UTC',
    default_address_id uuid,
    default_phone_number_id uuid,
    is_default boolean NOT NULL DEFAULT false,
    archived_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, user_id),
    FOREIGN KEY (default_address_id, user_id)
        REFERENCES public.addresses(id, user_id) ON DELETE RESTRICT,
    FOREIGN KEY (default_phone_number_id, user_id)
        REFERENCES public.phone_numbers(id, user_id) ON DELETE RESTRICT,
    CONSTRAINT caller_profiles_kind_check CHECK (kind IN ('personal', 'business')),
    CONSTRAINT caller_profiles_name_nonempty CHECK (btrim(display_name) <> ''),
    CONSTRAINT caller_profiles_business_name_check CHECK (
        kind <> 'business' OR (business_name IS NOT NULL AND btrim(business_name) <> '')
    ),
    CONSTRAINT caller_profiles_callback_e164_check CHECK (
        callback_phone_e164 IS NULL OR callback_phone_e164 ~ '^\+[1-9][0-9]{7,14}$'
    )
);

CREATE UNIQUE INDEX caller_profiles_one_default_per_user
    ON public.caller_profiles (user_id)
    WHERE is_default AND archived_at IS NULL;
CREATE INDEX caller_profiles_user_created_idx
    ON public.caller_profiles (user_id, created_at DESC);

CREATE TABLE public.contacts (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES public.users(id) ON DELETE RESTRICT,
    kind text NOT NULL,
    display_name text NOT NULL,
    business_category text,
    description text,
    phone_e164 text NOT NULL,
    website text,
    timezone text,
    address_line1 text,
    address_line2 text,
    locality text,
    region text,
    postal_code text,
    country_code text,
    formatted_address text,
    latitude double precision,
    longitude double precision,
    do_not_call_at timestamptz,
    do_not_call_reason text,
    archived_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, user_id),
    CONSTRAINT contacts_kind_check CHECK (kind IN ('business', 'person')),
    CONSTRAINT contacts_name_nonempty CHECK (btrim(display_name) <> ''),
    CONSTRAINT contacts_phone_e164_check CHECK (phone_e164 ~ '^\+[1-9][0-9]{7,14}$'),
    CONSTRAINT contacts_country_code_check CHECK (
        country_code IS NULL OR country_code ~ '^[A-Z]{2}$'
    ),
    CONSTRAINT contacts_latitude_check CHECK (latitude IS NULL OR latitude BETWEEN -90 AND 90),
    CONSTRAINT contacts_longitude_check CHECK (longitude IS NULL OR longitude BETWEEN -180 AND 180),
    CONSTRAINT contacts_coordinates_pair_check CHECK ((latitude IS NULL) = (longitude IS NULL))
);

CREATE INDEX contacts_user_name_idx ON public.contacts (user_id, lower(display_name));
CREATE INDEX contacts_user_category_idx ON public.contacts (user_id, business_category);
CREATE INDEX contacts_user_phone_idx ON public.contacts (user_id, phone_e164);

CREATE TABLE public.agents (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES public.users(id) ON DELETE RESTRICT,
    name text NOT NULL,
    description text,
    active_version_id uuid,
    archived_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, user_id),
    CONSTRAINT agents_name_nonempty CHECK (btrim(name) <> '')
);

CREATE INDEX agents_user_created_idx ON public.agents (user_id, created_at DESC);

CREATE TABLE public.agent_versions (
    id uuid PRIMARY KEY,
    agent_id uuid NOT NULL,
    user_id uuid NOT NULL,
    version_number integer NOT NULL,
    system_prompt text NOT NULL,
    first_message text,
    language text NOT NULL DEFAULT 'en',
    max_call_seconds integer NOT NULL DEFAULT 900,
    max_hold_seconds integer NOT NULL DEFAULT 300,
    allow_voicemail boolean NOT NULL DEFAULT true,
    allow_transfer boolean NOT NULL DEFAULT false,
    allow_alternative_time boolean NOT NULL DEFAULT true,
    llm_provider text NOT NULL,
    llm_model text NOT NULL,
    stt_provider text NOT NULL,
    stt_model text NOT NULL,
    tts_provider text NOT NULL,
    tts_model text NOT NULL,
    default_voice_id uuid NOT NULL REFERENCES public.voices(id) ON DELETE RESTRICT,
    provider_config jsonb NOT NULL DEFAULT '{}',
    published_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (agent_id, user_id)
        REFERENCES public.agents(id, user_id) ON DELETE RESTRICT,
    UNIQUE (agent_id, version_number),
    UNIQUE (id, user_id),
    UNIQUE (id, agent_id, user_id),
    CONSTRAINT agent_versions_version_positive CHECK (version_number > 0),
    CONSTRAINT agent_versions_prompt_nonempty CHECK (btrim(system_prompt) <> ''),
    CONSTRAINT agent_versions_max_call_check CHECK (max_call_seconds BETWEEN 30 AND 14400),
    CONSTRAINT agent_versions_max_hold_check CHECK (max_hold_seconds BETWEEN 0 AND max_call_seconds),
    CONSTRAINT agent_versions_provider_config_object CHECK (jsonb_typeof(provider_config) = 'object')
);

ALTER TABLE public.agents
    ADD CONSTRAINT agents_active_version_fk
    FOREIGN KEY (active_version_id, id, user_id)
    REFERENCES public.agent_versions(id, agent_id, user_id)
    ON DELETE RESTRICT;

CREATE OR REPLACE FUNCTION public.validate_agent_version_voice()
RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    voice_provider text;
    voice_status text;
BEGIN
    SELECT provider, status
      INTO voice_provider, voice_status
      FROM public.voices
     WHERE id = NEW.default_voice_id;

    IF voice_provider IS NULL THEN
        RAISE EXCEPTION 'default voice does not exist';
    END IF;
    IF voice_status <> 'active' THEN
        RAISE EXCEPTION 'default voice is inactive';
    END IF;
    IF voice_provider <> NEW.tts_provider THEN
        RAISE EXCEPTION 'voice provider % is incompatible with TTS provider %',
            voice_provider, NEW.tts_provider;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER agent_versions_validate_voice
BEFORE INSERT ON public.agent_versions
FOR EACH ROW EXECUTE FUNCTION public.validate_agent_version_voice();

CREATE OR REPLACE FUNCTION public.prevent_agent_version_mutation()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'published agent versions are immutable';
END;
$$;

CREATE TRIGGER agent_versions_immutable
BEFORE UPDATE OR DELETE ON public.agent_versions
FOR EACH ROW EXECUTE FUNCTION public.prevent_agent_version_mutation();

CREATE TABLE public.scheduled_calls (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES public.users(id) ON DELETE RESTRICT,
    scheduled_for timestamptz NOT NULL,
    timezone text NOT NULL,
    status text NOT NULL DEFAULT 'pending',
    eventbridge_schedule_id text UNIQUE,
    triggered_at timestamptz,
    canceled_at timestamptz,
    failure_reason text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, user_id),
    CONSTRAINT scheduled_calls_status_check CHECK (
        status IN ('pending', 'triggered', 'canceled', 'failed')
    )
);

CREATE INDEX scheduled_calls_due_idx
    ON public.scheduled_calls (scheduled_for)
    WHERE status = 'pending';
CREATE INDEX scheduled_calls_user_idx
    ON public.scheduled_calls (user_id, scheduled_for DESC);

CREATE TABLE public.calls (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES public.users(id) ON DELETE RESTRICT,
    agent_version_id uuid NOT NULL,
    caller_profile_id uuid NOT NULL,
    voice_id uuid NOT NULL REFERENCES public.voices(id) ON DELETE RESTRICT,
    contact_id uuid,
    outbound_phone_number_id uuid,
    scheduled_call_id uuid UNIQUE,
    to_phone_e164 text NOT NULL,
    from_phone_e164 text NOT NULL,
    instructions text,
    caller_context_fields text[] NOT NULL DEFAULT '{}',
    caller_snapshot jsonb NOT NULL,
    contact_snapshot jsonb NOT NULL,
    voice_snapshot jsonb NOT NULL,
    idempotency_key text NOT NULL,
    status text NOT NULL,
    livekit_room text UNIQUE,
    sip_participant_id text UNIQUE,
    dialed_at timestamptz,
    answered_at timestamptz,
    ended_at timestamptz,
    duration_seconds integer,
    ring_seconds integer,
    conversation_seconds integer,
    hold_seconds integer,
    hold_count integer,
    failure_code text,
    failure_reason text,
    do_not_call_override_reason text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, user_id),
    UNIQUE (user_id, idempotency_key),
    FOREIGN KEY (agent_version_id, user_id)
        REFERENCES public.agent_versions(id, user_id) ON DELETE RESTRICT,
    FOREIGN KEY (caller_profile_id, user_id)
        REFERENCES public.caller_profiles(id, user_id) ON DELETE RESTRICT,
    FOREIGN KEY (contact_id, user_id)
        REFERENCES public.contacts(id, user_id) ON DELETE RESTRICT,
    FOREIGN KEY (outbound_phone_number_id, user_id)
        REFERENCES public.phone_numbers(id, user_id) ON DELETE RESTRICT,
    FOREIGN KEY (scheduled_call_id, user_id)
        REFERENCES public.scheduled_calls(id, user_id) ON DELETE RESTRICT,
    CONSTRAINT calls_to_phone_e164_check CHECK (to_phone_e164 ~ '^\+[1-9][0-9]{7,14}$'),
    CONSTRAINT calls_from_phone_e164_check CHECK (from_phone_e164 ~ '^\+[1-9][0-9]{7,14}$'),
    CONSTRAINT calls_status_check CHECK (
        status IN ('scheduled', 'queued', 'starting', 'ringing', 'active', 'completed', 'failed', 'canceled')
    ),
    CONSTRAINT calls_context_fields_check CHECK (
        caller_context_fields <@ ARRAY[
            'preferred_name', 'legal_name', 'date_of_birth', 'email',
            'callback_phone', 'address', 'business_name',
            'business_description', 'business_website'
        ]::text[]
    ),
    CONSTRAINT calls_caller_snapshot_object CHECK (jsonb_typeof(caller_snapshot) = 'object'),
    CONSTRAINT calls_contact_snapshot_object CHECK (jsonb_typeof(contact_snapshot) = 'object'),
    CONSTRAINT calls_voice_snapshot_object CHECK (jsonb_typeof(voice_snapshot) = 'object'),
    CONSTRAINT calls_duration_check CHECK (
        (duration_seconds IS NULL OR duration_seconds >= 0) AND
        (ring_seconds IS NULL OR ring_seconds >= 0) AND
        (conversation_seconds IS NULL OR conversation_seconds >= 0) AND
        (hold_seconds IS NULL OR hold_seconds >= 0) AND
        (hold_count IS NULL OR hold_count >= 0)
    )
);

CREATE INDEX calls_user_history_idx ON public.calls (user_id, created_at DESC);
CREATE INDEX calls_user_status_idx ON public.calls (user_id, status, created_at DESC);
CREATE INDEX calls_dispatch_idx ON public.calls (created_at)
    WHERE status IN ('queued', 'scheduled');

CREATE OR REPLACE FUNCTION public.validate_call_voice_and_contact()
RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    voice_provider text;
    voice_status text;
    version_tts_provider text;
    contact_dnc timestamptz;
    contact_archived timestamptz;
BEGIN
    SELECT v.provider, v.status, av.tts_provider
      INTO voice_provider, voice_status, version_tts_provider
      FROM public.voices v
      JOIN public.agent_versions av
        ON av.id = NEW.agent_version_id AND av.user_id = NEW.user_id
     WHERE v.id = NEW.voice_id;

    IF voice_provider IS NULL THEN
        RAISE EXCEPTION 'voice or agent version does not exist';
    END IF;
    IF voice_status <> 'active' THEN
        RAISE EXCEPTION 'selected voice is inactive';
    END IF;
    IF voice_provider <> version_tts_provider THEN
        RAISE EXCEPTION 'selected voice is incompatible with agent TTS provider';
    END IF;

    IF NEW.contact_id IS NOT NULL THEN
        SELECT do_not_call_at, archived_at
          INTO contact_dnc, contact_archived
          FROM public.contacts
         WHERE id = NEW.contact_id AND user_id = NEW.user_id;

        IF contact_archived IS NOT NULL THEN
            RAISE EXCEPTION 'archived contacts cannot be called';
        END IF;
        IF contact_dnc IS NOT NULL AND nullif(btrim(NEW.do_not_call_override_reason), '') IS NULL THEN
            RAISE EXCEPTION 'contact is marked do-not-call';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER calls_validate_voice_and_contact
BEFORE INSERT OR UPDATE OF agent_version_id, voice_id, contact_id, do_not_call_override_reason
ON public.calls
FOR EACH ROW EXECUTE FUNCTION public.validate_call_voice_and_contact();

CREATE TABLE public.call_transcripts (
    call_id uuid PRIMARY KEY,
    user_id uuid NOT NULL,
    schema_version smallint NOT NULL DEFAULT 1,
    source text NOT NULL,
    document jsonb NOT NULL,
    finalized_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (call_id, user_id)
        REFERENCES public.calls(id, user_id) ON DELETE RESTRICT,
    CONSTRAINT call_transcripts_schema_version_check CHECK (schema_version > 0),
    CONSTRAINT call_transcripts_document_object CHECK (jsonb_typeof(document) = 'object')
);

CREATE TABLE public.call_analysis (
    call_id uuid PRIMARY KEY,
    user_id uuid NOT NULL,
    status text NOT NULL DEFAULT 'pending',
    outcome text,
    goal_completed boolean,
    confidence numeric(5,4),
    summary text,
    callback_required boolean NOT NULL DEFAULT false,
    do_not_call boolean NOT NULL DEFAULT false,
    model_provider text,
    model_name text,
    structured_result jsonb NOT NULL DEFAULT '{}',
    attempt_count integer NOT NULL DEFAULT 0,
    last_error text,
    analyzed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (call_id, user_id)
        REFERENCES public.calls(id, user_id) ON DELETE RESTRICT,
    CONSTRAINT call_analysis_status_check CHECK (status IN ('pending', 'processing', 'completed', 'failed')),
    CONSTRAINT call_analysis_confidence_check CHECK (confidence IS NULL OR confidence BETWEEN 0 AND 1),
    CONSTRAINT call_analysis_attempt_count_check CHECK (attempt_count >= 0),
    CONSTRAINT call_analysis_result_object CHECK (jsonb_typeof(structured_result) = 'object')
);

CREATE TABLE public.recordings (
    id uuid PRIMARY KEY,
    call_id uuid NOT NULL UNIQUE,
    user_id uuid NOT NULL,
    object_key text NOT NULL UNIQUE,
    status text NOT NULL DEFAULT 'pending',
    mime_type text,
    size_bytes bigint,
    duration_seconds integer,
    sha256 text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (call_id, user_id)
        REFERENCES public.calls(id, user_id) ON DELETE RESTRICT,
    CONSTRAINT recordings_status_check CHECK (status IN ('pending', 'ready', 'failed', 'deleted')),
    CONSTRAINT recordings_size_check CHECK (size_bytes IS NULL OR size_bytes >= 0),
    CONSTRAINT recordings_duration_check CHECK (duration_seconds IS NULL OR duration_seconds >= 0)
);

CREATE TABLE public.credit_accounts (
    user_id uuid PRIMARY KEY REFERENCES public.users(id) ON DELETE RESTRICT,
    currency char(3) NOT NULL DEFAULT 'USD',
    balance_cents bigint NOT NULL DEFAULT 0,
    reserved_cents bigint NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT credit_accounts_currency_check CHECK (currency = 'USD'),
    CONSTRAINT credit_accounts_balance_check CHECK (balance_cents >= 0),
    CONSTRAINT credit_accounts_reserved_check CHECK (
        reserved_cents >= 0 AND reserved_cents <= balance_cents
    )
);

CREATE TABLE public.credit_purchases (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES public.credit_accounts(user_id) ON DELETE RESTRICT,
    stripe_checkout_session_id text UNIQUE,
    stripe_payment_intent_id text UNIQUE,
    amount_cents bigint NOT NULL,
    currency char(3) NOT NULL DEFAULT 'USD',
    status text NOT NULL DEFAULT 'pending',
    paid_at timestamptz,
    refunded_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT credit_purchases_amount_check CHECK (amount_cents > 0),
    CONSTRAINT credit_purchases_currency_check CHECK (currency = 'USD'),
    CONSTRAINT credit_purchases_status_check CHECK (status IN ('pending', 'paid', 'failed', 'refunded'))
);

CREATE INDEX credit_purchases_user_idx ON public.credit_purchases (user_id, created_at DESC);

CREATE TABLE public.coupons (
    id uuid PRIMARY KEY,
    code text,
    name text NOT NULL,
    description text,
    redemption_mode text NOT NULL,
    eligibility text NOT NULL,
    credit_amount_cents bigint NOT NULL,
    starts_at timestamptz NOT NULL,
    ends_at timestamptz,
    max_total_redemptions integer,
    redemption_count integer NOT NULL DEFAULT 0,
    status text NOT NULL DEFAULT 'active',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT coupons_name_nonempty CHECK (btrim(name) <> ''),
    CONSTRAINT coupons_mode_check CHECK (redemption_mode IN ('automatic', 'code')),
    CONSTRAINT coupons_code_required_check CHECK (
        redemption_mode <> 'code' OR (code IS NOT NULL AND btrim(code) <> '')
    ),
    CONSTRAINT coupons_eligibility_check CHECK (eligibility IN ('new_user', 'all_users')),
    CONSTRAINT coupons_amount_check CHECK (credit_amount_cents > 0),
    CONSTRAINT coupons_window_check CHECK (ends_at IS NULL OR ends_at > starts_at),
    CONSTRAINT coupons_max_redemptions_check CHECK (
        max_total_redemptions IS NULL OR max_total_redemptions > 0
    ),
    CONSTRAINT coupons_redemption_count_check CHECK (
        redemption_count >= 0 AND
        (max_total_redemptions IS NULL OR redemption_count <= max_total_redemptions)
    ),
    CONSTRAINT coupons_status_check CHECK (status IN ('draft', 'active', 'paused', 'ended'))
);

CREATE UNIQUE INDEX coupons_normalized_code_key
    ON public.coupons (upper(btrim(code)))
    WHERE code IS NOT NULL;
CREATE INDEX coupons_active_window_idx ON public.coupons (starts_at, ends_at)
    WHERE status = 'active';

CREATE TABLE public.credit_reservations (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES public.credit_accounts(user_id) ON DELETE RESTRICT,
    call_id uuid NOT NULL UNIQUE,
    reserved_cents bigint NOT NULL,
    settled_cents bigint,
    rate_snapshot jsonb NOT NULL,
    status text NOT NULL DEFAULT 'active',
    reserved_at timestamptz NOT NULL DEFAULT now(),
    settled_at timestamptz,
    released_at timestamptz,
    FOREIGN KEY (call_id, user_id)
        REFERENCES public.calls(id, user_id) ON DELETE RESTRICT,
    CONSTRAINT credit_reservations_reserved_check CHECK (reserved_cents > 0),
    CONSTRAINT credit_reservations_settled_check CHECK (
        settled_cents IS NULL OR settled_cents BETWEEN 0 AND reserved_cents
    ),
    CONSTRAINT credit_reservations_rate_object CHECK (jsonb_typeof(rate_snapshot) = 'object'),
    CONSTRAINT credit_reservations_status_check CHECK (status IN ('active', 'settled', 'released'))
);

CREATE INDEX credit_reservations_user_status_idx
    ON public.credit_reservations (user_id, status);

CREATE TABLE public.credit_ledger_entries (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES public.credit_accounts(user_id) ON DELETE RESTRICT,
    entry_type text NOT NULL,
    amount_cents bigint NOT NULL,
    balance_after_cents bigint NOT NULL,
    call_id uuid,
    purchase_id uuid REFERENCES public.credit_purchases(id) ON DELETE RESTRICT,
    coupon_id uuid REFERENCES public.coupons(id) ON DELETE RESTRICT,
    idempotency_key text NOT NULL UNIQUE,
    metadata jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (call_id, user_id)
        REFERENCES public.calls(id, user_id) ON DELETE RESTRICT,
    CONSTRAINT credit_ledger_type_check CHECK (
        entry_type IN ('purchase', 'coupon_grant', 'call_debit', 'refund', 'adjustment')
    ),
    CONSTRAINT credit_ledger_amount_nonzero CHECK (amount_cents <> 0),
    CONSTRAINT credit_ledger_balance_check CHECK (balance_after_cents >= 0),
    CONSTRAINT credit_ledger_metadata_object CHECK (jsonb_typeof(metadata) = 'object')
);

CREATE INDEX credit_ledger_user_created_idx
    ON public.credit_ledger_entries (user_id, created_at DESC);
CREATE UNIQUE INDEX credit_ledger_one_call_debit_key
    ON public.credit_ledger_entries (call_id)
    WHERE entry_type = 'call_debit';
CREATE UNIQUE INDEX credit_ledger_one_purchase_key
    ON public.credit_ledger_entries (purchase_id)
    WHERE entry_type = 'purchase';

CREATE TABLE public.coupon_redemptions (
    id uuid PRIMARY KEY,
    coupon_id uuid NOT NULL REFERENCES public.coupons(id) ON DELETE RESTRICT,
    user_id uuid NOT NULL REFERENCES public.credit_accounts(user_id) ON DELETE RESTRICT,
    ledger_entry_id uuid NOT NULL UNIQUE REFERENCES public.credit_ledger_entries(id) ON DELETE RESTRICT,
    redemption_source text NOT NULL,
    idempotency_key text NOT NULL UNIQUE,
    redeemed_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (coupon_id, user_id),
    CONSTRAINT coupon_redemptions_source_check CHECK (redemption_source IN ('automatic', 'code'))
);

CREATE INDEX coupon_redemptions_user_idx
    ON public.coupon_redemptions (user_id, redeemed_at DESC);

CREATE TABLE public.usage_records (
    id uuid PRIMARY KEY,
    call_id uuid NOT NULL UNIQUE,
    user_id uuid NOT NULL,
    ledger_entry_id uuid NOT NULL UNIQUE REFERENCES public.credit_ledger_entries(id) ON DELETE RESTRICT,
    billable_seconds integer NOT NULL,
    carrier_cost_micros bigint NOT NULL DEFAULT 0,
    stt_cost_micros bigint NOT NULL DEFAULT 0,
    llm_cost_micros bigint NOT NULL DEFAULT 0,
    tts_cost_micros bigint NOT NULL DEFAULT 0,
    total_provider_cost_micros bigint NOT NULL,
    charged_cents bigint NOT NULL,
    provider_currency char(3) NOT NULL DEFAULT 'USD',
    conversion_snapshot jsonb NOT NULL DEFAULT '{}',
    rate_snapshot jsonb NOT NULL,
    finalized_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (call_id, user_id)
        REFERENCES public.calls(id, user_id) ON DELETE RESTRICT,
    CONSTRAINT usage_records_billable_check CHECK (billable_seconds >= 0),
    CONSTRAINT usage_records_costs_check CHECK (
        carrier_cost_micros >= 0 AND stt_cost_micros >= 0 AND
        llm_cost_micros >= 0 AND tts_cost_micros >= 0 AND
        total_provider_cost_micros >= 0 AND charged_cents >= 0
    ),
    CONSTRAINT usage_records_conversion_object CHECK (jsonb_typeof(conversion_snapshot) = 'object'),
    CONSTRAINT usage_records_rate_object CHECK (jsonb_typeof(rate_snapshot) = 'object')
);

CREATE TABLE public.integration_events (
    id uuid PRIMARY KEY,
    provider text NOT NULL,
    external_event_id text NOT NULL,
    event_type text NOT NULL,
    payload jsonb NOT NULL,
    status text NOT NULL DEFAULT 'pending',
    attempt_count integer NOT NULL DEFAULT 0,
    last_error text,
    received_at timestamptz NOT NULL DEFAULT now(),
    processed_at timestamptz,
    UNIQUE (provider, external_event_id),
    CONSTRAINT integration_events_payload_object CHECK (jsonb_typeof(payload) = 'object'),
    CONSTRAINT integration_events_status_check CHECK (status IN ('pending', 'processing', 'processed', 'failed')),
    CONSTRAINT integration_events_attempt_check CHECK (attempt_count >= 0)
);

CREATE INDEX integration_events_pending_idx
    ON public.integration_events (received_at)
    WHERE status IN ('pending', 'failed');

CREATE TABLE public.outbox_events (
    id uuid PRIMARY KEY,
    event_type text NOT NULL,
    aggregate_type text NOT NULL,
    aggregate_id uuid,
    payload jsonb NOT NULL,
    status text NOT NULL DEFAULT 'pending',
    attempt_count integer NOT NULL DEFAULT 0,
    available_at timestamptz NOT NULL DEFAULT now(),
    locked_at timestamptz,
    published_at timestamptz,
    last_error text,
    idempotency_key text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT outbox_events_payload_object CHECK (jsonb_typeof(payload) = 'object'),
    CONSTRAINT outbox_events_status_check CHECK (status IN ('pending', 'processing', 'published', 'failed')),
    CONSTRAINT outbox_events_attempt_check CHECK (attempt_count >= 0)
);

CREATE INDEX outbox_events_available_idx
    ON public.outbox_events (available_at, created_at)
    WHERE status IN ('pending', 'failed');

CREATE TABLE public.notification_endpoints (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES public.users(id) ON DELETE RESTRICT,
    platform text NOT NULL,
    token text NOT NULL UNIQUE,
    enabled boolean NOT NULL DEFAULT true,
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT notification_endpoints_platform_check CHECK (platform IN ('android', 'web'))
);

CREATE INDEX notification_endpoints_user_idx
    ON public.notification_endpoints (user_id, enabled);

CREATE TABLE public.notifications (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES public.users(id) ON DELETE RESTRICT,
    call_id uuid,
    notification_type text NOT NULL,
    payload jsonb NOT NULL DEFAULT '{}',
    status text NOT NULL DEFAULT 'pending',
    sent_at timestamptz,
    read_at timestamptz,
    last_error text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (call_id, user_id)
        REFERENCES public.calls(id, user_id) ON DELETE RESTRICT,
    CONSTRAINT notifications_payload_object CHECK (jsonb_typeof(payload) = 'object'),
    CONSTRAINT notifications_status_check CHECK (status IN ('pending', 'sent', 'failed'))
);

CREATE INDEX notifications_user_idx ON public.notifications (user_id, created_at DESC);

CREATE TABLE public.user_consents (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES public.users(id) ON DELETE RESTRICT,
    consent_type text NOT NULL,
    policy_version text NOT NULL,
    accepted_at timestamptz NOT NULL,
    accepted_ip inet,
    user_agent text,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, consent_type, policy_version)
);

CREATE INDEX user_consents_user_idx ON public.user_consents (user_id, accepted_at DESC);

CREATE TRIGGER users_set_updated_at BEFORE UPDATE ON public.users
FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER addresses_set_updated_at BEFORE UPDATE ON public.addresses
FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER voices_set_updated_at BEFORE UPDATE ON public.voices
FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER phone_numbers_set_updated_at BEFORE UPDATE ON public.phone_numbers
FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER caller_profiles_set_updated_at BEFORE UPDATE ON public.caller_profiles
FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER contacts_set_updated_at BEFORE UPDATE ON public.contacts
FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER agents_set_updated_at BEFORE UPDATE ON public.agents
FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER scheduled_calls_set_updated_at BEFORE UPDATE ON public.scheduled_calls
FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER calls_set_updated_at BEFORE UPDATE ON public.calls
FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER call_transcripts_set_updated_at BEFORE UPDATE ON public.call_transcripts
FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER call_analysis_set_updated_at BEFORE UPDATE ON public.call_analysis
FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER recordings_set_updated_at BEFORE UPDATE ON public.recordings
FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER credit_accounts_set_updated_at BEFORE UPDATE ON public.credit_accounts
FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER credit_purchases_set_updated_at BEFORE UPDATE ON public.credit_purchases
FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER coupons_set_updated_at BEFORE UPDATE ON public.coupons
FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER outbox_events_set_updated_at BEFORE UPDATE ON public.outbox_events
FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER notification_endpoints_set_updated_at BEFORE UPDATE ON public.notification_endpoints
FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER notifications_set_updated_at BEFORE UPDATE ON public.notifications
FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();

-- Supabase Auth provisions the public application profile and credit account.
-- Coupon application is queued so an unavailable promotion never blocks signup.
CREATE OR REPLACE FUNCTION public.handle_auth_user_created()
RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = ''
AS $$
BEGIN
    IF NEW.email IS NULL OR btrim(NEW.email) = '' THEN
        RAISE EXCEPTION 'an email address is required';
    END IF;

    INSERT INTO public.users (
        id,
        email,
        email_verified_at,
        legal_first_name,
        legal_last_name,
        preferred_name,
        preferred_language,
        timezone
    ) VALUES (
        NEW.id,
        NEW.email,
        NEW.email_confirmed_at,
        nullif(btrim(NEW.raw_user_meta_data ->> 'first_name'), ''),
        nullif(btrim(NEW.raw_user_meta_data ->> 'last_name'), ''),
        nullif(btrim(NEW.raw_user_meta_data ->> 'preferred_name'), ''),
        coalesce(nullif(btrim(NEW.raw_user_meta_data ->> 'language'), ''), 'en'),
        coalesce(nullif(btrim(NEW.raw_user_meta_data ->> 'timezone'), ''), 'UTC')
    );

    INSERT INTO public.credit_accounts (user_id) VALUES (NEW.id);

    INSERT INTO public.outbox_events (
        id,
        event_type,
        aggregate_type,
        aggregate_id,
        payload,
        idempotency_key
    ) VALUES (
        gen_random_uuid(),
        'user.onboarded',
        'user',
        NEW.id,
        jsonb_build_object('user_id', NEW.id),
        'user-onboarded:' || NEW.id::text
    );

    RETURN NEW;
END;
$$;

CREATE OR REPLACE FUNCTION public.handle_auth_user_updated()
RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = ''
AS $$
BEGIN
    UPDATE public.users
       SET email = NEW.email,
           email_verified_at = NEW.email_confirmed_at
     WHERE id = NEW.id;
    RETURN NEW;
END;
$$;

CREATE TRIGGER on_auth_user_created
AFTER INSERT ON auth.users
FOR EACH ROW EXECUTE FUNCTION public.handle_auth_user_created();

CREATE TRIGGER on_auth_user_updated
AFTER UPDATE OF email, email_confirmed_at ON auth.users
FOR EACH ROW EXECUTE FUNCTION public.handle_auth_user_updated();

-- All public tables are protected even though normal writes flow through the Go
-- API. The service role bypasses RLS; authenticated users receive read-only,
-- owner-scoped access for safe future Supabase client usage.
ALTER TABLE public.users ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.addresses ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.voices ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.phone_numbers ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.caller_profiles ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.contacts ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.agents ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.agent_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.scheduled_calls ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.calls ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.call_transcripts ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.call_analysis ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.recordings ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.credit_accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.credit_purchases ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.coupons ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.credit_reservations ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.credit_ledger_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.coupon_redemptions ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.usage_records ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.integration_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.outbox_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.notification_endpoints ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.notifications ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.user_consents ENABLE ROW LEVEL SECURITY;

CREATE POLICY users_select_own ON public.users
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = id);
CREATE POLICY addresses_select_own ON public.addresses
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY voices_select_active ON public.voices
FOR SELECT TO authenticated USING (status = 'active');
CREATE POLICY phone_numbers_select_own ON public.phone_numbers
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY caller_profiles_select_own ON public.caller_profiles
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY contacts_select_own ON public.contacts
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY agents_select_own ON public.agents
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY agent_versions_select_own ON public.agent_versions
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY scheduled_calls_select_own ON public.scheduled_calls
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY calls_select_own ON public.calls
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY call_transcripts_select_own ON public.call_transcripts
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY call_analysis_select_own ON public.call_analysis
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY recordings_select_own ON public.recordings
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY credit_accounts_select_own ON public.credit_accounts
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY credit_purchases_select_own ON public.credit_purchases
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY credit_reservations_select_own ON public.credit_reservations
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY credit_ledger_select_own ON public.credit_ledger_entries
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY coupon_redemptions_select_own ON public.coupon_redemptions
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY usage_records_select_own ON public.usage_records
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY notification_endpoints_select_own ON public.notification_endpoints
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY notifications_select_own ON public.notifications
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);
CREATE POLICY user_consents_select_own ON public.user_consents
FOR SELECT TO authenticated USING ((SELECT auth.uid()) = user_id);

REVOKE ALL ON ALL TABLES IN SCHEMA public FROM anon, authenticated;
GRANT SELECT ON public.users, public.addresses, public.voices,
    public.phone_numbers, public.caller_profiles, public.contacts,
    public.agents, public.agent_versions, public.scheduled_calls, public.calls,
    public.call_transcripts, public.call_analysis, public.recordings,
    public.credit_accounts, public.credit_purchases, public.credit_reservations,
    public.credit_ledger_entries, public.coupon_redemptions,
    public.usage_records, public.notification_endpoints, public.notifications,
    public.user_consents
TO authenticated;
GRANT ALL ON ALL TABLES IN SCHEMA public TO service_role;
GRANT EXECUTE ON ALL FUNCTIONS IN SCHEMA public TO service_role;
