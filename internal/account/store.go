package account

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/joacoague15/mate-literario-server/internal/account/accountdb"
)

const (
	uniqueViolation    = "23505"
	usersEmailKeyIndex = "users_email_key"
)

// PgStore is the PostgreSQL Store, built on the sqlc queries.
type PgStore struct {
	pool *pgxpool.Pool
	q    *accountdb.Queries
}

// NewStore returns a Store backed by pool.
func NewStore(pool *pgxpool.Pool) *PgStore {
	return &PgStore{pool: pool, q: accountdb.New(pool)}
}

// CreateUserWithSession inserts the user and its first session in one transaction.
func (s *PgStore) CreateUserWithSession(ctx context.Context, email, displayName, passwordHash string, tokenHash []byte) (User, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return User{}, fmt.Errorf("begin: %w", err)
	}
	// A no-op after Commit; on failure the original error is the one to return.
	defer tx.Rollback(ctx)

	qtx := s.q.WithTx(tx)
	row, err := qtx.CreateUser(ctx, accountdb.CreateUserParams{
		Email:        email,
		PasswordHash: passwordHash,
		DisplayName:  displayName,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation && pgErr.ConstraintName == usersEmailKeyIndex {
			return User{}, ErrEmailTaken
		}
		return User{}, fmt.Errorf("insert user: %w", err)
	}

	if _, err := qtx.CreateSession(ctx, accountdb.CreateSessionParams{UserID: row.ID, TokenHash: tokenHash}); err != nil {
		return User{}, fmt.Errorf("insert session: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return User{}, fmt.Errorf("commit: %w", err)
	}

	return User{
		ID:          row.ID,
		Email:       row.Email,
		DisplayName: row.DisplayName,
		IsAdmin:     row.IsAdmin,
		CreatedAt:   row.CreatedAt,
	}, nil
}

// GetActiveUserByEmail returns the user and its password hash.
func (s *PgStore) GetActiveUserByEmail(ctx context.Context, email string) (User, string, error) {
	row, err := s.q.GetActiveUserByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, "", ErrNotFound
	}
	if err != nil {
		return User{}, "", fmt.Errorf("select user: %w", err)
	}
	return User{
		ID:          row.ID,
		Email:       row.Email,
		DisplayName: row.DisplayName,
		IsAdmin:     row.IsAdmin,
		CreatedAt:   row.CreatedAt,
	}, row.PasswordHash, nil
}

// GetActiveUser returns the active member with this id.
func (s *PgStore) GetActiveUser(ctx context.Context, id int64) (User, error) {
	row, err := s.q.GetActiveUser(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("select user: %w", err)
	}
	return User{
		ID:          row.ID,
		Email:       row.Email,
		DisplayName: row.DisplayName,
		IsAdmin:     row.IsAdmin,
		CreatedAt:   row.CreatedAt,
	}, nil
}

// CreateSession stores a new session for the user.
func (s *PgStore) CreateSession(ctx context.Context, userID int64, tokenHash []byte) error {
	if _, err := s.q.CreateSession(ctx, accountdb.CreateSessionParams{UserID: userID, TokenHash: tokenHash}); err != nil {
		return fmt.Errorf("insert session: %w", err)
	}
	return nil
}

// GetSessionIdentity resolves a token hash to the identity of an active member.
func (s *PgStore) GetSessionIdentity(ctx context.Context, tokenHash []byte) (Identity, error) {
	row, err := s.q.GetSessionIdentity(ctx, tokenHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, ErrNotFound
	}
	if err != nil {
		return Identity{}, fmt.Errorf("select session: %w", err)
	}
	return Identity{SessionID: row.SessionID, UserID: row.UserID, IsAdmin: row.IsAdmin}, nil
}

// DeleteSession removes one session.
func (s *PgStore) DeleteSession(ctx context.Context, sessionID int64) error {
	if err := s.q.DeleteSession(ctx, sessionID); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// ListActiveUsers returns up to limit active members with an id above afterID.
func (s *PgStore) ListActiveUsers(ctx context.Context, afterID int64, limit int32) ([]User, error) {
	rows, err := s.q.ListActiveUsers(ctx, accountdb.ListActiveUsersParams{AfterID: afterID, RowLimit: limit})
	if err != nil {
		return nil, fmt.Errorf("select users: %w", err)
	}
	users := make([]User, 0, len(rows))
	for _, r := range rows {
		users = append(users, User{
			ID:          r.ID,
			Email:       r.Email,
			DisplayName: r.DisplayName,
			IsAdmin:     r.IsAdmin,
			CreatedAt:   r.CreatedAt,
		})
	}
	return users, nil
}

// ChangeMember grants admin, revokes admin, or removes a member in one
// transaction. It locks the active admin rows first (always in id order, then
// the target), so concurrent changes run one after another. Under READ
// COMMITTED a waiting transaction re-reads the locked rows, so a caller
// demoted by the transaction it waited on is no longer an admin here.
func (s *PgStore) ChangeMember(ctx context.Context, callerID, targetID int64, op memberOp) (User, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return User{}, fmt.Errorf("begin: %w", err)
	}
	// A no-op after Commit; on failure the original error is the one to return.
	defer tx.Rollback(ctx)

	qtx := s.q.WithTx(tx)
	admins, err := qtx.LockActiveAdmins(ctx)
	if err != nil {
		return User{}, fmt.Errorf("lock admins: %w", err)
	}

	row, err := qtx.GetActiveUserForUpdate(ctx, targetID)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("lock target: %w", err)
	}
	target := User{
		ID:          row.ID,
		Email:       row.Email,
		DisplayName: row.DisplayName,
		IsAdmin:     row.IsAdmin,
		CreatedAt:   row.CreatedAt,
	}

	if err := checkAdminChange(callerID, admins, target, op); err != nil {
		return User{}, err
	}

	switch op {
	case opGrantAdmin, opRevokeAdmin:
		want := op == opGrantAdmin
		if target.IsAdmin != want {
			updated, err := qtx.SetUserAdmin(ctx, accountdb.SetUserAdminParams{ID: targetID, IsAdmin: want})
			if err != nil {
				return User{}, fmt.Errorf("update admin: %w", err)
			}
			target.IsAdmin = updated.IsAdmin
		}
	case opRemove:
		if err := qtx.SoftDeleteUser(ctx, targetID); err != nil {
			return User{}, fmt.Errorf("soft delete user: %w", err)
		}
	default:
		return User{}, fmt.Errorf("unknown member operation %d", op)
	}

	if err := tx.Commit(ctx); err != nil {
		return User{}, fmt.Errorf("commit: %w", err)
	}
	return target, nil
}
