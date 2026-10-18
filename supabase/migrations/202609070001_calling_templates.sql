ALTER TABLE public.agents
    ADD COLUMN template_kind text NOT NULL DEFAULT 'custom';

ALTER TABLE public.agents
    ADD CONSTRAINT agents_template_kind_check
    CHECK (template_kind IN ('custom', 'restaurant_booking'));

CREATE UNIQUE INDEX agents_one_restaurant_booking_template_per_user
    ON public.agents (user_id)
    WHERE template_kind = 'restaurant_booking' AND archived_at IS NULL;

CREATE OR REPLACE FUNCTION public.enqueue_default_calling_template()
RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = ''
AS $$
BEGIN
    INSERT INTO public.outbox_events (
        id,
        event_type,
        aggregate_type,
        aggregate_id,
        payload,
        idempotency_key
    ) VALUES (
        gen_random_uuid(),
        'calling_template.provision_default',
        'user',
        NEW.id,
        jsonb_build_object('user_id', NEW.id),
        'calling-template-provision-default:' || NEW.id::text
    )
    ON CONFLICT (idempotency_key) DO NOTHING;

    RETURN NEW;
END;
$$;

CREATE TRIGGER users_enqueue_default_calling_template
AFTER INSERT ON public.users
FOR EACH ROW EXECUTE FUNCTION public.enqueue_default_calling_template();

INSERT INTO public.outbox_events (
    id,
    event_type,
    aggregate_type,
    aggregate_id,
    payload,
    idempotency_key
)
SELECT
    gen_random_uuid(),
    'calling_template.provision_default',
    'user',
    users.id,
    jsonb_build_object('user_id', users.id),
    'calling-template-provision-default:' || users.id::text
FROM public.users
ON CONFLICT (idempotency_key) DO NOTHING;
