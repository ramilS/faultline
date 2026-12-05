-- Channels can also be told when someone resolves, ignores or unresolves an
-- issue, and when a project receives the first event of a new release.
ALTER TABLE notification_channels
    ADD COLUMN notify_resolved   boolean NOT NULL DEFAULT false,
    ADD COLUMN notify_ignored    boolean NOT NULL DEFAULT false,
    ADD COLUMN notify_unresolved boolean NOT NULL DEFAULT false,
    ADD COLUMN notify_release    boolean NOT NULL DEFAULT false;

-- A release delivery names the release it announces; its issue is the one
-- the release's first event landed on.
ALTER TABLE notification_deliveries DROP CONSTRAINT notification_deliveries_trigger_check;
ALTER TABLE notification_deliveries
    ADD COLUMN release text,
    ADD CONSTRAINT notification_deliveries_trigger_check CHECK (trigger IN (
        'new', 'regression', 'escalation', 'threshold', 'resolved', 'ignored', 'unresolved', 'release'
    ));

-- When the release's first event arrived. A release can exist before any
-- event (a source map upload creates it), so its row alone does not say a
-- release went live. Releases that existed before this migration count as
-- seen, so upgrading announces none of them.
ALTER TABLE releases ADD COLUMN first_event_at timestamptz;
UPDATE releases SET first_event_at = first_seen;
