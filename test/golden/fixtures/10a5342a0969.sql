SET search_path = public;

--
-- Lọc: search.search_log WHERE result_count > 0 AND created_at > now() - interval '7 days'
--

ALTER TABLE search.search_log DISABLE TRIGGER ALL;
ALTER TABLE search.search_log ENABLE TRIGGER ALL;

