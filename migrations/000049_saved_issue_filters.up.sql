-- Issue-list queries a user named. project_id NULL is a filter of the
-- every-project list; only a project filter can be shared with the project's
-- readers.
CREATE TABLE saved_issue_filters (
    id         bigserial PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    project_id bigint REFERENCES projects(id) ON DELETE CASCADE,
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    query      text NOT NULL CHECK (octet_length(query) <= 2048),
    shared     boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT saved_issue_filters_shared_needs_project CHECK (NOT shared OR project_id IS NOT NULL)
);

CREATE UNIQUE INDEX saved_issue_filters_name_idx
    ON saved_issue_filters (user_id, COALESCE(project_id, 0), lower(name));

-- The shared filters of a project, read by everyone who opens its issue list.
CREATE INDEX saved_issue_filters_shared_idx ON saved_issue_filters (project_id) WHERE shared;
