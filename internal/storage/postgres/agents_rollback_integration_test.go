//go:build integration

package postgres_test

import (
	"testing"

	"github.com/ramilS/polundra/internal/testdatabase"
	"github.com/ramilS/polundra/migrations"
)

func TestRollingBackAgentAccountsRemovesAssignedAgents(t *testing.T) {
	pool := testdatabase.Migrated(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO projects (slug, name, platform) VALUES ('web', 'Web', 'other');
		INSERT INTO users (email, name, role) VALUES ('person@example.com', 'Person', 'member');
		INSERT INTO users (email, name, role, kind) VALUES ('agent-1@agents.invalid', 'Bot', 'member', 'agent');
		INSERT INTO api_tokens (user_id, name, token_prefix, token_hash, scope, expires_at) SELECT id, name, name, name::bytea, 'read', now() + interval '1 day' FROM users;
		INSERT INTO issues (project_id, fingerprint, title, first_seen, last_seen, times_seen, assignee_id)
		SELECT p.id, repeat(u.id::text, 64), u.name, now(), now(), 1, u.id FROM projects p, users u;
	`); err != nil {
		t.Fatalf("seed: %v", err)
	}

	for _, name := range []string{"000064_issue_changes.down.sql", "000063_agent_accounts.down.sql"} {
		script, err := migrations.FS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(script)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}

	var people, assigned, tokens int
	if err := pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM issues WHERE assignee_id IS NOT NULL), (SELECT count(*) FROM api_tokens)
	`).Scan(&people, &assigned, &tokens); err != nil {
		t.Fatal(err)
	}
	if people != 1 || assigned != 1 || tokens != 1 {
		t.Errorf("left %d users, %d assigned issues, %d tokens; want the person's one of each", people, assigned, tokens)
	}
}
