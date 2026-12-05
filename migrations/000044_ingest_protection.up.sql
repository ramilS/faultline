-- Browser origins a project accepts events from (internal/alloweddomains),
-- empty for every origin; and the events a minute it accepts across all of its
-- keys, NULL for no project-wide limit.
ALTER TABLE projects
    ADD COLUMN allowed_domains text[] NOT NULL DEFAULT '{}',
    ADD COLUMN event_rate_limit_per_minute integer
        CHECK (event_rate_limit_per_minute BETWEEN 1 AND 1000000);
