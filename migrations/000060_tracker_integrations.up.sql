-- Issue trackers (internal/tracker) an issue's task can be created in. A row
-- without project_id is an instance integration: it serves every project when
-- all_projects is set, otherwise those in tracker_integration_projects. secret
-- and headers are credentials and are never returned by the API.
CREATE TABLE tracker_integrations (
    id            bigserial PRIMARY KEY,
    project_id    bigint REFERENCES projects(id) ON DELETE CASCADE,
    all_projects  boolean NOT NULL DEFAULT false,
    name          text NOT NULL,
    kind          text NOT NULL CHECK (kind IN ('linear', 'github', 'gitlab', 'jira', 'youtrack', 'http')),
    target        text NOT NULL,
    secret        text NOT NULL DEFAULT '',
    headers       jsonb NOT NULL DEFAULT '[]',
    body_template text NOT NULL DEFAULT '',
    settings      jsonb NOT NULL DEFAULT '{}',
    enabled       boolean NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT tracker_integrations_all_projects_instance_only CHECK (project_id IS NULL OR NOT all_projects),
    CONSTRAINT tracker_integrations_custom_request_http_only CHECK (kind = 'http' OR (headers = '[]'::jsonb AND body_template = ''))
);

CREATE UNIQUE INDEX tracker_integrations_project_name_idx ON tracker_integrations (project_id, name) WHERE project_id IS NOT NULL;
CREATE UNIQUE INDEX tracker_integrations_instance_name_idx ON tracker_integrations (name) WHERE project_id IS NULL;

CREATE TABLE tracker_integration_projects (
    integration_id bigint NOT NULL REFERENCES tracker_integrations(id) ON DELETE CASCADE,
    project_id     bigint NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    PRIMARY KEY (integration_id, project_id)
);

CREATE INDEX tracker_integration_projects_project_idx ON tracker_integration_projects (project_id);

-- A pending row is written before the tracker is called, so that two clicks
-- cannot create two tasks. merged_from_issue_id marks a link that came with a
-- merged issue and leaves the target free to have its own task in that tracker.
CREATE TABLE issue_tracker_links (
    id                   bigserial PRIMARY KEY,
    issue_id             bigint NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    integration_id       bigint REFERENCES tracker_integrations(id) ON DELETE SET NULL,
    state                text NOT NULL CHECK (state IN ('pending', 'linked')),
    external_id          text NOT NULL DEFAULT '',
    external_url         text NOT NULL DEFAULT '',
    merged_from_issue_id bigint,
    created_by           bigint REFERENCES users(id) ON DELETE SET NULL,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX issue_tracker_links_issue_idx ON issue_tracker_links (issue_id);
CREATE INDEX issue_tracker_links_integration_idx ON issue_tracker_links (integration_id);
CREATE UNIQUE INDEX issue_tracker_links_one_task_idx ON issue_tracker_links (issue_id, integration_id)
    WHERE integration_id IS NOT NULL AND merged_from_issue_id IS NULL;
CREATE UNIQUE INDEX issue_tracker_links_url_idx ON issue_tracker_links (issue_id, external_url) WHERE external_url <> '';
