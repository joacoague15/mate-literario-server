package attendance

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/joacoague15/mate-literario-server/internal/attendance/attendancedb"
	"github.com/joacoague15/mate-literario-server/internal/xp"
)

// PgStore is the PostgreSQL Store, built on the sqlc queries.
type PgStore struct {
	pool *pgxpool.Pool
	q    *attendancedb.Queries
}

// NewStore returns a Store backed by pool.
func NewStore(pool *pgxpool.Pool) *PgStore {
	return &PgStore{pool: pool, q: attendancedb.New(pool)}
}

// Confirm inserts the attendance and its XP award in one transaction. The
// proposal row is locked first, so attendance changes on one proposal run one
// after another and the lookup after a conflict always finds the row.
func (s *PgStore) Confirm(ctx context.Context, proposalID, userID, adminID int64) (Attendance, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Attendance{}, fmt.Errorf("begin: %w", err)
	}
	// A no-op after Commit; on failure the original error is the one to return.
	defer tx.Rollback(ctx)

	qtx := s.q.WithTx(tx)
	status, err := lockProposal(ctx, qtx, proposalID)
	if err != nil {
		return Attendance{}, err
	}
	active, err := qtx.ActiveUserExists(ctx, userID)
	if err != nil {
		return Attendance{}, fmt.Errorf("select member: %w", err)
	}
	if !active {
		return Attendance{}, ErrMemberNotFound
	}
	// State rules come after every existence check (see "Order of checks" in
	// openapi.yaml).
	if status == attendancedb.ProposalStatusReadingProposal {
		return Attendance{}, ErrProposalNotPicked
	}

	row, err := qtx.CreateAttendanceIfAbsent(ctx, attendancedb.CreateAttendanceIfAbsentParams{
		ProposalID:  proposalID,
		UserID:      userID,
		ConfirmedBy: adminID,
	})
	switch {
	case err == nil:
		awarded, err := xp.Award(ctx, tx, xp.Event{
			UserID:     userID,
			RuleKey:    xp.RuleAttendanceConfirmed,
			SourceType: xp.SourceAttendance,
			SourceID:   row.ID,
			Points:     xp.AttendanceConfirmedPoints,
		})
		if err != nil {
			return Attendance{}, fmt.Errorf("award attendance xp: %w", err)
		}
		if !awarded {
			// Attendance ids are never reused, so a brand-new attendance
			// cannot already hold an award; reaching this is a bug.
			return Attendance{}, fmt.Errorf("award attendance xp: attendance %d already awarded", row.ID)
		}
	case errors.Is(err, pgx.ErrNoRows):
		// Already confirmed: return it as it is and award nothing.
		existing, err := qtx.GetAttendance(ctx, attendancedb.GetAttendanceParams{ProposalID: proposalID, UserID: userID})
		if err != nil {
			return Attendance{}, fmt.Errorf("select existing attendance: %w", err)
		}
		row = attendancedb.CreateAttendanceIfAbsentRow(existing)
	default:
		return Attendance{}, fmt.Errorf("insert attendance: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Attendance{}, fmt.Errorf("commit: %w", err)
	}
	return toAttendance(row), nil
}

// Unconfirm deletes the attendance and writes the reversing XP event in one
// transaction, under the same proposal lock as Confirm. Neither the member nor
// the proposal's status is checked: a removed member's attendance can still be
// un-confirmed, and a proposal never picked has no attendance to delete.
func (s *PgStore) Unconfirm(ctx context.Context, proposalID, userID int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.q.WithTx(tx)
	if _, err := lockProposal(ctx, qtx, proposalID); err != nil {
		return err
	}
	id, err := qtx.DeleteAttendance(ctx, attendancedb.DeleteAttendanceParams{ProposalID: proposalID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		// Not confirmed: nothing to delete and nothing to reverse.
		return nil
	}
	if err != nil {
		return fmt.Errorf("delete attendance: %w", err)
	}
	reversed, err := xp.Reverse(ctx, tx, xp.Event{
		UserID:     userID,
		RuleKey:    xp.RuleAttendanceConfirmed,
		SourceType: xp.SourceAttendance,
		SourceID:   id,
	})
	if err != nil {
		return fmt.Errorf("reverse attendance xp: %w", err)
	}
	if !reversed {
		// Every attendance is inserted with its award and deleted with its
		// reversal, so a live attendance always has one unreversed award.
		// Failing here rolls the delete back.
		return fmt.Errorf("reverse attendance xp: attendance %d has no award to reverse", id)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// List returns a proposal's attendances. Only an open proposal can be deleted,
// and it has no attendances, so the existence check and the list need no
// transaction.
func (s *PgStore) List(ctx context.Context, proposalID int64) ([]Attendance, error) {
	exists, err := s.q.ProposalExists(ctx, proposalID)
	if err != nil {
		return nil, fmt.Errorf("select proposal: %w", err)
	}
	if !exists {
		return nil, ErrProposalNotFound
	}
	rows, err := s.q.ListAttendancesByProposal(ctx, proposalID)
	if err != nil {
		return nil, fmt.Errorf("select attendances: %w", err)
	}
	attendances := make([]Attendance, len(rows))
	for i, r := range rows {
		attendances[i] = toAttendance(attendancedb.CreateAttendanceIfAbsentRow(r))
	}
	return attendances, nil
}

// lockProposal locks the proposal row until commit and returns its status, or
// ErrProposalNotFound.
func lockProposal(ctx context.Context, q *attendancedb.Queries, proposalID int64) (attendancedb.ProposalStatus, error) {
	status, err := q.LockProposal(ctx, proposalID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrProposalNotFound
	}
	if err != nil {
		return "", fmt.Errorf("lock proposal: %w", err)
	}
	return status, nil
}

// toAttendance maps a query row. The three attendance queries return the
// same columns, so their row types convert to this one.
func toAttendance(r attendancedb.CreateAttendanceIfAbsentRow) Attendance {
	return Attendance{
		ID:          r.ID,
		ProposalID:  r.ProposalID,
		UserID:      r.UserID,
		UserName:    r.UserName,
		ConfirmedBy: r.ConfirmedBy,
		ConfirmedAt: r.ConfirmedAt,
	}
}
