-- The New Call contact picker orders contacts by their most recent call, which
-- probes calls by contact_id. No existing index covers that lookup (the calls
-- indexes are keyed on user_id), so add one scoped to rows tied to a contact.
CREATE INDEX calls_contact_recent_idx
    ON public.calls (contact_id, created_at DESC)
    WHERE contact_id IS NOT NULL;
