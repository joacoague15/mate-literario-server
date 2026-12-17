package proposal

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/joacoague15/mate-literario-server/internal/proposal/proposaldb"
	"github.com/joacoague15/mate-literario-server/internal/xp"
)

const (
	foreignKeyViolation = "23503"
	// proposalsBookFK is Postgres's default name for the inline
	// "book_id ... references books (id)" in 00001_initial_schema.sql.
	proposalsBookFK = "proposals_book_id_fkey"
	// maxFindOrCreateAttempts bounds FindOrCreate's insert-then-lookup loop.
	// Each extra attempt needs a pick or a delete to land between the two
	// statements.
	maxFindOrCreateAttempts = 3
)

// PgStore is the PostgreSQL Store, built on the sqlc queries.
type PgStore struct {
	pool *pgxpool.Pool
	q    *proposaldb.Queries
}

// NewStore returns a Store backed by pool.
func NewStore(pool *pgxpool.Pool) *PgStore {
	return &PgStore{pool: pool, q: proposaldb.New(pool)}
}

// FindOrCreate inserts an open proposal for bookID and, in the same
// transaction, the proposer's proposal_created XP award and vote. If the book
// already has an open proposal, it returns that one, awards nothing, and
// records the caller's vote on it. Under READ COMMITTED each statement sees
// rows committed before it started, so the lookup after a conflict sees the
// row that caused it.
func (s *PgStore) FindOrCreate(ctx context.Context, bookID, proposedBy int64, pitch *string) (Proposal, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Proposal{}, false, fmt.Errorf("begin: %w", err)
	}
	// A no-op after Commit; on failure the original error is the one to return.
	defer tx.Rollback(ctx)

	qtx := s.q.WithTx(tx)
	var (
		proposalID int64
		created    bool
	)
	for attempt := 1; ; attempt++ {
		proposalID, err = qtx.CreateProposalIfAbsent(ctx, proposaldb.CreateProposalIfAbsentParams{
			BookID:     bookID,
			ProposedBy: proposedBy,
			Pitch:      toText(pitch),
		})
		created = err == nil
		if !errors.Is(err, pgx.ErrNoRows) {
			break
		}
		// The lookup locks the open proposal (FOR SHARE) until commit, so it
		// stays reading_proposal while the caller's vote is added below.
		existing, lookupErr := qtx.GetOpenProposalForBook(ctx, bookID)
		if lookupErr == nil {
			proposalID = existing
			break
		}
		// No rows here means an admin picked or deleted the open proposal
		// between the two statements, so the book has no open proposal any
		// more: insert again.
		if !errors.Is(lookupErr, pgx.ErrNoRows) || attempt == maxFindOrCreateAttempts {
			return Proposal{}, false, fmt.Errorf("select open proposal: %w", lookupErr)
		}
	}
	switch {
	case created:
		awarded, err := xp.Award(ctx, tx, xp.Event{
			UserID:     proposedBy,
			RuleKey:    xp.RuleProposalCreated,
			SourceType: xp.SourceProposal,
			SourceID:   proposalID,
			Points:     xp.ProposalCreatedPoints,
		})
		if err != nil {
			return Proposal{}, false, fmt.Errorf("award proposal xp: %w", err)
		}
		if !awarded {
			// Proposal ids are never reused, so a brand-new proposal cannot
			// already hold an award; reaching this is a bug.
			return Proposal{}, false, fmt.Errorf("award proposal xp: proposal %d already awarded", proposalID)
		}
	case isBookFKViolation(err):
		return Proposal{}, false, ErrBookNotFound
	case errors.Is(err, pgx.ErrNoRows):
		// The loop found the book's existing open proposal; proposalID holds it.
	default:
		return Proposal{}, false, fmt.Errorf("insert proposal: %w", err)
	}

	if err := qtx.InsertVote(ctx, proposaldb.InsertVoteParams{ProposalID: proposalID, UserID: proposedBy}); err != nil {
		return Proposal{}, false, fmt.Errorf("insert vote: %w", err)
	}
	p, err := qtx.GetProposalWithVotes(ctx, proposaldb.GetProposalWithVotesParams{ID: proposalID, CallerID: proposedBy})
	if err != nil {
		return Proposal{}, false, fmt.Errorf("select proposal votes: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Proposal{}, false, fmt.Errorf("commit: %w", err)
	}
	return toProposal(p), created, nil
}

// isBookFKViolation reports whether err is the insert failing because book_id
// names no book.
func isBookFKViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == foreignKeyViolation && pgErr.ConstraintName == proposalsBookFK
}

