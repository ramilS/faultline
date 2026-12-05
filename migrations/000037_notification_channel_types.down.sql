DELETE FROM notification_channels WHERE kind NOT IN ('telegram', 'webhook');
ALTER TABLE notification_channels
    DROP CONSTRAINT notification_channels_headers_webhook_only,
    DROP CONSTRAINT notification_channels_template_webhook_only,
    DROP COLUMN settings,
    DROP COLUMN headers,
    DROP COLUMN body_template,
    DROP CONSTRAINT notification_channels_kind_check,
    ADD CONSTRAINT notification_channels_kind_check CHECK (kind IN ('telegram', 'webhook'));
