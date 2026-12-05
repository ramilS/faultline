-- User feedback from Sentry SDKs (feedback and legacy user_report envelope
-- items). issue_id is resolved from associated_event_id when either side is
-- persisted; it stays NULL for feedback that names no event or whose event
-- has not been stored. The retention policy is reconciled to
-- FAULTLINE_EVENT_RETENTION_DAYS by "faultline migrate up".
CREATE TABLE user_feedback (
    project_id          bigint NOT NULL,
    feedback_id         uuid NOT NULL,
    associated_event_id uuid,
    issue_id            bigint,
    received_at         timestamptz NOT NULL,
    source              text NOT NULL,
    name                text,
    contact_email       text,
    message             text NOT NULL,
    url                 text,
    environment         text,
    release             text
);

SELECT create_hypertable('user_feedback', 'received_at', chunk_time_interval => INTERVAL '7 days');
CREATE INDEX user_feedback_issue_idx ON user_feedback (issue_id, received_at DESC) WHERE issue_id IS NOT NULL;
CREATE INDEX user_feedback_project_idx ON user_feedback (project_id, received_at DESC);
CREATE INDEX user_feedback_unlinked_idx ON user_feedback (project_id, associated_event_id)
    WHERE issue_id IS NULL AND associated_event_id IS NOT NULL;

SELECT add_retention_policy('user_feedback', INTERVAL '30 days');
