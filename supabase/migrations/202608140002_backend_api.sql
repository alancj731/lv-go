-- API-level idempotency requires detecting reuse of a key with different input.
ALTER TABLE public.calls
  ADD COLUMN request_fingerprint text;

UPDATE public.calls
SET request_fingerprint = 'legacy:' || id::text
WHERE request_fingerprint IS NULL;

ALTER TABLE public.calls
  ALTER COLUMN request_fingerprint SET NOT NULL;

ALTER TABLE public.calls
    ADD CONSTRAINT calls_request_fingerprint_nonempty
    CHECK (btrim(request_fingerprint) <> '');
