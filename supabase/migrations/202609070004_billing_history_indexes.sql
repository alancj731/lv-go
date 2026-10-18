-- Keep the two user-facing billing timelines fast as usage grows much more
-- quickly than purchases and other credit changes.
CREATE INDEX credit_ledger_user_usage_created_idx
    ON public.credit_ledger_entries (user_id, created_at DESC, id)
    WHERE entry_type = 'call_debit';

CREATE INDEX credit_ledger_user_payment_created_idx
    ON public.credit_ledger_entries (user_id, created_at DESC, id)
    WHERE entry_type <> 'call_debit';
