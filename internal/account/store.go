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
