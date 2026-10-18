-- Calls may use the platform's shared carrier line, so the line is not
-- required to belong to the user who created the call.
ALTER TABLE public.calls
    DROP CONSTRAINT IF EXISTS calls_outbound_phone_number_id_user_id_fkey;

ALTER TABLE public.calls
    ADD CONSTRAINT calls_outbound_phone_number_id_fkey
    FOREIGN KEY (outbound_phone_number_id)
    REFERENCES public.phone_numbers(id)
    ON DELETE RESTRICT;
