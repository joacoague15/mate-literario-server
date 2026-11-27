// Package proposal holds book proposals: a member recommends a catalog book
// for the club to read, with at most one open proposal per book.
package proposal

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// maxPitchRunes caps a pitch. pitch is not indexed, so this is a product
// limit only and can change without a migration.
const maxPitchRunes = 1000

var (
	// ErrNotFound is returned when no proposal has the requested id.
	ErrNotFound = errors.New("proposal not found")
	// ErrBookNotFound is returned when proposing a book that does not exist.
	ErrBookNotFound = errors.New("book not found")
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
	Status     string  // a proposal_status enum value
	Pitch      *string // nil when the proposer gave none
	CreatedAt  time.Time
}

// Store persists proposals.
type Store interface {
	// FindOrCreate inserts an open proposal for bookID together with the
	// proposer's XP award, or returns the book's existing open proposal and
	// awards nothing. created reports an insert. It returns ErrBookNotFound
	// when bookID has no book.
	FindOrCreate(ctx context.Context, bookID, proposedBy int64, pitch *string) (p Proposal, created bool, err error)
	// Get returns ErrNotFound for an unknown id.
	Get(ctx context.Context, id int64) (Proposal, error)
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

// Get returns the proposal with the given id.
func (s *Service) Get(ctx context.Context, id int64) (Proposal, error) {
	p, err := s.store.Get(ctx, id)
	if err != nil {
		return Proposal{}, fmt.Errorf("get proposal: %w", err)
	}
	return p, nil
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
