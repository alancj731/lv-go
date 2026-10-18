-- Checkout request keys make API retries converge on one Stripe Session. Existing
-- purchases predate this API, so the new fields remain nullable for those rows.
ALTER TABLE public.credit_purchases
    ADD COLUMN checkout_idempotency_key text,
    ADD COLUMN stripe_checkout_url text;

CREATE UNIQUE INDEX credit_purchases_user_idempotency_key
    ON public.credit_purchases (user_id, checkout_idempotency_key)
    WHERE checkout_idempotency_key IS NOT NULL;

-- Give every newly registered user a guaranteed $5 trial balance. The account and
-- immutable ledger entry are created by the auth trigger in the same transaction as
-- the application user, so signup can never produce only half of the grant.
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

    INSERT INTO public.credit_accounts (user_id, balance_cents)
    VALUES (NEW.id, 500);

    INSERT INTO public.credit_ledger_entries (
        id,
        user_id,
        entry_type,
        amount_cents,
        balance_after_cents,
        idempotency_key,
        metadata
    ) VALUES (
        gen_random_uuid(),
        NEW.id,
        'adjustment',
        500,
        500,
        'signup-credit:' || NEW.id::text,
        jsonb_build_object('reason', 'signup_trial')
    );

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

COMMENT ON FUNCTION public.handle_auth_user_created() IS
    'Creates the application user, a $5 USD trial credit with ledger entry, and the onboarding event.';