// Get returns the proposal with the given id, with Voted set for callerID.
func (s *PgStore) Get(ctx context.Context, id, callerID int64) (Proposal, error) {
	row, err := s.q.GetProposalWithVotes(ctx, proposaldb.GetProposalWithVotesParams{ID: id, CallerID: callerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Proposal{}, ErrNotFound
	}
	if err != nil {
		return Proposal{}, fmt.Errorf("select proposal: %w", err)
	}
	return toProposal(row), nil
}

// Vote records userID's vote on an open proposal.
func (s *PgStore) Vote(ctx context.Context, proposalID, userID int64) (Proposal, error) {
	return s.setVote(ctx, proposalID, userID, func(q *proposaldb.Queries) error {
		return q.InsertVote(ctx, proposaldb.InsertVoteParams{ProposalID: proposalID, UserID: userID})
	})
}

// Unvote removes userID's vote from an open proposal.
func (s *PgStore) Unvote(ctx context.Context, proposalID, userID int64) (Proposal, error) {
	return s.setVote(ctx, proposalID, userID, func(q *proposaldb.Queries) error {
		return q.DeleteVote(ctx, proposaldb.DeleteVoteParams{ProposalID: proposalID, UserID: userID})
	})
}

// setVote runs write on an open proposal in one transaction and returns the
// proposal as read for userID. The FOR SHARE status read blocks a concurrent
// status UPDATE until commit, so write never lands on a closed proposal.
// Share locks do not conflict, so different members' votes do not wait on
// each other; a same-member race ends in "on conflict do nothing" or a delete
// of zero rows.
func (s *PgStore) setVote(ctx context.Context, proposalID, userID int64, write func(*proposaldb.Queries) error) (Proposal, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Proposal{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.q.WithTx(tx)
	status, err := qtx.GetProposalStatusForShare(ctx, proposalID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Proposal{}, ErrNotFound
	}
	if err != nil {
		return Proposal{}, fmt.Errorf("select proposal status: %w", err)
	}
	if status != proposaldb.ProposalStatusReadingProposal {
		return Proposal{}, ErrVotingClosed
	}
	if err := write(qtx); err != nil {
		return Proposal{}, fmt.Errorf("write vote: %w", err)
	}
	row, err := qtx.GetProposalWithVotes(ctx, proposaldb.GetProposalWithVotesParams{ID: proposalID, CallerID: userID})
	if err != nil {
		return Proposal{}, fmt.Errorf("select proposal votes: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Proposal{}, fmt.Errorf("commit: %w", err)
	}
	return toProposal(row), nil
}

// Delete removes an open proposal, its votes, the proposer's XP for it, and
// its book when nothing else uses it, in one transaction. The row lock makes a concurrent vote or pick wait and then
// find no proposal, and makes this wait for a pick and then see its status.
func (s *PgStore) Delete(ctx context.Context, id int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.q.WithTx(tx)
	locked, err := qtx.GetProposalForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("select proposal: %w", err)
	}
	if locked.Status != proposaldb.ProposalStatusReadingProposal {
		return ErrAlreadyPicked
	}
	if err := qtx.DeleteProposalVotes(ctx, id); err != nil {
		return fmt.Errorf("delete votes: %w", err)
	}
	if err := qtx.DeleteProposal(ctx, id); err != nil {
		return fmt.Errorf("delete proposal: %w", err)
	}
	// Reverse reports false when there is no award to reverse. The API always
	// creates an open proposal with its award, but one reopened by hand in SQL
	// may have none, and that must not block deleting it.
	if _, err := xp.Reverse(ctx, tx, xp.Event{
		UserID:     locked.ProposedBy,
		RuleKey:    xp.RuleProposalCreated,
		SourceType: xp.SourceProposal,
		SourceID:   id,
	}); err != nil {
		return fmt.Errorf("reverse proposal xp: %w", err)
	}
	// Two statements: the delete needs a snapshot taken after the lock.
	if err := qtx.LockBook(ctx, locked.BookID); err != nil {
		return fmt.Errorf("lock book: %w", err)
	}
	if err := qtx.DeleteBookIfUnused(ctx, locked.BookID); err != nil {
		return fmt.Errorf("delete book: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func toText(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func toProposal(r proposaldb.GetProposalWithVotesRow) Proposal {
	p := Proposal{
		ID:             r.ID,
		BookID:         r.BookID,
		ProposedBy:     r.ProposedBy,
		ProposedByName: r.ProposedByName,
		Status:         string(r.Status),
		CreatedAt:      r.CreatedAt,
		VoteCount:      r.VoteCount,
		Voted:          r.Voted,
	}
	if r.Pitch.Valid {
		pitch := r.Pitch.String
		p.Pitch = &pitch
	}
	if r.PickedBy.Valid {
		pickedBy := r.PickedBy.Int64
		p.PickedBy = &pickedBy
	}
	if r.PickedAt.Valid {
		pickedAt := r.PickedAt.Time
		p.PickedAt = &pickedAt
	}
	p.StartsOn = fromDate(r.StartsOn)
	p.EndsOn = fromDate(r.EndsOn)
	return p
}
