package reading

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/joacoague15/mate-literario-server/internal/reading/readingdb"
)

const (
	uniqueViolation = "23505"
	// oneCurrentlyReading is the partial unique index in
	// 00001_initial_schema.sql that allows one currently_reading proposal.
	oneCurrentlyReading = "proposals_one_currently_reading"
)

// PgStore is the PostgreSQL Store, built on the sqlc queries.
type PgStore struct {
	pool *pgxpool.Pool
	q    *readingdb.Queries
}

// NewStore returns a Store backed by pool.
func NewStore(pool *pgxpool.Pool) *PgStore {
	return &PgStore{pool: pool, q: readingdb.New(pool)}
}

// StartFromProposal picks an open proposal: its status change and its reading
// are written in one transaction.
func (s *PgStore) StartFromProposal(ctx context.Context, proposalID, adminID int64, startsOn, endsOn *time.Time) (Reading, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Reading{}, false, fmt.Errorf("begin: %w", err)
	}
	// A no-op after Commit; on failure the original error is the one to return.
	defer tx.Rollback(ctx)

	qtx := s.q.WithTx(tx)
	prop, err := qtx.GetProposalForUpdate(ctx, proposalID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Reading{}, false, ErrProposalNotFound
	}
	if err != nil {
		return Reading{}, false, fmt.Errorf("select proposal: %w", err)
	}
	switch prop.Status {
	case readingdb.ProposalStatusAlreadyRead:
		return Reading{}, false, ErrProposalNotOpen
	case readingdb.ProposalStatusCurrentlyReading:
		id, err := qtx.GetReadingIDByProposal(ctx, proposalID)
		if err != nil {
			return Reading{}, false, fmt.Errorf("select reading of proposal: %w", err)
		}
		r, err := getReading(ctx, qtx, id)
		return r, false, err
	}
	r, err := pick(ctx, tx, qtx, prop.ID, prop.BookID, adminID, startsOn, endsOn)
	return r, err == nil, err
}

// StartFromBook starts a reading of a catalog book. The current-reading check
// is a fast answer; the unique index decides a race with another start.
func (s *PgStore) StartFromBook(ctx context.Context, bookID, adminID int64, startsOn, endsOn *time.Time) (Reading, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Reading{}, false, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.q.WithTx(tx)
	exists, err := qtx.BookExists(ctx, bookID)
	if err != nil {
		return Reading{}, false, fmt.Errorf("select book: %w", err)
	}
	if !exists {
		return Reading{}, false, ErrBookNotFound
	}

	current, err := qtx.GetCurrentReading(ctx)
	switch {
	case err == nil && current.BookID == bookID:
		r, err := getReading(ctx, qtx, current.ID)
		return r, false, err
	case err == nil:
		return Reading{}, false, ErrReadingInProgress
	case !errors.Is(err, pgx.ErrNoRows):
		return Reading{}, false, fmt.Errorf("select current reading: %w", err)
	}

	proposalID, err := qtx.GetOpenProposalIDForBookForUpdate(ctx, bookID)
	switch {
	case err == nil:
		r, err := pick(ctx, tx, qtx, proposalID, bookID, adminID, startsOn, endsOn)
		return r, err == nil, err
	case !errors.Is(err, pgx.ErrNoRows):
		return Reading{}, false, fmt.Errorf("select open proposal: %w", err)
	}

	// Nobody proposed the book: this proposal only carries the reading's
	// status, so it gets no XP award and no vote.
	proposalID, err = qtx.CreateReadingProposal(ctx, readingdb.CreateReadingProposalParams{BookID: bookID, ProposedBy: adminID})
	if isReadingInProgress(err) {
		return Reading{}, false, ErrReadingInProgress
	}
	if err != nil {
		return Reading{}, false, fmt.Errorf("insert proposal: %w", err)
	}
	r, err := createReading(ctx, tx, qtx, proposalID, bookID, adminID, startsOn, endsOn)
	return r, err == nil, err
}

