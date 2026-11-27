// Package reading holds club readings: an admin starts the club reading a
// book, by picking an open proposal or by adding a catalog book directly, and
// later marks it as read. Only one book is read at a time.
package reading

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

var (
	// ErrNotFound is returned when no reading has the requested id.
	ErrNotFound = errors.New("reading not found")
	// ErrProposalNotFound is returned when picking a proposal that does not exist.
	ErrProposalNotFound = errors.New("proposal not found")
	// ErrBookNotFound is returned when adding a book that does not exist.
	ErrBookNotFound = errors.New("book not found")
	// ErrProposalNotOpen is returned when picking a proposal the club already read.
	ErrProposalNotOpen = errors.New("proposal has already been read")
	// ErrReadingInProgress is returned when starting a reading while the club
	// is reading another book.
	ErrReadingInProgress = errors.New("another reading is in progress")
	// ErrForbidden means the caller is authenticated but is not an admin.
	ErrForbidden = errors.New("admin access required")
)

// ValidationError reports a request field that breaks an input rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// Reading is one time the club reads a book.
type Reading struct {
	ID         int64
	ProposalID int64
	BookID     int64
	Status     string     // its proposal's status: currently_reading or already_read
	StartsOn   *time.Time // a date at UTC midnight; nil when unset
	EndsOn     *time.Time // a date at UTC midnight; nil when unset
	CreatedBy  int64
	CreatedAt  time.Time
}

// Store persists readings.
type Store interface {
	// StartFromProposal moves an open proposal to currently_reading and
	// inserts its reading, created by adminID. If the proposal is already the
	// current reading it returns that reading unchanged (created false). It
	// returns ErrProposalNotFound, ErrProposalNotOpen for a proposal already
	// read, or ErrReadingInProgress when another reading is in progress.
	StartFromProposal(ctx context.Context, proposalID, adminID int64, startsOn, endsOn *time.Time) (r Reading, created bool, err error)
	// StartFromBook starts a reading of bookID: it picks the book's open
	// proposal, or inserts a currently_reading proposal owned by adminID when
	// there is none. If the book is already the current reading it returns
	// that reading unchanged (created false). It returns ErrBookNotFound, or
	// ErrReadingInProgress when another reading is in progress.
	StartFromBook(ctx context.Context, bookID, adminID int64, startsOn, endsOn *time.Time) (r Reading, created bool, err error)
	// Finish moves the reading's proposal to already_read and stores endsOn
	// when it is not nil. A finished reading is returned unchanged. It returns
	// ErrNotFound, or a *ValidationError when endsOn is before the reading's
	// starts_on.
	Finish(ctx context.Context, id int64, endsOn *time.Time) (Reading, error)
	// Get returns the reading with the given id, or ErrNotFound.
	Get(ctx context.Context, id int64) (Reading, error)
}

// Service holds the reading rules.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// StartInput is the request to start a reading. Exactly one of ProposalID and
// BookID must be set. Every field is the raw request value; nil means absent.
type StartInput struct {
	ProposalID *string
	BookID     *string
	StartsOn   *string
	EndsOn     *string
}

// Start starts a reading for an admin, by picking a proposal or by adding a
// book directly. created is false when that reading was already in progress.
func (s *Service) Start(ctx context.Context, caller account.Identity, in StartInput) (Reading, bool, error) {
	if !caller.IsAdmin {
		return Reading{}, false, ErrForbidden
	}
	if (in.ProposalID == nil) == (in.BookID == nil) {
		return Reading{}, false, &ValidationError{Field: "proposal_id", Message: "send exactly one of proposal_id and book_id"}
	}
	startsOn, err := parseDate("starts_on", in.StartsOn)
	if err != nil {
		return Reading{}, false, err
	}
	endsOn, err := parseDate("ends_on", in.EndsOn)
	if err != nil {
		return Reading{}, false, err
	}
	if err := checkDateRange(startsOn, endsOn); err != nil {
		return Reading{}, false, err
	}

	var (
		r       Reading
		created bool
	)
	if in.ProposalID != nil {
		id, perr := parseID("proposal_id", *in.ProposalID)
		if perr != nil {
			return Reading{}, false, perr
		}
		r, created, err = s.store.StartFromProposal(ctx, id, caller.UserID, startsOn, endsOn)
	} else {
		id, perr := parseID("book_id", *in.BookID)
		if perr != nil {
			return Reading{}, false, perr
		}
		r, created, err = s.store.StartFromBook(ctx, id, caller.UserID, startsOn, endsOn)
	}
	if err != nil {
		return Reading{}, false, fmt.Errorf("start reading: %w", err)
	}
	return r, created, nil
}

// Finish marks a reading as read for an admin. endsOn is the raw request
// value; nil keeps the stored date.
func (s *Service) Finish(ctx context.Context, caller account.Identity, id int64, endsOn *string) (Reading, error) {
	if !caller.IsAdmin {
		return Reading{}, ErrForbidden
	}
	end, err := parseDate("ends_on", endsOn)
	if err != nil {
		return Reading{}, err
	}
	r, err := s.store.Finish(ctx, id, end)
	if err != nil {
		return Reading{}, fmt.Errorf("finish reading: %w", err)
	}
	return r, nil
}

// Get returns the reading with the given id.
func (s *Service) Get(ctx context.Context, id int64) (Reading, error) {
	r, err := s.store.Get(ctx, id)
	if err != nil {
		return Reading{}, fmt.Errorf("get reading: %w", err)
	}
	return r, nil
}

// parseID parses an id sent in a request body; only a positive int64 is valid.
func parseID(field, value string) (int64, error) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id < 1 {
		return 0, &ValidationError{Field: field, Message: field + " must be a positive integer id"}
	}
	return id, nil
}

// parseDate parses an optional YYYY-MM-DD date; nil stays nil.
func parseDate(field string, value *string) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	t, err := time.Parse(time.DateOnly, *value)
	// Postgres has no year zero; the insert would fail with a 500.
	if err != nil || t.Year() < 1 {
		return nil, &ValidationError{Field: field, Message: field + " must be a date in YYYY-MM-DD format"}
	}
	return &t, nil
}

// checkDateRange is the club_readings date rule: when both dates are set,
// endsOn must not be before startsOn.
func checkDateRange(startsOn, endsOn *time.Time) error {
	if startsOn != nil && endsOn != nil && endsOn.Before(*startsOn) {
		return &ValidationError{Field: "ends_on", Message: "ends_on must not be before starts_on"}
	}
	return nil
}
