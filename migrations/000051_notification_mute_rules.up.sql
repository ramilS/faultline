-- Mute rules (internal/notify.MuteRule): a delivery about an issue whose
-- title, culprit or exception type matches one is dropped unsent. A
-- channel's rules apply to it alone, a project's to all its channels.
ALTER TABLE notification_channels
    ADD COLUMN mute_rules jsonb NOT NULL DEFAULT '[]'::jsonb;

CREATE TABLE notification_project_mute_rules (
    project_id bigint PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    rules      jsonb NOT NULL DEFAULT '[]'::jsonb
);