// pick moves a locked open proposal to currently_reading and inserts its
// reading, then commits.
func pick(ctx context.Context, tx pgx.Tx, qtx *readingdb.Queries, proposalID, bookID, adminID int64, startsOn, endsOn *time.Time) (Reading, error) {
	err := qtx.MarkProposalCurrentlyReading(ctx, proposalID)
	// The failed statement aborted the transaction; nothing more can run in it.
	if isReadingInProgress(err) {
		return Reading{}, ErrReadingInProgress
	}
	if err != nil {
		return Reading{}, fmt.Errorf("update proposal status: %w", err)
	}
	return createReading(ctx, tx, qtx, proposalID, bookID, adminID, startsOn, endsOn)
}

// createReading inserts the reading of a currently_reading proposal, reads it
// back, and commits.
func createReading(ctx context.Context, tx pgx.Tx, qtx *readingdb.Queries, proposalID, bookID, adminID int64, startsOn, endsOn *time.Time) (Reading, error) {
	id, err := qtx.CreateReading(ctx, readingdb.CreateReadingParams{
		ProposalID: proposalID,
		BookID:     bookID,
		StartsOn:   toDate(startsOn),
		EndsOn:     toDate(endsOn),
		CreatedBy:  adminID,
	})
	if err != nil {
		return Reading{}, fmt.Errorf("insert reading: %w", err)
	}
	r, err := getReading(ctx, qtx, id)
	if err != nil {
		return Reading{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Reading{}, fmt.Errorf("commit: %w", err)
	}
	return r, nil
}

// Finish marks a reading as read. The proposal row is locked first, so a
// repeated finish waits and then sees already_read.
func (s *PgStore) Finish(ctx context.Context, id int64, endsOn *time.Time) (Reading, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Reading{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.q.WithTx(tx)
	locked, err := qtx.LockReadingProposal(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Reading{}, ErrNotFound
	}
	if err != nil {
		return Reading{}, fmt.Errorf("select reading: %w", err)
	}
	if locked.Status == readingdb.ProposalStatusAlreadyRead {
		return getReading(ctx, qtx, id)
	}
	if endsOn != nil {
		if err := checkDateRange(fromDate(locked.StartsOn), endsOn); err != nil {
			return Reading{}, err
		}
		if err := qtx.SetReadingEndsOn(ctx, readingdb.SetReadingEndsOnParams{ID: id, EndsOn: toDate(endsOn)}); err != nil {
			return Reading{}, fmt.Errorf("update reading end date: %w", err)
		}
	}
	if err := qtx.MarkProposalAlreadyRead(ctx, locked.ProposalID); err != nil {
		return Reading{}, fmt.Errorf("update proposal status: %w", err)
	}
	r, err := getReading(ctx, qtx, id)
	if err != nil {
		return Reading{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Reading{}, fmt.Errorf("commit: %w", err)
	}
	return r, nil
}

// Get returns the reading with the given id.
func (s *PgStore) Get(ctx context.Context, id int64) (Reading, error) {
	r, err := getReading(ctx, s.q, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Reading{}, ErrNotFound
	}
	return r, err
}

func getReading(ctx context.Context, q *readingdb.Queries, id int64) (Reading, error) {
	row, err := q.GetReading(ctx, id)
	if err != nil {
		return Reading{}, fmt.Errorf("select reading: %w", err)
	}
	return Reading{
		ID:         row.ID,
		ProposalID: row.ProposalID,
		BookID:     row.BookID,
		Status:     string(row.Status),
		StartsOn:   fromDate(row.StartsOn),
		EndsOn:     fromDate(row.EndsOn),
		CreatedBy:  row.CreatedBy,
		CreatedAt:  row.CreatedAt,
	}, nil
}

// isReadingInProgress reports whether err is a write failing because another
// proposal is already currently_reading.
func isReadingInProgress(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == uniqueViolation && pgErr.ConstraintName == oneCurrentlyReading
}

func toDate(t *time.Time) pgtype.Date {
	if t == nil {
		return pgtype.Date{}
	}
	return pgtype.Date{Time: *t, Valid: true}
}

func fromDate(d pgtype.Date) *time.Time {
	if !d.Valid {
		return nil
	}
	t := d.Time
	return &t
}
