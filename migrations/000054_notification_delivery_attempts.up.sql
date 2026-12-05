-- Each channel's delivery log: one row per send attempt (queued or test),
-- with the destination's reply truncated and stripped of the channel's
-- secrets. Only the newest 100 rows per channel are kept
-- (notify.AttemptsKeptPerChannel); each insert drops the older ones.
CREATE TABLE notification_delivery_attempts (
    id            bigserial PRIMARY KEY,
    channel_id    bigint NOT NULL REFERENCES notification_channels(id) ON DELETE CASCADE,
    issue_id      bigint REFERENCES issues(id) ON DELETE SET NULL,
    trigger       text NOT NULL,
    attempt       int NOT NULL,
    attempted_at  timestamptz NOT NULL,
    status_code   int,
    response_body text NOT NULL DEFAULT '',
    error         text NOT NULL DEFAULT '',
    outcome       text NOT NULL
);

CREATE INDEX notification_delivery_attempts_channel_idx ON notification_delivery_attempts (channel_id, id DESC);
CREATE INDEX notification_delivery_attempts_issue_idx ON notification_delivery_attempts (issue_id);
