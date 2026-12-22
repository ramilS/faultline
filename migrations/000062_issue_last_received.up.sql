-- When the server stored the issue's latest event. last_seen is the reporting
-- device's clock, which cannot be compared with issue_views.viewed_at. Null
-- until the next event, so an upgrade marks nothing unread.
ALTER TABLE issues ADD COLUMN last_received_at timestamptz;
