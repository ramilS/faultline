-- Inbound filters (internal/inboundfilter): events matching an enabled preset
-- or a rule are dropped at ingest, before grouping and storage.
ALTER TABLE projects
    ADD COLUMN inbound_filter_presets text[] NOT NULL DEFAULT '{}',
    ADD COLUMN inbound_filter_rules jsonb NOT NULL DEFAULT '[]';

-- filter_key is "preset:<id>" or "rule:<id>". Ingest counts drops in memory
-- and adds them here in batches.
CREATE TABLE inbound_filter_drops (
    project_id      bigint NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    filter_key      text NOT NULL,
    dropped         bigint NOT NULL DEFAULT 0,
    last_dropped_at timestamptz NOT NULL,
    PRIMARY KEY (project_id, filter_key)
);
