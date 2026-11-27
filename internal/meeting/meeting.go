// Package meeting holds the club's meetings about a reading: admins create and
// edit them while the reading is in progress, and any member can read them.
package meeting

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

// maxLocationRunes caps a location. location is not indexed, so this is a
// product limit only and can change without a migration.
const maxLocationRunes = 200

var (
	// ErrNotFound is returned when no meeting has the requested id.
	ErrNotFound = errors.New("meeting not found")
	// ErrReadingNotFound is returned when no reading has the requested id.
	ErrReadingNotFound = errors.New("reading not found")
	// ErrReadingFinished is returned when creating or editing a meeting of a
	// reading that is no longer currently_reading.
	ErrReadingFinished = errors.New("the reading is already finished")
	// ErrForbidden means the caller is authenticated but is not an admin.
	ErrForbidden = errors.New("admin access required")
)

// ValidationError reports a request field that breaks an input rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// Meeting is one club meeting about a reading.
type Meeting struct {
	ID          int64
	ReadingID   int64
	ScheduledAt time.Time
	Location    *string // nil when no place was given
	CreatedBy   int64
	CreatedAt   time.Time
}

// Store persists meetings.
type Store interface {
	// Create inserts a meeting of readingID, created by adminID. It returns
	// ErrReadingNotFound, or ErrReadingFinished when the reading is not
	// currently_reading.
	Create(ctx context.Context, readingID, adminID int64, scheduledAt time.Time, location *string) (Meeting, error)
	// Update replaces the meeting's time and location. It returns ErrNotFound,
	// or ErrReadingFinished when the meeting's reading is not
	// currently_reading.
	Update(ctx context.Context, id int64, scheduledAt time.Time, location *string) (Meeting, error)
	// Get returns the meeting with the given id, or ErrNotFound.
	Get(ctx context.Context, id int64) (Meeting, error)
	// List returns the reading's meetings ordered by time, then id, or
	// ErrReadingNotFound.
	List(ctx context.Context, readingID int64) ([]Meeting, error)
}

// Service holds the meeting rules.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Input is the body of a create or an edit. Both fields are the raw request
// values; nil means absent or null.
type Input struct {
	ScheduledAt *string
	Location    *string
}

// Create adds a meeting to a reading in progress, for an admin.
func (s *Service) Create(ctx context.Context, caller account.Identity, readingID int64, in Input) (Meeting, error) {
	if !caller.IsAdmin {
		return Meeting{}, ErrForbidden
	}
	scheduledAt, location, err := validate(in)
	if err != nil {
		return Meeting{}, err
	}
	m, err := s.store.Create(ctx, readingID, caller.UserID, scheduledAt, location)
	if err != nil {
		return Meeting{}, fmt.Errorf("create meeting: %w", err)
	}
	return m, nil
}

// Update replaces a meeting's time and location, for an admin. An absent
// location clears the stored one.
func (s *Service) Update(ctx context.Context, caller account.Identity, id int64, in Input) (Meeting, error) {
	if !caller.IsAdmin {
		return Meeting{}, ErrForbidden
	}
	scheduledAt, location, err := validate(in)
	if err != nil {
		return Meeting{}, err
	}
	m, err := s.store.Update(ctx, id, scheduledAt, location)
	if err != nil {
		return Meeting{}, fmt.Errorf("update meeting: %w", err)
	}
	return m, nil
}

// Get returns the meeting with the given id.
func (s *Service) Get(ctx context.Context, id int64) (Meeting, error) {
	m, err := s.store.Get(ctx, id)
	if err != nil {
		return Meeting{}, fmt.Errorf("get meeting: %w", err)
	}
	return m, nil
}

// List returns a reading's meetings, earliest first.
func (s *Service) List(ctx context.Context, readingID int64) ([]Meeting, error) {
	meetings, err := s.store.List(ctx, readingID)
	if err != nil {
		return nil, fmt.Errorf("list meetings: %w", err)
	}
	return meetings, nil
}

// validate returns the parsed time and the trimmed location (nil for a blank
// one), or a ValidationError.
func validate(in Input) (time.Time, *string, error) {
	scheduledAt, err := parseScheduledAt(in.ScheduledAt)
	if err != nil {
		return time.Time{}, nil, err
	}
	location, err := validateLocation(in.Location)
	if err != nil {
		return time.Time{}, nil, err
	}
	return scheduledAt, location, nil
}

// parseScheduledAt parses a required RFC 3339 date-time with an offset.
func parseScheduledAt(value *string) (time.Time, error) {
	invalid := &ValidationError{Field: "scheduled_at", Message: "scheduled_at must be an RFC 3339 date-time with an offset"}
	if value == nil {
		return time.Time{}, invalid
	}
	t, err := time.Parse(time.RFC3339, *value)
	if err != nil {
		return time.Time{}, invalid
	}
	// The instant is stored and returned in UTC. Postgres has no year zero,
	// and RFC 3339 cannot write a year above 9999.
	if y := t.UTC().Year(); y < 1 || y > 9999 {
		return time.Time{}, invalid
	}
	return t, nil
}

func validateLocation(value *string) (*string, error) {
	if value == nil {
		return nil, nil
	}
	location := strings.TrimSpace(*value)
	if location == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(location) > maxLocationRunes {
		return nil, &ValidationError{Field: "location", Message: "location must be at most 200 characters"}
	}
	// Postgres text cannot hold a NUL byte; the insert would fail with a 500.
	if strings.ContainsRune(location, 0) {
		return nil, &ValidationError{Field: "location", Message: "location must not contain NUL characters"}
	}
	return &location, nil
}
