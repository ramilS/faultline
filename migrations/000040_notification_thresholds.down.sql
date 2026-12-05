DROP TABLE notification_threshold_alerts;

DELETE FROM notification_deliveries WHERE trigger = 'threshold';
ALTER TABLE notification_deliveries
    DROP CONSTRAINT notification_deliveries_threshold_check,
    DROP CONSTRAINT notification_deliveries_trigger_check,
    DROP COLUMN threshold_window_minutes,
    DROP COLUMN threshold_count;
ALTER TABLE notification_deliveries
    ADD CONSTRAINT notification_deliveries_trigger_check CHECK (trigger IN ('new', 'regression', 'escalation'));

ALTER TABLE notification_channels
    DROP CONSTRAINT notification_channels_threshold_check,
    DROP COLUMN threshold_window_minutes,
    DROP COLUMN threshold_count;
