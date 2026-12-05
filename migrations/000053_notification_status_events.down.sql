ALTER TABLE releases DROP COLUMN first_event_at;
DELETE FROM notification_deliveries WHERE trigger IN ('resolved', 'ignored', 'unresolved', 'release');
ALTER TABLE notification_deliveries DROP CONSTRAINT notification_deliveries_trigger_check;
ALTER TABLE notification_deliveries
    DROP COLUMN release,
    ADD CONSTRAINT notification_deliveries_trigger_check CHECK (trigger IN ('new', 'regression', 'escalation', 'threshold'));
ALTER TABLE notification_channels
    DROP COLUMN notify_resolved,
    DROP COLUMN notify_ignored,
    DROP COLUMN notify_unresolved,
    DROP COLUMN notify_release;
