package meeting

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/joacoague15/mate-literario-server/internal/meeting/meetingdb"
)

// PgStore is the PostgreSQL Store, built on the sqlc queries.
type PgStore struct {
	pool *pgxpool.Pool
	q    *meetingdb.Queries
}

// NewStore returns a Store backed by pool.
func NewStore(pool *pgxpool.Pool) *PgStore {
	return &PgStore{pool: pool, q: meetingdb.New(pool)}
}

// Create inserts a meeting of a reading in progress. The status read holds a
// share lock on the reading's proposal until commit, so a concurrent finish
// waits and the meeting never lands on a finished reading.
func (s *PgStore) Create(ctx context.Context, readingID, adminID int64, scheduledAt time.Time, location *string) (Meeting, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Meeting{}, fmt.Errorf("begin: %w", err)
	}
	// A no-op after Commit; on failure the original error is the one to return.
	defer tx.Rollback(ctx)

	qtx := s.q.WithTx(tx)
	status, err := qtx.LockReadingStatus(ctx, readingID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Meeting{}, ErrReadingNotFound
	}
	if err != nil {
		return Meeting{}, fmt.Errorf("select reading status: %w", err)
	}
	if status != meetingdb.ProposalStatusCurrentlyReading {
		return Meeting{}, ErrReadingFinished
	}
	row, err := qtx.CreateMeeting(ctx, meetingdb.CreateMeetingParams{
		ClubReadingID: readingID,
		ScheduledAt:   scheduledAt,
		Location:      toText(location),
		CreatedBy:     adminID,
	})
	if err != nil {
		return Meeting{}, fmt.Errorf("insert meeting: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Meeting{}, fmt.Errorf("commit: %w", err)
	}
	return toMeeting(row), nil
}

// Update replaces a meeting's time and location while its reading is in
// progress, under the same share lock as Create.
func (s *PgStore) Update(ctx context.Context, id int64, scheduledAt time.Time, location *string) (Meeting, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Meeting{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.q.WithTx(tx)
	status, err := qtx.LockMeetingReadingStatus(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Meeting{}, ErrNotFound
	}
	if err != nil {
		return Meeting{}, fmt.Errorf("select meeting's reading status: %w", err)
	}
	if status != meetingdb.ProposalStatusCurrentlyReading {
		return Meeting{}, ErrReadingFinished
	}
	// Meetings are never deleted, so the row found above is still there.
	row, err := qtx.UpdateMeeting(ctx, meetingdb.UpdateMeetingParams{
		ID:          id,
		ScheduledAt: scheduledAt,
		Location:    toText(location),
	})
	if err != nil {
		return Meeting{}, fmt.Errorf("update meeting: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Meeting{}, fmt.Errorf("commit: %w", err)
	}
	return toMeeting(row), nil
}

// Get returns the meeting with the given id.
func (s *PgStore) Get(ctx context.Context, id int64) (Meeting, error) {
	row, err := s.q.GetMeeting(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Meeting{}, ErrNotFound
	}
	if err != nil {
		return Meeting{}, fmt.Errorf("select meeting: %w", err)
	}
	return toMeeting(row), nil
}

// List returns a reading's meetings. Readings are never deleted, so the
// existence check and the list need no transaction.
func (s *PgStore) List(ctx context.Context, readingID int64) ([]Meeting, error) {
	exists, err := s.q.ReadingExists(ctx, readingID)
	if err != nil {
		return nil, fmt.Errorf("select reading: %w", err)
	}
	if !exists {
		return nil, ErrReadingNotFound
	}
	rows, err := s.q.ListMeetingsByReading(ctx, readingID)
	if err != nil {
		return nil, fmt.Errorf("select meetings: %w", err)
	}
	meetings := make([]Meeting, len(rows))
	for i, r := range rows {
		meetings[i] = toMeeting(r)
	}
	return meetings, nil
}

func toText(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func toMeeting(r meetingdb.Meeting) Meeting {
	m := Meeting{
		ID:          r.ID,
		ReadingID:   r.ClubReadingID,
		ScheduledAt: r.ScheduledAt,
		CreatedBy:   r.CreatedBy,
		CreatedAt:   r.CreatedAt,
	}
	if r.Location.Valid {
		location := r.Location.String
		m.Location = &location
	}
	return m
}
