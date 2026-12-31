package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/auth"
)

const inviteColumns = `id, email, group_id, created_at, expires_at, accepted_at, revoked_at`

type inviteRepository struct {
	pool *pgxpool.Pool
}

var _ auth.InviteRepository = (*inviteRepository)(nil)

func NewInviteRepository(pool *pgxpool.Pool) auth.InviteRepository {
	return &inviteRepository{pool: pool}
}

func (repository *inviteRepository) Create(ctx context.Context, input auth.NewInvite) (auth.Invite, error) {
	row := repository.pool.QueryRow(ctx, `
		INSERT INTO user_invites (token_hash, email, group_id, created_by, expires_at)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING `+inviteColumns,
		input.TokenHash[:], input.Email, input.GroupID, input.CreatedBy, input.ExpiresAt)
	invite, err := scanInvite(row)
	if postgresError, ok := errors.AsType[*pgconn.PgError](err); ok && postgresError.Code == "23503" {
		return auth.Invite{}, fmt.Errorf("create invite: %w", auth.ErrInviteGroupNotFound)
	}
	if err != nil {
		return auth.Invite{}, translateError("create invite", err)
	}
	return invite, nil
}

func (repository *inviteRepository) List(ctx context.Context) ([]auth.Invite, error) {
	rows, err := repository.pool.Query(ctx, `SELECT `+inviteColumns+` FROM user_invites ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, translateError("list invites", err)
	}
	invites, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (auth.Invite, error) {
		return scanInvite(row)
	})
	if err != nil {
		return nil, translateError("list invites", err)
	}
	return invites, nil
}

func (repository *inviteRepository) Revoke(ctx context.Context, id int64, at time.Time) (auth.Invite, error) {
	invite, err := scanInvite(repository.pool.QueryRow(ctx, `
		UPDATE user_invites SET revoked_at = $2
		WHERE id = $1 AND accepted_at IS NULL AND revoked_at IS NULL
		RETURNING `+inviteColumns, id, at))
	if err != nil {
		return auth.Invite{}, translateError("revoke invite", err)
	}
	return invite, nil
}

func (repository *inviteRepository) FindPending(ctx context.Context, tokenHash [32]byte, now time.Time) (auth.Invite, error) {
	invite, err := scanInvite(repository.pool.QueryRow(ctx, `
		SELECT `+inviteColumns+` FROM user_invites
		WHERE token_hash = $1 AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > $2
	`, tokenHash[:], now))
	if err != nil {
		return auth.Invite{}, translateError("find invite", err)
	}
	return invite, nil
}

func (repository *inviteRepository) Accept(ctx context.Context, tokenHash [32]byte, now time.Time, account auth.InviteAccount) (auth.User, error) {
	var user auth.User
	err := pgx.BeginFunc(ctx, repository.pool, func(tx pgx.Tx) error {
		var (
			inviteID int64
			email    string
			groupID  *int64
		)
		if err := tx.QueryRow(ctx, `
			SELECT id, email, group_id FROM user_invites
			WHERE token_hash = $1 AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > $2
			FOR UPDATE
		`, tokenHash[:], now).Scan(&inviteID, &email, &groupID); err != nil {
			return translateError("lock invite", err)
		}

		var passwordHash *string
		if account.PasswordHash != "" {
			passwordHash = &account.PasswordHash
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO users (email, name, password_hash, role)
			VALUES ($1, $2, $3, $4)
			RETURNING id, email, name, role, kind, deactivated_at, created_at
		`, email, account.Name, passwordHash, string(auth.RoleMember)).Scan(
			&user.ID, &user.Email, &user.Name, &user.Role, &user.Kind, &user.DeactivatedAt, &user.CreatedAt,
		); err != nil {
			return translateError("create invited user", err)
		}

		if account.Provider != "" {
			if _, err := tx.Exec(ctx, `
				INSERT INTO user_identities (provider, subject, user_id) VALUES ($1, $2, $3)
			`, account.Provider, account.Subject, user.ID); err != nil {
				return translateError("link invited identity", err)
			}
		}
		if groupID != nil {
			if _, err := tx.Exec(ctx, `
				INSERT INTO group_members (group_id, user_id)
				SELECT id, $2 FROM groups WHERE id = $1
			`, *groupID, user.ID); err != nil {
				return translateError("add invited user to group", err)
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE user_invites SET accepted_at = $2, accepted_user_id = $3 WHERE id = $1
		`, inviteID, now, user.ID); err != nil {
			return translateError("mark invite accepted", err)
		}
		return nil
	})
	if err != nil {
		return auth.User{}, err
	}
	user.CreatedAt = user.CreatedAt.UTC()
	return user, nil
}

func scanInvite(row pgx.Row) (auth.Invite, error) {
	var invite auth.Invite
	if err := row.Scan(
		&invite.ID, &invite.Email, &invite.GroupID, &invite.CreatedAt, &invite.ExpiresAt, &invite.AcceptedAt, &invite.RevokedAt,
	); err != nil {
		return auth.Invite{}, err
	}
	invite.CreatedAt = invite.CreatedAt.UTC()
	invite.ExpiresAt = invite.ExpiresAt.UTC()
	invite.AcceptedAt = utcPointer(invite.AcceptedAt)
	invite.RevokedAt = utcPointer(invite.RevokedAt)
	return invite, nil
}

func utcPointer(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	utc := value.UTC()
	return &utc
}
