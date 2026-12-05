-- Frequency alerts: a channel with threshold_count set is also notified when
-- an issue receives threshold_count events within threshold_window_minutes.
ALTER TABLE notification_channels
    ADD COLUMN threshold_count int,
    ADD COLUMN threshold_window_minutes int,
    ADD CONSTRAINT notification_channels_threshold_check CHECK (
        (threshold_count IS NULL) = (threshold_window_minutes IS NULL)
        AND (threshold_count IS NULL OR threshold_count BETWEEN 1 AND 100000)
        AND (threshold_window_minutes IS NULL OR threshold_window_minutes BETWEEN 1 AND 1440)
    );

-- A threshold delivery carries the rule it crossed, so editing the channel
-- while it waits in the queue does not change what the message says.
ALTER TABLE notification_deliveries DROP CONSTRAINT notification_deliveries_trigger_check;
ALTER TABLE notification_deliveries
    ADD COLUMN threshold_count int,
    ADD COLUMN threshold_window_minutes int,
    ADD CONSTRAINT notification_deliveries_trigger_check CHECK (trigger IN ('new', 'regression', 'escalation', 'threshold')),
    ADD CONSTRAINT notification_deliveries_threshold_check CHECK (
        (trigger = 'threshold') = (threshold_count IS NOT NULL AND threshold_window_minutes IS NOT NULL)
    );

-- When each (channel, issue) may fire its threshold again: the end of the
-- window that last fired, by events' received_at, plus the window. Written
-- in the batch transaction that queues the alert, so a restart or a replayed
-- batch cannot fire twice.
CREATE TABLE notification_threshold_alerts (
    channel_id     bigint NOT NULL REFERENCES notification_channels(id) ON DELETE CASCADE,
    issue_id       bigint NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    cooldown_until timestamptz NOT NULL,
    PRIMARY KEY (channel_id, issue_id)
);

CREATE INDEX notification_threshold_alerts_issue_idx ON notification_threshold_alerts (issue_id);
