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
)

const (
	foreignKeyViolation = "23503"
	// proposalsBookFK is Postgres's default name for the inline
	// "book_id ... references books (id)" in 00001_initial_schema.sql.
	proposalsBookFK = "proposals_book_id_fkey"
)

// PgStore is the PostgreSQL Store, built on the sqlc queries.
type PgStore struct {
	q *proposaldb.Queries
}

// NewStore returns a Store backed by pool.
func NewStore(pool *pgxpool.Pool) *PgStore {
	return &PgStore{q: proposaldb.New(pool)}
}

// FindOrCreate inserts an open proposal for bookID unless the book already has
// one, in which case it returns that one. Under READ COMMITTED the lookup sees
// the row that caused the conflict, so the two statements need no transaction.
func (s *PgStore) FindOrCreate(ctx context.Context, bookID, proposedBy int64, pitch *string) (Proposal, bool, error) {
	row, err := s.q.CreateProposalIfAbsent(ctx, proposaldb.CreateProposalIfAbsentParams{
		BookID:     bookID,
		ProposedBy: proposedBy,
		Pitch:      toText(pitch),
	})
	if err == nil {
		return toProposal(row), true, nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == foreignKeyViolation && pgErr.ConstraintName == proposalsBookFK {
		return Proposal{}, false, ErrBookNotFound
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Proposal{}, false, fmt.Errorf("insert proposal: %w", err)
	}

	row, err = s.q.GetOpenProposalForBook(ctx, bookID)
	if err != nil {
		// No rows here means the open proposal left reading_proposal between
		// the two statements. Nothing changes a proposal's status before
		// Feature 7 (Club readings); revisit this there.
		return Proposal{}, false, fmt.Errorf("select open proposal: %w", err)
	}
	return toProposal(row), false, nil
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
