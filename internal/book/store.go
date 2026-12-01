package book

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/joacoague15/mate-literario-server/internal/book/bookdb"
)

// PgStore is the PostgreSQL Store, built on the sqlc queries.
type PgStore struct {
	q *bookdb.Queries
}

// NewStore returns a Store backed by pool.
func NewStore(pool *pgxpool.Pool) *PgStore {
	return &PgStore{q: bookdb.New(pool)}
}

// FindOrCreate inserts the book unless one with the same trimmed,
// case-insensitive title and author exists, in which case it returns that one.
// Books are never deleted, and under READ COMMITTED the lookup sees the row
// that caused the conflict, so the two statements need no transaction.
func (s *PgStore) FindOrCreate(ctx context.Context, title, author string, createdBy int64) (Book, bool, error) {
	row, err := s.q.CreateBookIfAbsent(ctx, bookdb.CreateBookIfAbsentParams{
		Title:     title,
		Author:    author,
		CreatedBy: createdBy,
	})
	if err == nil {
		return toBook(row), true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Book{}, false, fmt.Errorf("insert book: %w", err)
	}

	row, err = s.q.GetBookByKey(ctx, bookdb.GetBookByKeyParams{Title: title, Author: author})
	if err != nil {
		// No rows here means the conflicting book vanished, which never happens.
		return Book{}, false, fmt.Errorf("select existing book: %w", err)
	}
	return toBook(row), false, nil
}

// Get returns the book with the given id.
func (s *PgStore) Get(ctx context.Context, id int64) (Book, error) {
	row, err := s.q.GetBook(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Book{}, ErrNotFound
	}
	if err != nil {
		return Book{}, fmt.Errorf("select book: %w", err)
	}
	return toBook(row), nil
}

// SetCover stores coverURL on the book, or removes the cover when it is nil.
// It is one statement, so concurrent calls need no transaction: the last wins.
func (s *PgStore) SetCover(ctx context.Context, id int64, coverURL *string) (Book, error) {
	arg := bookdb.SetBookCoverParams{ID: id}
	if coverURL != nil {
		arg.CoverUrl = pgtype.Text{String: *coverURL, Valid: true}
	}
	row, err := s.q.SetBookCover(ctx, arg)
	if errors.Is(err, pgx.ErrNoRows) {
		return Book{}, ErrNotFound
	}
	if err != nil {
		return Book{}, fmt.Errorf("update book cover: %w", err)
	}
	return toBook(row), nil
}

func toBook(r bookdb.Book) Book {
	b := Book{
		ID:        r.ID,
		Title:     r.Title,
		Author:    r.Author,
		CreatedBy: r.CreatedBy,
		CreatedAt: r.CreatedAt,
	}
	if r.CoverUrl.Valid {
		coverURL := r.CoverUrl.String
		b.CoverURL = &coverURL
	}
	return b
}
