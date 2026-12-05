-- Tag filters (internal/notify.TagFilter): a channel with any is notified
-- only when the event that triggered the notification carries every listed
-- tag with a matching value.
ALTER TABLE notification_channels
    ADD COLUMN tag_filters jsonb NOT NULL DEFAULT '[]'::jsonb;
