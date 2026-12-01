// Package attendance records which members came to a meeting. An admin
// confirms a member, which awards XP, and can un-confirm, which removes the
// attendance and reverses the award.
package attendance

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

var (
	// ErrMeetingNotFound is returned when no meeting has the requested id.
	ErrMeetingNotFound = errors.New("meeting not found")
	// ErrMemberNotFound is returned when confirming a user id that names no
	// active member; a removed member counts as missing.
	ErrMemberNotFound = errors.New("member not found")
	// ErrForbidden means the caller is authenticated but is not an admin.
	ErrForbidden = errors.New("admin access required")
)

// Attendance means an admin confirmed that a member came to a meeting.
type Attendance struct {
	ID        int64
	MeetingID int64
	UserID    int64
	// UserName is the attendee's current display name, kept even after the
	// member is removed.
	UserName    string
	ConfirmedBy int64
	ConfirmedAt time.Time
}

// Store persists attendances and their XP.
type Store interface {
	// Confirm records that userID attended meetingID, confirmed by adminID,
	// and awards the member's XP in the same transaction. If the member is
	// already confirmed it returns that attendance unchanged and awards
	// nothing. It returns ErrMeetingNotFound, or ErrMemberNotFound when userID
	// is not an active member.
	Confirm(ctx context.Context, meetingID, userID, adminID int64) (Attendance, error)
	// Unconfirm deletes userID's attendance of meetingID and reverses its XP
	// award in the same transaction. Without an attendance it changes
	// nothing. It returns ErrMeetingNotFound.
	Unconfirm(ctx context.Context, meetingID, userID int64) error
	// List returns the meeting's attendances ordered by user id, or
	// ErrMeetingNotFound.
	List(ctx context.Context, meetingID int64) ([]Attendance, error)
}

// Service holds the attendance rules.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Confirm records, for an admin, that userID came to the meeting.
func (s *Service) Confirm(ctx context.Context, caller account.Identity, meetingID, userID int64) (Attendance, error) {
	if !caller.IsAdmin {
		return Attendance{}, ErrForbidden
	}
	a, err := s.store.Confirm(ctx, meetingID, userID, caller.UserID)
	if err != nil {
		return Attendance{}, fmt.Errorf("confirm attendance: %w", err)
	}
	return a, nil
}

// Unconfirm removes, for an admin, userID's attendance of the meeting.
func (s *Service) Unconfirm(ctx context.Context, caller account.Identity, meetingID, userID int64) error {
	if !caller.IsAdmin {
		return ErrForbidden
	}
	if err := s.store.Unconfirm(ctx, meetingID, userID); err != nil {
		return fmt.Errorf("unconfirm attendance: %w", err)
	}
	return nil
}

// List returns who attended the meeting.
func (s *Service) List(ctx context.Context, meetingID int64) ([]Attendance, error) {
	attendances, err := s.store.List(ctx, meetingID)
	if err != nil {
		return nil, fmt.Errorf("list attendances: %w", err)
	}
	return attendances, nil
}
