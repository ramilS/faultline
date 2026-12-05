DROP TABLE inbound_filter_drops;
ALTER TABLE projects
    DROP COLUMN inbound_filter_rules,
    DROP COLUMN inbound_filter_presets;
