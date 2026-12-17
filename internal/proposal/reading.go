package proposal

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

var (
	// ErrProposalNotOpen is returned when picking a proposal the club already read.
	ErrProposalNotOpen = errors.New("proposal has already been read")
	// ErrReadingInProgress is returned when starting a reading while the club
	// is reading another book.
	ErrReadingInProgress = errors.New("another reading is in progress")
	// ErrNotPicked is returned when finishing, or setting the dates of, a
	// proposal that is still reading_proposal.
	ErrNotPicked = errors.New("the club has not started reading this proposal")
	// ErrForbidden means the caller is authenticated but is not an admin.
	ErrForbidden = errors.New("admin access required")
)

// StartInput is the request to start a reading. Exactly one of ProposalID and
// BookID must be set. Every field is the raw request value; nil means absent.
type StartInput struct {
	ProposalID *string
	BookID     *string
	StartsOn   *string
	EndsOn     *string
}

// Start starts a reading for an admin, by picking a proposal or by adding a
// book directly, and returns the picked proposal. created is false when that
// reading was already in progress.
func (s *Service) Start(ctx context.Context, caller account.Identity, in StartInput) (Proposal, bool, error) {
	if !caller.IsAdmin {
		return Proposal{}, false, ErrForbidden
	}
	if (in.ProposalID == nil) == (in.BookID == nil) {
		return Proposal{}, false, &ValidationError{Field: "proposal_id", Message: "send exactly one of proposal_id and book_id"}
	}
	startsOn, err := parseDate("starts_on", in.StartsOn)
	if err != nil {
		return Proposal{}, false, err
	}
	endsOn, err := parseDate("ends_on", in.EndsOn)
	if err != nil {
		return Proposal{}, false, err
	}
	if err := checkDateRange(startsOn, endsOn); err != nil {
		return Proposal{}, false, err
	}

	var (
		p       Proposal
		created bool
	)
	if in.ProposalID != nil {
		id, perr := parseID("proposal_id", *in.ProposalID)
		if perr != nil {
			return Proposal{}, false, perr
		}
		p, created, err = s.store.StartFromProposal(ctx, id, caller.UserID, startsOn, endsOn)
	} else {
		id, perr := parseID("book_id", *in.BookID)
		if perr != nil {
			return Proposal{}, false, perr
		}
		p, created, err = s.store.StartFromBook(ctx, id, caller.UserID, startsOn, endsOn)
	}
	if err != nil {
		return Proposal{}, false, fmt.Errorf("start reading: %w", err)
	}
	return p, created, nil
}

// Finish marks a picked proposal as read for an admin. endsOn is the raw
// request value; nil keeps the stored date.
func (s *Service) Finish(ctx context.Context, caller account.Identity, id int64, endsOn *string) (Proposal, error) {
	if !caller.IsAdmin {
		return Proposal{}, ErrForbidden
	}
	end, err := parseDate("ends_on", endsOn)
	if err != nil {
		return Proposal{}, err
	}
	p, err := s.store.Finish(ctx, id, caller.UserID, end)
	if err != nil {
		return Proposal{}, fmt.Errorf("finish reading: %w", err)
	}
	return p, nil
}

// Edit is a requested change to an optional value. The zero Edit was not sent
// and keeps the stored value; a sent one replaces it, and clears it when Value
// is nil.
type Edit[T any] struct {
	Sent  bool
	Value *T
}

// SetDates changes a picked proposal's dates for an admin. The edits hold the
// raw request values.
func (s *Service) SetDates(ctx context.Context, caller account.Identity, id int64, startsOn, endsOn Edit[string]) (Proposal, error) {
	if !caller.IsAdmin {
		return Proposal{}, ErrForbidden
	}
	if !startsOn.Sent && !endsOn.Sent {
		return Proposal{}, &ValidationError{Field: "starts_on", Message: "send starts_on, ends_on, or both"}
	}
	start, err := parseDate("starts_on", startsOn.Value)
	if err != nil {
		return Proposal{}, err
	}
	end, err := parseDate("ends_on", endsOn.Value)
	if err != nil {
		return Proposal{}, err
	}
	// A pair sent together is checked before the store looks for the proposal;
	// the store checks a single date against the stored one.
	if err := checkDateRange(start, end); err != nil {
		return Proposal{}, err
	}
	p, err := s.store.SetDates(ctx, id, caller.UserID,
		Edit[time.Time]{Sent: startsOn.Sent, Value: start},
		Edit[time.Time]{Sent: endsOn.Sent, Value: end})
	if err != nil {
		return Proposal{}, fmt.Errorf("set reading dates: %w", err)
	}
	return p, nil
}

// editDates applies the edits to a proposal's stored dates and returns the
// resulting pair, or a ValidationError when it is out of order.
func editDates(storedStart, storedEnd *time.Time, startsOn, endsOn Edit[time.Time]) (start, end *time.Time, err error) {
	start, end = storedStart, storedEnd
	if startsOn.Sent {
		start = startsOn.Value
	}
	if endsOn.Sent {
		end = endsOn.Value
	}
	if err := checkDateRange(start, end); err != nil {
		return nil, nil, err
	}
	return start, end, nil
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
	// Postgres has no year zero; the write would fail with a 500.
	if err != nil || t.Year() < 1 {
		return nil, &ValidationError{Field: field, Message: field + " must be a date in YYYY-MM-DD format"}
	}
	return &t, nil
}

// checkDateRange is the proposals_dates_in_order rule: when both dates are
// set, endsOn must not be before startsOn.
func checkDateRange(startsOn, endsOn *time.Time) error {
	if startsOn != nil && endsOn != nil && endsOn.Before(*startsOn) {
		return &ValidationError{Field: "ends_on", Message: "ends_on must not be before starts_on"}
	}
	return nil
}
