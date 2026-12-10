// Package profile shows a member's club profile: display name, books
// attended, books rated, total XP, and the level derived from that XP. It is
// read-only.
package profile

import (
	"context"
	"errors"
	"fmt"

	"github.com/joacoague15/mate-literario-server/internal/xp"
)

// ErrNotFound is returned when no active member has the requested id; a
// removed member counts as missing.
var ErrNotFound = errors.New("member not found")

// Profile is what the club shows about a member. It never carries the email.
type Profile struct {
	UserID        int64
	DisplayName   string
	BooksAttended int64 // confirmed attendances, one per picked proposal
	BooksRated    int64 // books the member rated; one rating per book
	TotalXP       int64 // awards minus reversals
	Level         int64 // derived from TotalXP by xp.Level; never stored
}

// Store reads profiles.
type Store interface {
	// Get returns the active member's profile with Level unset, or
	// ErrNotFound.
	Get(ctx context.Context, userID int64) (Profile, error)
}

// Service holds the profile rules.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Get returns the member's profile with the level derived from their XP.
func (s *Service) Get(ctx context.Context, userID int64) (Profile, error) {
	p, err := s.store.Get(ctx, userID)
	if err != nil {
		return Profile{}, fmt.Errorf("get profile: %w", err)
	}
	p.Level = xp.Level(p.TotalXP)
	return p, nil
}
