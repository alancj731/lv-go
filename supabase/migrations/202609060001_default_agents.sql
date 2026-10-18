ALTER TABLE public.agents
    ADD COLUMN is_default boolean NOT NULL DEFAULT false;

-- Preserve the previously selected first agent for existing accounts.
WITH ranked AS (
    SELECT id, row_number() OVER (PARTITION BY user_id ORDER BY created_at DESC, id) AS position
    FROM public.agents
    WHERE archived_at IS NULL
)
UPDATE public.agents SET is_default = true
WHERE id IN (SELECT id FROM ranked WHERE position = 1);

CREATE UNIQUE INDEX agents_one_default_per_user_idx
    ON public.agents (user_id)
    WHERE is_default AND archived_at IS NULL;

ALTER TABLE public.agents ADD CONSTRAINT agents_default_not_archived
    CHECK (NOT is_default OR archived_at IS NULL);
