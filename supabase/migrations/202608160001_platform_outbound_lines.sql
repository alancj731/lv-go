-- Active outbound carrier lines are platform resources, not user-owned choices.
DROP POLICY IF EXISTS phone_numbers_select_own ON public.phone_numbers;
CREATE POLICY phone_numbers_select_active ON public.phone_numbers
FOR SELECT TO authenticated
USING (status = 'active' AND archived_at IS NULL);
