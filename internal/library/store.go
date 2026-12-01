package library

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/joacoague15/mate-literario-server/internal/library/librarydb"
)

// PgStore is the PostgreSQL Store, built on the sqlc queries.
type PgStore struct {
	q *librarydb.Queries
}

// NewStore returns a Store backed by pool.
func NewStore(pool *pgxpool.Pool) *PgStore {
	return &PgStore{q: librarydb.New(pool)}
}

// List returns up to limit entries in the given status, newest proposal
// first. It is one statement, so the page is a consistent snapshot.
func (s *PgStore) List(ctx context.Context, status string, callerID, beforeID int64, limit int32) ([]Entry, error) {
	rows, err := s.q.ListLibraryEntries(ctx, librarydb.ListLibraryEntriesParams{
		CallerID: callerID,
		Status:   librarydb.ProposalStatus(status),
		BeforeID: beforeID,
		RowLimit: limit,
	})
	if err != nil {
		return nil, fmt.Errorf("select library entries: %w", err)
	}
	entries := make([]Entry, len(rows))
	for i, r := range rows {
		entries[i] = toEntry(r)
	}
	return entries, nil
}

func toEntry(r librarydb.ListLibraryEntriesRow) Entry {
	e := Entry{
		Book: Book{
			ID:        r.BookID,
			Title:     r.Title,
			Author:    r.Author,
			CreatedBy: r.BookCreatedBy,
			CreatedAt: r.BookCreatedAt,
		},
		Proposal: Proposal{
			ID:             r.ProposalID,
			ProposedBy:     r.ProposedBy,
			ProposedByName: r.ProposedByName,
			Status:         string(r.Status),
			CreatedAt:      r.ProposalCreatedAt,
			VoteCount:      r.VoteCount,
			Voted:          r.Voted,
		},
	}
	if r.BookCoverUrl.Valid {
		coverURL := r.BookCoverUrl.String
		e.Book.CoverURL = &coverURL
	}
	if r.Pitch.Valid {
		pitch := r.Pitch.String
		e.Proposal.Pitch = &pitch
	}
	// The left join found a reading only when its id is not null.
	if r.ReadingID.Valid {
		e.Reading = &Reading{
			ID:        r.ReadingID.Int64,
			StartsOn:  fromDate(r.StartsOn),
			EndsOn:    fromDate(r.EndsOn),
			CreatedBy: r.ReadingCreatedBy.Int64,
			CreatedAt: r.ReadingCreatedAt.Time,
		}
	}
	return e
}

func fromDate(d pgtype.Date) *time.Time {
	if !d.Valid {
		return nil
	}
	return &d.Time
}
