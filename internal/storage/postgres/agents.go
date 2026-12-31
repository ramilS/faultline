package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/agent"
	"github.com/ramilS/faultline/internal/apitoken"
	"github.com/ramilS/faultline/internal/auth"
)

type agentRepository struct {
	pool *pgxpool.Pool
}

func NewAgentRepository(pool *pgxpool.Pool) agent.Repository {
	return &agentRepository{pool: pool}
}

func (r *agentRepository) List(ctx context.Context) ([]agent.Agent, error) {
	return r.load(ctx, nil)
}

func (r *agentRepository) Find(ctx context.Context, id int64) (agent.Agent, error) {
	found, err := r.load(ctx, &id)
	if err != nil {
		return agent.Agent{}, err
	}
	if len(found) == 0 {
		return agent.Agent{}, fmt.Errorf("find agent %d: %w", id, agent.ErrNotFound)
	}
	return found[0], nil
}

func (r *agentRepository) load(ctx context.Context, id *int64) ([]agent.Agent, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, email, name, role, kind, deactivated_at, created_at
		FROM users
		WHERE kind = 'agent' AND ($1::bigint IS NULL OR id = $1)
		ORDER BY name, id
	`, id)
	if err != nil {
		return nil, fmt.Errorf("query agents: %w", err)
	}
	users, err := scanUsers(rows)
	rows.Close()
	if err != nil {
		return nil, fmt.Errorf("read agents: %w", err)
	}
	ids := make([]int64, 0, len(users))
	for _, user := range users {
		ids = append(ids, user.ID)
	}
	projects, err := r.projects(ctx, ids)
	if err != nil {
		return nil, err
	}
	tokens, err := r.tokens(ctx, ids)
	if err != nil {
		return nil, err
	}
	agents := make([]agent.Agent, 0, len(users))
	for _, user := range users {
		agents = append(agents, agent.Agent{User: user, Projects: projects[user.ID], Tokens: tokens[user.ID]})
	}
	return agents, nil
}

func (r *agentRepository) projects(ctx context.Context, userIDs []int64) (map[int64][]agent.Project, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT gm.user_id, p.id, p.slug, p.name
		FROM group_members gm
		JOIN group_projects gp ON gp.group_id = gm.group_id
		JOIN projects p ON p.id = gp.project_id
		WHERE gm.user_id = ANY($1)
		ORDER BY p.name, p.id
	`, userIDs)
	if err != nil {
		return nil, fmt.Errorf("query agent projects: %w", err)
	}
	projects := make(map[int64][]agent.Project)
	var (
		userID  int64
		project agent.Project
	)
	_, err = pgx.ForEachRow(rows, []any{&userID, &project.ID, &project.Slug, &project.Name}, func() error {
		projects[userID] = append(projects[userID], project)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read agent projects: %w", err)
	}
	return projects, nil
}

func (r *agentRepository) tokens(ctx context.Context, userIDs []int64) (map[int64][]apitoken.Token, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT `+personalAccessColumns+`
		FROM api_tokens AS t
		WHERE t.user_id = ANY($1)
		ORDER BY t.id
	`, userIDs)
	if err != nil {
		return nil, fmt.Errorf("query agent tokens: %w", err)
	}
	defer rows.Close()
	tokens := make(map[int64][]apitoken.Token)
	for rows.Next() {
		token, err := scanAPIToken(rows)
		if err != nil {
			return nil, fmt.Errorf("read agent token: %w", err)
		}
		tokens[token.UserID] = append(tokens[token.UserID], token)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read agent tokens: %w", err)
	}
	return tokens, nil
}

func (r *agentRepository) Create(ctx context.Context, input agent.NewAgent) (agent.Agent, error) {
	var id int64
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO users (email, name, role, kind) VALUES ($1, $2, $3, $4) RETURNING id
		`, input.Email, input.Name, string(auth.RoleMember), string(auth.KindAgent)).Scan(&id); err != nil {
			return err
		}
		var groupID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO groups (name) VALUES ($1) RETURNING id
		`, fmt.Sprintf("Agent %d: %s", id, input.Name)).Scan(&groupID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO group_members (group_id, user_id) VALUES ($1, $2)`, groupID, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO group_projects (group_id, project_id) SELECT $1, unnest($2::bigint[])`, groupID, input.ProjectIDs)
		if pgError, ok := errors.AsType[*pgconn.PgError](err); ok && pgError.Code == "23503" {
			return agent.ErrUnknownProject
		}
		return err
	})
	if err != nil {
		return agent.Agent{}, fmt.Errorf("insert agent: %w", err)
	}
	return r.Find(ctx, id)
}
