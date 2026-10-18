-- Account purges must remove published agent versions, so the immutability
-- guard now covers UPDATE only. Deletion is still gated by FK RESTRICT.
DROP TRIGGER agent_versions_immutable ON public.agent_versions;

CREATE TRIGGER agent_versions_immutable
BEFORE UPDATE ON public.agent_versions
FOR EACH ROW EXECUTE FUNCTION public.prevent_agent_version_mutation();
