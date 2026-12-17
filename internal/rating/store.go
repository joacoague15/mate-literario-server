package rating

import (
	"context"
	"fmt"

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

// Rate upserts the member's score on a reviewable book. A picked
// proposal and its book are never deleted and a proposal's status only moves
// forward, so the check and the write need no transaction.
func (s *PgStore) Rate(ctx context.Context, bookID, userID int64, score int) error {
	book, err := s.q.GetBookReviewability(ctx, bookID)
	if err != nil {
		return fmt.Errorf("select book reviewability: %w", err)
	}
	if !book.BookExists {
		return ErrBookNotFound
	}
	if !book.Reviewable {
		return ErrBookNotRead
	}
	// The service has already limited score to 1-10, so it fits an int16.
	if err := s.q.UpsertRating(ctx, ratingdb.UpsertRatingParams{BookID: bookID, UserID: userID, Score: int16(score)}); err != nil {
		return fmt.Errorf("upsert rating: %w", err)
	}
	return nil
}

// Reviews reads the book's reviews in one statement, so the summary built
// from them is consistent.
func (s *PgStore) Reviews(ctx context.Context, bookID int64) ([]Review, error) {
	if err := s.requireBook(ctx, bookID); err != nil {
		return nil, err
	}
	rows, err := s.q.ListBookReviews(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("select reviews: %w", err)
	}
	reviews := make([]Review, len(rows))
	for i, r := range rows {
		reviews[i] = toReview(r)
	}
	return reviews, nil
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

// toReview maps a row; the score and the comment columns are null when the
// member has no score or no live comment.
func toReview(r ratingdb.ListBookReviewsRow) Review {
	rv := Review{UserID: r.UserID, DisplayName: r.DisplayName}
	if r.Score.Valid {
		score := int(r.Score.Int16)
		rv.Score = &score
	}
	if r.CommentID.Valid {
		c := &Comment{ID: r.CommentID.Int64, Body: r.CommentBody.String, CreatedAt: r.CommentCreatedAt.Time}
		if r.CommentEditedAt.Valid {
			editedAt := r.CommentEditedAt.Time
			c.EditedAt = &editedAt
		}
		rv.Comment = c
	}
	return rv
}
