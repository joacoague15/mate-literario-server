package profile

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/joacoague15/mate-literario-server/internal/profile/profiledb"
)

// PgStore is the PostgreSQL Store, built on the sqlc queries.
type PgStore struct {
	q *profiledb.Queries
}

// NewStore returns a Store backed by pool.
func NewStore(pool *pgxpool.Pool) *PgStore {
	return &PgStore{q: profiledb.New(pool)}
}

// Get returns the active member's profile numbers. It is one statement, so
// they come from one snapshot.
func (s *PgStore) Get(ctx context.Context, userID int64) (Profile, error) {
	row, err := s.q.GetProfile(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Profile{}, ErrNotFound
	}
	if err != nil {
		return Profile{}, fmt.Errorf("select profile: %w", err)
	}
	return Profile{
		UserID:           row.ID,
		DisplayName:      row.DisplayName,
		MeetingsAttended: row.MeetingsAttended,
		BooksRated:       row.BooksRated,
		TotalXP:          row.TotalXp,
	}, nil
}
