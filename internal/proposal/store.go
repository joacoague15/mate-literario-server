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
// transaction, the proposer's proposal_created XP award. If the book already
// has an open proposal, it returns that one and awards nothing. Under READ
// COMMITTED each statement sees rows committed before it started, so the
// lookup after a conflict sees the row that caused it.
func (s *PgStore) FindOrCreate(ctx context.Context, bookID, proposedBy int64, pitch *string) (Proposal, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Proposal{}, false, fmt.Errorf("begin: %w", err)
	}
	// A no-op after Commit; on failure the original error is the one to return.
	defer tx.Rollback(ctx)

	qtx := s.q.WithTx(tx)
	row, err := qtx.CreateProposalIfAbsent(ctx, proposaldb.CreateProposalIfAbsentParams{
		BookID:     bookID,
		ProposedBy: proposedBy,
		Pitch:      toText(pitch),
	})
	created := err == nil
	switch {
	case created:
		awarded, err := xp.Award(ctx, tx, xp.Event{
			UserID:     proposedBy,
			RuleKey:    xp.RuleProposalCreated,
			SourceType: xp.SourceProposal,
			SourceID:   row.ID,
			Points:     xp.ProposalCreatedPoints,
		})
		if err != nil {
			return Proposal{}, false, fmt.Errorf("award proposal xp: %w", err)
		}
		if !awarded {
			// Proposal ids are never reused, so a brand-new proposal cannot
			// already hold an award; reaching this is a bug.
			return Proposal{}, false, fmt.Errorf("award proposal xp: proposal %d already awarded", row.ID)
		}
	case isBookFKViolation(err):
		return Proposal{}, false, ErrBookNotFound
	case errors.Is(err, pgx.ErrNoRows):
		row, err = qtx.GetOpenProposalForBook(ctx, bookID)
		if err != nil {
			// No rows here means the open proposal left reading_proposal between
			// the two statements. Nothing changes a proposal's status before
			// Feature 7 (Club readings); revisit this there.
			return Proposal{}, false, fmt.Errorf("select open proposal: %w", err)
		}
	default:
		return Proposal{}, false, fmt.Errorf("insert proposal: %w", err)
	}

	// On the conflict path this commits a transaction that only read.
	if err := tx.Commit(ctx); err != nil {
		return Proposal{}, false, fmt.Errorf("commit: %w", err)
	}
	return toProposal(row), created, nil
}

// isBookFKViolation reports whether err is the insert failing because book_id
// names no book.
func isBookFKViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == foreignKeyViolation && pgErr.ConstraintName == proposalsBookFK
}

// Get returns the proposal with the given id.
func (s *PgStore) Get(ctx context.Context, id int64) (Proposal, error) {
	row, err := s.q.GetProposal(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Proposal{}, ErrNotFound
	}
	if err != nil {
		return Proposal{}, fmt.Errorf("select proposal: %w", err)
	}
	return toProposal(row), nil
}

func toText(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func toProposal(r proposaldb.Proposal) Proposal {
	p := Proposal{
		ID:         r.ID,
		BookID:     r.BookID,
		ProposedBy: r.ProposedBy,
		Status:     string(r.Status),
		CreatedAt:  r.CreatedAt,
	}
	if r.Pitch.Valid {
		pitch := r.Pitch.String
		p.Pitch = &pitch
	}
	return p
}
