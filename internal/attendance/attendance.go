// Package attendance records which members took part in a book the club is
// reading or has read: one attendance per member per picked proposal. An
// admin confirms a member, which awards XP, and can un-confirm, which removes
// the attendance and reverses the award.
package attendance

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

var (
	// ErrProposalNotFound is returned when no proposal has the requested id.
	ErrProposalNotFound = errors.New("proposal not found")
	// ErrProposalNotPicked is returned when confirming an attendance of a
	// proposal that is still reading_proposal.
	ErrProposalNotPicked = errors.New("attendance can be confirmed only once the club is reading this book or has read it")
	// ErrMemberNotFound is returned when confirming a user id that names no
	// active member; a removed member counts as missing.
	ErrMemberNotFound = errors.New("member not found")
	// ErrForbidden means the caller is authenticated but is not an admin.
	ErrForbidden = errors.New("admin access required")
)

// Attendance means an admin confirmed that a member took part in a picked
// proposal's reading.
type Attendance struct {
	ID         int64
	ProposalID int64
	UserID     int64
	// UserName is the attendee's current display name, kept even after the
	// member is removed.
	UserName    string
	ConfirmedBy int64
	ConfirmedAt time.Time
}

// Store persists attendances and their XP.
type Store interface {
	// Confirm records that userID attended proposalID, confirmed by adminID,
	// and awards the member's XP in the same transaction. If the member is
	// already confirmed it returns that attendance unchanged and awards
	// nothing. It returns ErrProposalNotFound, ErrProposalNotPicked when the
	// proposal is still reading_proposal, or ErrMemberNotFound when userID is
	// not an active member.
	Confirm(ctx context.Context, proposalID, userID, adminID int64) (Attendance, error)
	// Unconfirm deletes userID's attendance of proposalID and reverses its XP
	// award in the same transaction. Without an attendance it changes
	// nothing. It returns ErrProposalNotFound.
	Unconfirm(ctx context.Context, proposalID, userID int64) error
	// List returns the proposal's attendances ordered by user id, or
	// ErrProposalNotFound.
	List(ctx context.Context, proposalID int64) ([]Attendance, error)
}

// Service holds the attendance rules.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Confirm records, for an admin, that userID attended the proposal.
func (s *Service) Confirm(ctx context.Context, caller account.Identity, proposalID, userID int64) (Attendance, error) {
	if !caller.IsAdmin {
		return Attendance{}, ErrForbidden
	}
	a, err := s.store.Confirm(ctx, proposalID, userID, caller.UserID)
	if err != nil {
		return Attendance{}, fmt.Errorf("confirm attendance: %w", err)
	}
	return a, nil
}

// Unconfirm removes, for an admin, userID's attendance of the proposal.
func (s *Service) Unconfirm(ctx context.Context, caller account.Identity, proposalID, userID int64) error {
	if !caller.IsAdmin {
		return ErrForbidden
	}
	if err := s.store.Unconfirm(ctx, proposalID, userID); err != nil {
		return fmt.Errorf("unconfirm attendance: %w", err)
	}
	return nil
}

// List returns who attended the proposal.
func (s *Service) List(ctx context.Context, proposalID int64) ([]Attendance, error) {
	attendances, err := s.store.List(ctx, proposalID)
	if err != nil {
		return nil, fmt.Errorf("list attendances: %w", err)
	}
	return attendances, nil
}
