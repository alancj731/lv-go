-- Call recordings live in a private Supabase Storage bucket instead of S3.
-- Object keys are namespaced by owner: <user_id>/<yyyy>/<mm>/<call_id>.<ext>
INSERT INTO storage.buckets (id, name, public, file_size_limit, allowed_mime_types)
VALUES (
    'call-recordings',
    'call-recordings',
    false,
    524288000,
    ARRAY['audio/mpeg', 'audio/mp4', 'audio/ogg', 'audio/wav', 'audio/webm']
)
ON CONFLICT (id) DO UPDATE
SET public = EXCLUDED.public,
    file_size_limit = EXCLUDED.file_size_limit,
    allowed_mime_types = EXCLUDED.allowed_mime_types;

-- Readers may only reach objects under their own user-id prefix. Writes stay with
-- the service role (recording pipeline), so no insert/update/delete policy is granted.
DROP POLICY IF EXISTS call_recordings_select_own ON storage.objects;
CREATE POLICY call_recordings_select_own ON storage.objects
FOR SELECT TO authenticated
USING (
    bucket_id = 'call-recordings'
    AND (SELECT auth.uid())::text = (storage.foldername(name))[1]
);
