package proposal

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/joacoague15/mate-literario-server/internal/proposal/proposaldb"
)

const (
	uniqueViolation = "23505"
	// oneCurrentlyReading is the partial unique index in
	// 00001_initial_schema.sql that allows one currently_reading proposal.
	oneCurrentlyReading = "proposals_one_currently_reading"
)

// StartFromProposal picks an open proposal: its status change and picked
// fields are one update, in one transaction with the row lock.
func (s *PgStore) StartFromProposal(ctx context.Context, proposalID, adminID int64, startsOn, endsOn *time.Time) (Proposal, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Proposal{}, false, fmt.Errorf("begin: %w", err)
	}
	// A no-op after Commit; on failure the original error is the one to return.
	defer tx.Rollback(ctx)

	qtx := s.q.WithTx(tx)
	prop, err := qtx.GetProposalForUpdate(ctx, proposalID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Proposal{}, false, ErrNotFound
	}
	if err != nil {
		return Proposal{}, false, fmt.Errorf("select proposal: %w", err)
	}
	switch prop.Status {
	case proposaldb.ProposalStatusAlreadyRead:
		return Proposal{}, false, ErrProposalNotOpen
	case proposaldb.ProposalStatusCurrentlyReading:
		p, err := getProposal(ctx, qtx, proposalID, adminID)
		return p, false, err
	}
	p, err := pick(ctx, tx, qtx, prop.ID, adminID, startsOn, endsOn)
	return p, err == nil, err
}

// StartFromBook starts a reading of a catalog book. The current-reading check
// is a fast answer; the unique index decides a race with another start.
func (s *PgStore) StartFromBook(ctx context.Context, bookID, adminID int64, startsOn, endsOn *time.Time) (Proposal, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Proposal{}, false, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.q.WithTx(tx)
	exists, err := qtx.BookExists(ctx, bookID)
	if err != nil {
		return Proposal{}, false, fmt.Errorf("select book: %w", err)
	}
	if !exists {
		return Proposal{}, false, ErrBookNotFound
	}

	current, err := qtx.GetCurrentReading(ctx)
	switch {
	case err == nil && current.BookID == bookID:
		p, err := getProposal(ctx, qtx, current.ID, adminID)
		return p, false, err
	case err == nil:
		return Proposal{}, false, ErrReadingInProgress
	case !errors.Is(err, pgx.ErrNoRows):
		return Proposal{}, false, fmt.Errorf("select current reading: %w", err)
	}

	proposalID, err := qtx.GetOpenProposalIDForBookForUpdate(ctx, bookID)
	switch {
	case err == nil:
		p, err := pick(ctx, tx, qtx, proposalID, adminID, startsOn, endsOn)
		return p, err == nil, err
	case !errors.Is(err, pgx.ErrNoRows):
		return Proposal{}, false, fmt.Errorf("select open proposal: %w", err)
	}

	// Nobody proposed the book: this proposal only carries the reading, so it
	// gets no XP award and no vote.
	proposalID, err = qtx.CreatePickedProposal(ctx, proposaldb.CreatePickedProposalParams{
		BookID:   bookID,
		AdminID:  adminID,
		StartsOn: toDate(startsOn),
		EndsOn:   toDate(endsOn),
	})
	if isReadingInProgress(err) {
		return Proposal{}, false, ErrReadingInProgress
	}
	// The book was deleted with its open proposal after the check above.
	if isBookFKViolation(err) {
		return Proposal{}, false, ErrBookNotFound
	}
	if err != nil {
		return Proposal{}, false, fmt.Errorf("insert proposal: %w", err)
	}
	p, err := commitProposal(ctx, tx, qtx, proposalID, adminID)
	return p, err == nil, err
}

// pick moves a locked open proposal to currently_reading with its picked
// fields, then commits.
func pick(ctx context.Context, tx pgx.Tx, qtx *proposaldb.Queries, proposalID, adminID int64, startsOn, endsOn *time.Time) (Proposal, error) {
	err := qtx.PickProposal(ctx, proposaldb.PickProposalParams{
		ID:       proposalID,
		PickedBy: adminID,
		StartsOn: toDate(startsOn),
		EndsOn:   toDate(endsOn),
	})
	// The failed statement aborted the transaction; nothing more can run in it.
	if isReadingInProgress(err) {
		return Proposal{}, ErrReadingInProgress
	}
	if err != nil {
		return Proposal{}, fmt.Errorf("update proposal: %w", err)
	}
	return commitProposal(ctx, tx, qtx, proposalID, adminID)
}

// Finish marks a picked proposal as read. The row is locked first, so a
// repeated finish waits and then sees already_read.
func (s *PgStore) Finish(ctx context.Context, id, callerID int64, endsOn *time.Time) (Proposal, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Proposal{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.q.WithTx(tx)
	locked, err := qtx.GetProposalForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Proposal{}, ErrNotFound
	}
	if err != nil {
		return Proposal{}, fmt.Errorf("select proposal: %w", err)
	}
	switch locked.Status {
	case proposaldb.ProposalStatusReadingProposal:
		return Proposal{}, ErrNotPicked
	case proposaldb.ProposalStatusAlreadyRead:
		return getProposal(ctx, qtx, id, callerID)
	}
	if err := checkDateRange(fromDate(locked.StartsOn), endsOn); err != nil {
		return Proposal{}, err
	}
	if err := qtx.FinishProposal(ctx, proposaldb.FinishProposalParams{ID: id, EndsOn: toDate(endsOn)}); err != nil {
		return Proposal{}, fmt.Errorf("update proposal: %w", err)
	}
	return commitProposal(ctx, tx, qtx, id, callerID)
}

// SetDates edits a picked proposal's dates. The row is locked first, so the
// status and the stored dates it checks cannot change before the write.
func (s *PgStore) SetDates(ctx context.Context, id, callerID int64, startsOn, endsOn Edit[time.Time]) (Proposal, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Proposal{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.q.WithTx(tx)
	locked, err := qtx.GetProposalForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Proposal{}, ErrNotFound
	}
	if err != nil {
		return Proposal{}, fmt.Errorf("select proposal: %w", err)
	}
	if locked.Status == proposaldb.ProposalStatusReadingProposal {
		return Proposal{}, ErrNotPicked
	}
	start, end, err := editDates(fromDate(locked.StartsOn), fromDate(locked.EndsOn), startsOn, endsOn)
	if err != nil {
		return Proposal{}, err
	}
	if err := qtx.SetProposalDates(ctx, proposaldb.SetProposalDatesParams{ID: id, StartsOn: toDate(start), EndsOn: toDate(end)}); err != nil {
		return Proposal{}, fmt.Errorf("update proposal dates: %w", err)
	}
	return commitProposal(ctx, tx, qtx, id, callerID)
}

// commitProposal reads the written proposal back for callerID and commits.
func commitProposal(ctx context.Context, tx pgx.Tx, qtx *proposaldb.Queries, id, callerID int64) (Proposal, error) {
	p, err := getProposal(ctx, qtx, id, callerID)
	if err != nil {
		return Proposal{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Proposal{}, fmt.Errorf("commit: %w", err)
	}
	return p, nil
}

func getProposal(ctx context.Context, q *proposaldb.Queries, id, callerID int64) (Proposal, error) {
	row, err := q.GetProposalWithVotes(ctx, proposaldb.GetProposalWithVotesParams{ID: id, CallerID: callerID})
	if err != nil {
		return Proposal{}, fmt.Errorf("select proposal votes: %w", err)
	}
	return toProposal(row), nil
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
