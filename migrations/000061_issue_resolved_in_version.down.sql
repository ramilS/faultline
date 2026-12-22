ALTER TABLE issues DROP COLUMN resolved_in_version;
UPDATE issues SET resolved_in_release = NULL WHERE resolved_in_release IS NOT NULL;
