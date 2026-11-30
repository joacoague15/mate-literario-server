// Package rating holds members' scores for books: any member can score any
// book from 1 to 10, change that score, and read the book's average.
package rating

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

// minScore and maxScore mirror the check on ratings.score.
const (
	minScore = 1
	maxScore = 10
)

// ErrBookNotFound is returned when no book has the requested id.
var ErrBookNotFound = errors.New("book not found")

// ValidationError reports a request field that breaks an input rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// Totals is what the store knows about a book's ratings, as seen by one
// member. Count and Sum cover active members only.
type Totals struct {
	Count int64
	Sum   int64
	Own   *int // the member's own score; nil when they have not rated
}

// Summary is a book's rating as shown to one member.
type Summary struct {
	BookID    int64
	Average   *float64 // nil when nobody has rated
	Count     int64
	YourScore *int // nil when the caller has not rated
}

// Store persists ratings.
type Store interface {
	// Rate sets userID's score for bookID, replacing any earlier one, or
	// returns ErrBookNotFound.
	Rate(ctx context.Context, bookID, userID int64, score int) error
	// Totals returns the book's rating count and sum over active members and
	// userID's own score, or ErrBookNotFound.
	Totals(ctx context.Context, bookID, userID int64) (Totals, error)
}

// Service holds the rating rules.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Rate sets or replaces the caller's score for a book and returns the book's
// summary after the write. score is the raw request value; nil means absent.
func (s *Service) Rate(ctx context.Context, caller account.Identity, bookID int64, score *int) (Summary, error) {
	if score == nil || *score < minScore || *score > maxScore {
		return Summary{}, &ValidationError{Field: "score", Message: "score must be an integer from 1 to 10"}
	}
	if err := s.store.Rate(ctx, bookID, caller.UserID, *score); err != nil {
		return Summary{}, fmt.Errorf("rate book: %w", err)
	}
	return s.Get(ctx, caller, bookID)
}

// Get returns a book's rating summary as seen by the caller.
func (s *Service) Get(ctx context.Context, caller account.Identity, bookID int64) (Summary, error) {
	t, err := s.store.Totals(ctx, bookID, caller.UserID)
	if err != nil {
		return Summary{}, fmt.Errorf("get rating summary: %w", err)
	}
	return Summary{BookID: bookID, Average: average(t.Sum, t.Count), Count: t.Count, YourScore: t.Own}, nil
}

// average returns sum/count rounded to one decimal place, half away from
// zero, or nil when there is nothing to average.
func average(sum, count int64) *float64 {
	if count <= 0 {
		return nil
	}
	avg := math.Round(float64(sum)*10/float64(count)) / 10
	return &avg
}
