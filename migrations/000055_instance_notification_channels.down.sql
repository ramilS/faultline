DROP TABLE notification_channel_projects;
DELETE FROM notification_channels WHERE project_id IS NULL;
DROP INDEX notification_channels_instance_idx;
ALTER TABLE notification_channels
    DROP CONSTRAINT notification_channels_all_projects_instance_only,
    DROP COLUMN all_projects,
    ALTER COLUMN project_id SET NOT NULL;
