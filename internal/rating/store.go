package rating

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/joacoague15/mate-literario-server/internal/rating/ratingdb"
)

// PgStore is the PostgreSQL Store, built on the sqlc queries.
type PgStore struct {
	q *ratingdb.Queries
}

// NewStore returns a Store backed by pool.
func NewStore(pool *pgxpool.Pool) *PgStore {
	return &PgStore{q: ratingdb.New(pool)}
}

// Rate upserts the member's score. Books are never deleted, so the existence
// check and the write need no transaction.
func (s *PgStore) Rate(ctx context.Context, bookID, userID int64, score int) error {
	if err := s.requireBook(ctx, bookID); err != nil {
		return err
	}
	// The service has already limited score to 1-10, so it fits an int16.
	if err := s.q.UpsertRating(ctx, ratingdb.UpsertRatingParams{BookID: bookID, UserID: userID, Score: int16(score)}); err != nil {
		return fmt.Errorf("upsert rating: %w", err)
	}
	return nil
}

// Totals reads the book's count and sum, then the member's own score.
func (s *PgStore) Totals(ctx context.Context, bookID, userID int64) (Totals, error) {
	if err := s.requireBook(ctx, bookID); err != nil {
		return Totals{}, err
	}
	row, err := s.q.GetRatingTotals(ctx, bookID)
	if err != nil {
		return Totals{}, fmt.Errorf("select rating totals: %w", err)
	}
	t := Totals{Count: row.RatingCount, Sum: row.ScoreSum}

	score, err := s.q.GetOwnScore(ctx, ratingdb.GetOwnScoreParams{BookID: bookID, UserID: userID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// The member has not rated the book.
	case err != nil:
		return Totals{}, fmt.Errorf("select own score: %w", err)
	default:
		own := int(score)
		t.Own = &own
	}
	return t, nil
}

func (s *PgStore) requireBook(ctx context.Context, bookID int64) error {
	exists, err := s.q.BookExists(ctx, bookID)
	if err != nil {
		return fmt.Errorf("select book: %w", err)
	}
	if !exists {
		return ErrBookNotFound
	}
	return nil
}
