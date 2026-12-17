// Package proposal holds book proposals, their votes, and their readings: a
// member recommends a catalog book for the club to read, with at most one open
// proposal per book, and members vote for the open proposals they want to
// read. An admin can delete an open proposal. An admin picks a proposal (or
// adds a book directly) to start the club reading it, can correct the reading's
// dates, and later marks it as read. Only one book is read at a time.
package proposal

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

// maxPitchRunes caps a pitch. pitch is not indexed, so this is a product
// limit only and can change without a migration.
const maxPitchRunes = 1000

var (
	// ErrNotFound is returned when no proposal has the requested id.
	ErrNotFound = errors.New("proposal not found")
	// ErrBookNotFound is returned when proposing a book that does not exist.
	ErrBookNotFound = errors.New("book not found")
	// ErrVotingClosed is returned when voting or unvoting on a proposal that
	// is no longer reading_proposal.
	ErrVotingClosed = errors.New("voting is closed for this proposal")
	// ErrAlreadyPicked is returned when deleting a proposal that is no longer
	// reading_proposal.
	ErrAlreadyPicked = errors.New("the club has already picked this proposal")
)

// ValidationError reports a request field that breaks an input rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// Proposal is a member's recommendation of a book.
type Proposal struct {
	ID         int64
	BookID     int64
	ProposedBy int64
	// ProposedByName is the proposer's current display name, kept even
	// after the member is removed.
	ProposedByName string
	Status         string  // a proposal_status enum value
	Pitch          *string // nil when the proposer gave none
	CreatedAt      time.Time
	VoteCount      int64 // votes from members who are not removed
	Voted          bool  // whether the caller has voted
	// The picked fields are nil while the proposal is reading_proposal.
	// PickedBy and PickedAt are set once it is picked; the dates stay
	// optional.
	PickedBy *int64     // the admin who started the reading
	PickedAt *time.Time // when it was picked
	StartsOn *time.Time // a date at UTC midnight; nil when unset
	EndsOn   *time.Time // a date at UTC midnight; nil when unset
}

// Store persists proposals.
type Store interface {
	// FindOrCreate inserts an open proposal for bookID together with the
	// proposer's XP award, or returns the book's existing open proposal and
	// awards nothing. Either way it records proposedBy's vote on the returned
	// proposal. created reports an insert. It returns ErrBookNotFound when
	// bookID has no book.
	FindOrCreate(ctx context.Context, bookID, proposedBy int64, pitch *string) (p Proposal, created bool, err error)
	// Get returns the proposal with Voted set for callerID, or ErrNotFound
	// for an unknown id.
	Get(ctx context.Context, id, callerID int64) (Proposal, error)
	// Vote records userID's vote; voting twice changes nothing. Unvote
	// removes it; unvoting without a vote changes nothing. Both return the
	// proposal as read for userID, ErrNotFound for an unknown id, or
	// ErrVotingClosed when the proposal is not reading_proposal.
	Vote(ctx context.Context, proposalID, userID int64) (Proposal, error)
	Unvote(ctx context.Context, proposalID, userID int64) (Proposal, error)
	// Delete removes an open proposal and its votes, reverses the
	// proposer's XP award for it, and removes its book unless the book has
	// another proposal, a file, or a review. It returns ErrNotFound for an unknown id,
	// or ErrAlreadyPicked when the proposal is not reading_proposal.
	Delete(ctx context.Context, id int64) error

	// StartFromProposal moves an open proposal to currently_reading and sets
	// its picked fields, picked by adminID. If the proposal is already the
	// current reading it returns it unchanged (created false). It returns
	// ErrNotFound, ErrProposalNotOpen for a proposal already read, or
	// ErrReadingInProgress when another reading is in progress.
	StartFromProposal(ctx context.Context, proposalID, adminID int64, startsOn, endsOn *time.Time) (p Proposal, created bool, err error)
	// StartFromBook starts a reading of bookID: it picks the book's open
	// proposal, or inserts a picked proposal owned by adminID when there is
	// none. If the book is already the current reading it returns that
	// proposal unchanged (created false). It returns ErrBookNotFound, or
	// ErrReadingInProgress when another reading is in progress.
	StartFromBook(ctx context.Context, bookID, adminID int64, startsOn, endsOn *time.Time) (p Proposal, created bool, err error)
	// Finish moves a currently_reading proposal to already_read and stores
	// endsOn when it is not nil. A finished proposal is returned unchanged.
	// It returns ErrNotFound, ErrNotPicked for a reading_proposal, or a
	// *ValidationError when endsOn is before the stored starts_on. The
	// proposal is read for callerID.
	Finish(ctx context.Context, id, callerID int64, endsOn *time.Time) (Proposal, error)
	// SetDates applies the date edits to a picked proposal. It returns
	// ErrNotFound, ErrNotPicked for a reading_proposal, or a *ValidationError
	// when the resulting ends_on is before the resulting starts_on. The
	// proposal is read for callerID.
	SetDates(ctx context.Context, id, callerID int64, startsOn, endsOn Edit[time.Time]) (Proposal, error)
}

// Service holds the proposal rules.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Create validates pitch and proposes bookID for callerID, or returns the
// book's existing open proposal unchanged (created false).
func (s *Service) Create(ctx context.Context, callerID, bookID int64, pitch string) (Proposal, bool, error) {
	p, err := validatePitch(pitch)
	if err != nil {
		return Proposal{}, false, err
	}
	prop, created, err := s.store.FindOrCreate(ctx, bookID, callerID, p)
	if err != nil {
		return Proposal{}, false, fmt.Errorf("find or create proposal: %w", err)
	}
	return prop, created, nil
}

// Get returns the proposal with the given id, with Voted set for callerID.
func (s *Service) Get(ctx context.Context, callerID, id int64) (Proposal, error) {
	p, err := s.store.Get(ctx, id, callerID)
	if err != nil {
		return Proposal{}, fmt.Errorf("get proposal: %w", err)
	}
	return p, nil
}

// Vote adds callerID's vote to an open proposal.
func (s *Service) Vote(ctx context.Context, callerID, proposalID int64) (Proposal, error) {
	p, err := s.store.Vote(ctx, proposalID, callerID)
	if err != nil {
		return Proposal{}, fmt.Errorf("vote: %w", err)
	}
	return p, nil
}

// Unvote removes callerID's vote from an open proposal.
func (s *Service) Unvote(ctx context.Context, callerID, proposalID int64) (Proposal, error) {
	p, err := s.store.Unvote(ctx, proposalID, callerID)
	if err != nil {
		return Proposal{}, fmt.Errorf("unvote: %w", err)
	}
	return p, nil
}

// Delete removes an open proposal, and its book when nothing else uses it, for
// an admin.
func (s *Service) Delete(ctx context.Context, caller account.Identity, id int64) error {
	if !caller.IsAdmin {
		return ErrForbidden
	}
	if err := s.store.Delete(ctx, id); err != nil {
		return fmt.Errorf("delete proposal: %w", err)
	}
	return nil
}

// validatePitch returns the trimmed pitch, nil for a blank one, or a
// ValidationError.
func validatePitch(pitch string) (*string, error) {
	pitch = strings.TrimSpace(pitch)
	if pitch == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(pitch) > maxPitchRunes {
		return nil, &ValidationError{Field: "pitch", Message: "pitch must be at most 1000 characters"}
	}
	// Postgres text cannot hold a NUL byte; the insert would fail with a 500.
	if strings.ContainsRune(pitch, 0) {
		return nil, &ValidationError{Field: "pitch", Message: "pitch must not contain NUL characters"}
	}
	return &pitch, nil
}
