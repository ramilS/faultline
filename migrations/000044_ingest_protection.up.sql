-- Browser origins a project accepts events from (internal/alloweddomains).
-- Empty accepts every origin.
ALTER TABLE projects
    ADD COLUMN allowed_domains text[] NOT NULL DEFAULT '{}';
