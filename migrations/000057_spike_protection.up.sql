-- Spike protection per project; NULL follows the instance default
-- (FAULTLINE_SPIKE_PROTECTION_*).
ALTER TABLE projects
    ADD COLUMN spike_protection_enabled        boolean,
    ADD COLUMN spike_protection_multiplier     int CHECK (spike_protection_multiplier BETWEEN 2 AND 1000),
    ADD COLUMN spike_protection_floor_per_hour int CHECK (spike_protection_floor_per_hour BETWEEN 1 AND 10000000);

-- Error events ingest admitted, per project and minute. Every instance adds
-- its own counts, so the sum is the project's rate across all of them.
CREATE TABLE project_event_counts (
    project_id bigint NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    minute     timestamptz NOT NULL,
    accepted   bigint NOT NULL,
    PRIMARY KEY (project_id, minute)
);

CREATE INDEX project_event_counts_minute_idx ON project_event_counts (minute);

-- The week before the upgrade, from stored events, one row per hour, so the
-- usual rate is known from the start.
INSERT INTO project_event_counts (project_id, minute, accepted)
SELECT i.project_id, h.bucket, sum(h.n)
FROM issue_counts_hourly h
JOIN issues i ON i.id = h.issue_id
WHERE h.bucket >= now() - INTERVAL '7 days'
  AND h.bucket < date_trunc('hour', now()) - INTERVAL '1 hour'
GROUP BY i.project_id, h.bucket;

CREATE TABLE project_spikes (
    id                bigserial PRIMARY KEY,
    project_id        bigint NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    started_at        timestamptz NOT NULL,
    last_dropped_at   timestamptz NOT NULL,
    ended_at          timestamptz,
    dropped           bigint NOT NULL,
    limit_per_hour    bigint NOT NULL,
    baseline_per_hour bigint
);

-- One open spike per project: the instance whose insert wins queues the
-- notification, the others add to it.
CREATE UNIQUE INDEX project_spikes_open_idx ON project_spikes (project_id) WHERE ended_at IS NULL;
CREATE INDEX project_spikes_project_idx ON project_spikes (project_id, started_at DESC);
CREATE INDEX project_spikes_ended_idx ON project_spikes (ended_at) WHERE ended_at IS NOT NULL;

ALTER TABLE notification_channels ADD COLUMN notify_spike boolean NOT NULL DEFAULT true;

-- A spike delivery is about a project, not an issue.
ALTER TABLE notification_deliveries DROP CONSTRAINT notification_deliveries_trigger_check;
ALTER TABLE notification_deliveries
    ALTER COLUMN issue_id DROP NOT NULL,
    ADD COLUMN spike_id bigint REFERENCES project_spikes(id) ON DELETE CASCADE,
    ADD CONSTRAINT notification_deliveries_trigger_check CHECK (trigger IN (
        'new', 'regression', 'escalation', 'threshold', 'resolved', 'ignored', 'unresolved', 'release', 'spike'
    )),
    ADD CONSTRAINT notification_deliveries_subject_check CHECK (
        CASE WHEN trigger = 'spike' THEN spike_id IS NOT NULL AND issue_id IS NULL
             ELSE spike_id IS NULL AND issue_id IS NOT NULL END
    );

CREATE INDEX notification_deliveries_spike_idx ON notification_deliveries (spike_id) WHERE spike_id IS NOT NULL;
