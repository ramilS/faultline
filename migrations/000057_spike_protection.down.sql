DELETE FROM notification_deliveries WHERE trigger = 'spike';
DROP INDEX notification_deliveries_spike_idx;
ALTER TABLE notification_deliveries DROP CONSTRAINT notification_deliveries_subject_check;
ALTER TABLE notification_deliveries DROP CONSTRAINT notification_deliveries_trigger_check;
ALTER TABLE notification_deliveries
    DROP COLUMN spike_id,
    ALTER COLUMN issue_id SET NOT NULL,
    ADD CONSTRAINT notification_deliveries_trigger_check CHECK (trigger IN (
        'new', 'regression', 'escalation', 'threshold', 'resolved', 'ignored', 'unresolved', 'release'
    ));
ALTER TABLE notification_channels DROP COLUMN notify_spike;
DROP TABLE project_spikes;
DROP TABLE project_event_counts;
ALTER TABLE projects
    DROP COLUMN spike_protection_enabled,
    DROP COLUMN spike_protection_multiplier,
    DROP COLUMN spike_protection_floor_per_hour;
