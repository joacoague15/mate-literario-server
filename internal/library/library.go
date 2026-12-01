// Package library lists the club's books by status: proposed, currently
// reading, or already read. It is read-only; proposing, voting, and readings
// live in their own packages.
package library

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

const (
	defaultPageLimit = 50
	maxPageLimit     = 100
)

// The proposal_status enum values, which are the only valid status filters.
const (
	StatusReadingProposal  = "reading_proposal"
	StatusCurrentlyReading = "currently_reading"
	StatusAlreadyRead      = "already_read"
)

// ValidationError reports a query parameter that breaks an input rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// Book is the catalog book of an entry.
type Book struct {
	ID        int64
	Title     string
	Author    string
	CreatedBy int64
	CreatedAt time.Time
	CoverURL  *string // nil when the book has no cover
}

// Proposal is the proposal that gives an entry its status.
type Proposal struct {
	ID         int64
	ProposedBy int64
	// ProposedByName is the proposer's current display name, kept even
	// after the member is removed.
	ProposedByName string
	Status         string  // a proposal_status enum value
	Pitch          *string // nil when the proposer gave none
	CreatedAt      time.Time
	VoteCount      int64 // votes from members who are not removed
	Voted          bool  // whether the caller has voted
}

// Reading is the club reading that came from an entry's proposal.
type Reading struct {
	ID        int64
	StartsOn  *time.Time // a date at UTC midnight; nil when unset
	EndsOn    *time.Time // a date at UTC midnight; nil when unset
	CreatedBy int64
	CreatedAt time.Time
}

// Entry is one proposal in the library, with its book and its reading.
type Entry struct {
	Book     Book
	Proposal Proposal
	Reading  *Reading // nil when the proposal has no reading (reading_proposal)
}

// Page is one page of entries. NextCursor is empty on the last page.
type Page struct {
	Entries    []Entry
	NextCursor string
}

// Store reads library entries.
type Store interface {
	// List returns up to limit entries whose proposal has the given status,
	// newest proposal first, with Voted set for callerID. beforeID 0 starts
	// at the newest; otherwise only proposals with a smaller id are returned.
	List(ctx context.Context, status string, callerID, beforeID int64, limit int32) ([]Entry, error)
}

// Service holds the library rules.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// List validates the raw query parameters and returns one page of entries in
// the given status, as seen by callerID.
func (s *Service) List(ctx context.Context, callerID int64, statusParam, limitParam, cursorParam string) (Page, error) {
	switch statusParam {
	case StatusReadingProposal, StatusCurrentlyReading, StatusAlreadyRead:
	default:
		return Page{}, &ValidationError{Field: "status", Message: "status must be one of reading_proposal, currently_reading, already_read"}
	}

	limit := defaultPageLimit
	if limitParam != "" {
		n, err := strconv.Atoi(limitParam)
		if err != nil || n < 1 || n > maxPageLimit {
			return Page{}, &ValidationError{Field: "limit", Message: "limit must be an integer from 1 to 100"}
		}
		limit = n
	}

	var beforeID int64
	if cursorParam != "" {
		n, err := strconv.ParseInt(cursorParam, 10, 64)
		if err != nil || n < 1 {
			return Page{}, &ValidationError{Field: "cursor", Message: "cursor is not a value returned as next_cursor"}
		}
		beforeID = n
	}

	// One extra row tells whether another page exists.
	entries, err := s.store.List(ctx, statusParam, callerID, beforeID, int32(limit+1))
	if err != nil {
		return Page{}, fmt.Errorf("list library: %w", err)
	}
	page := Page{Entries: entries}
	if len(entries) > limit {
		page.Entries = entries[:limit]
		page.NextCursor = strconv.FormatInt(page.Entries[limit-1].Proposal.ID, 10)
	}
	return page, nil
}
