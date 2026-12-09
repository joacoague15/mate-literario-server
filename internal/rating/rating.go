// Package rating holds members' scores for books: any member can score a
// book the club is reading or has read from 1 to 10, change that score, and
// read any book's summary: its average and every active member's review
// (score and comment).
package rating

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

// minScore and maxScore mirror the check on ratings.score.
const (
	minScore = 1
	maxScore = 10
)

var (
	// ErrBookNotFound is returned when no book has the requested id.
	ErrBookNotFound = errors.New("book not found")
	// ErrBookNotRead is returned when rating a book that none of its
	// proposals has taken to currently_reading or already_read. Its text is
	// sent to clients.
	ErrBookNotRead = errors.New("this book can be reviewed only once the club is reading it or has read it")
)

// ValidationError reports a request field that breaks an input rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// Review is one active member's review of a book: their score, their
// comment, or both.
type Review struct {
	UserID      int64
	DisplayName string
	Score       *int     // nil when the member has not rated the book
	Comment     *Comment // nil when the member has no live comment on it
}

// Comment is a member's live comment on the book.
type Comment struct {
	ID        int64
	Body      string
	CreatedAt time.Time
	EditedAt  *time.Time // nil until the first edit
}

// Summary is a book's rating as shown to one member.
type Summary struct {
	BookID    int64
	Average   *float64 // nil when nobody has rated
	Count     int64
	YourScore *int     // nil when the caller has not rated
	Reviews   []Review // ordered by user id; empty when nobody rated or commented
}

// Store persists ratings.
type Store interface {
	// Rate sets userID's score for bookID, replacing any earlier one. It
	// returns ErrBookNotFound for an unknown book and ErrBookNotRead when the
	// club is not reading the book and has not read it.
	Rate(ctx context.Context, bookID, userID int64, score int) error
	// Reviews returns one entry per active member who rated or commented on
	// bookID, ordered by user id, or ErrBookNotFound.
	Reviews(ctx context.Context, bookID int64) ([]Review, error)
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

// Get returns a book's rating summary as seen by the caller. Count, the
// average and the caller's score all come from the same reviews, so they
// always agree with the list.
func (s *Service) Get(ctx context.Context, caller account.Identity, bookID int64) (Summary, error) {
	reviews, err := s.store.Reviews(ctx, bookID)
	if err != nil {
		return Summary{}, fmt.Errorf("get rating summary: %w", err)
	}
	sum := Summary{BookID: bookID, Reviews: reviews}
	var total int64
	for _, r := range reviews {
		if r.Score == nil {
			continue
		}
		sum.Count++
		total += int64(*r.Score)
		if r.UserID == caller.UserID {
			own := *r.Score
			sum.YourScore = &own
		}
	}
	sum.Average = average(total, sum.Count)
	return sum, nil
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
