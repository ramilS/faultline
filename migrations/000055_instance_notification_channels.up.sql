-- Instance-wide notification channels (internal/notify): owner-managed, with
-- no project of their own. One applies to every project when all_projects is
-- set, otherwise to the projects listed in notification_channel_projects.
ALTER TABLE notification_channels
    ALTER COLUMN project_id DROP NOT NULL,
    ADD COLUMN all_projects boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT notification_channels_all_projects_instance_only CHECK (project_id IS NULL OR NOT all_projects);

CREATE INDEX notification_channels_instance_idx ON notification_channels (id) WHERE project_id IS NULL;

CREATE TABLE notification_channel_projects (
    channel_id bigint NOT NULL REFERENCES notification_channels(id) ON DELETE CASCADE,
    project_id bigint NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    PRIMARY KEY (channel_id, project_id)
);

CREATE INDEX notification_channel_projects_project_idx ON notification_channel_projects (project_id);
