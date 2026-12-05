-- Events of deleted issues, removed in the background by issue.EventPurger:
-- events has no foreign key to issues, and deleting from compressed chunks
-- inside the request that deletes the issue would hold it for seconds.
CREATE TABLE issue_event_purges (
    issue_id     bigint PRIMARY KEY,
    project_id   bigint NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    requested_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX issue_event_purges_requested_idx ON issue_event_purges (requested_at);
