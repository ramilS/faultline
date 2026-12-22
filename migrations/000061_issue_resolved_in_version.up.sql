-- The version issues.resolved_in_release names, in the comparable form of
-- issue.Version: ingest keeps an issue resolved while its events come from
-- older versions.
ALTER TABLE issues ADD COLUMN resolved_in_version bigint[];
