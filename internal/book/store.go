package book

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/joacoague15/mate-literario-server/internal/book/bookdb"
)

const (
	uniqueViolation = "23505"
	// titleAuthorKey is the unique index in 00001_initial_schema.sql on the
	// trimmed, lowercased title and author.
	titleAuthorKey = "books_title_author_key"
	// maxFindOrCreateAttempts bounds FindOrCreate's insert-then-lookup loop.
	// Each extra attempt needs a delete or an edit to land between the two
	// statements.
	maxFindOrCreateAttempts = 3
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
// Under READ COMMITTED the lookup sees the row that caused the conflict, so
// the two statements need no transaction. That row is missing only when the
// book was deleted with its proposal, or its title or author was edited, in
// between; then it inserts again.
func (s *PgStore) FindOrCreate(ctx context.Context, title, author string, createdBy int64) (Book, bool, error) {
	for attempt := 1; ; attempt++ {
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
		if err == nil {
			return toBook(row), false, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) || attempt == maxFindOrCreateAttempts {
			return Book{}, false, fmt.Errorf("select existing book: %w", err)
		}
	}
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

// Update changes the title and author that are not nil. It is one statement
// that keeps the others from the current row, so concurrent edits of different
// fields are both kept and no transaction is needed.
func (s *PgStore) Update(ctx context.Context, id int64, title, author *string) (Book, error) {
	row, err := s.q.UpdateBook(ctx, bookdb.UpdateBookParams{
		ID:     id,
		Title:  toText(title),
		Author: toText(author),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Book{}, ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation && pgErr.ConstraintName == titleAuthorKey {
		return Book{}, ErrDuplicate
	}
	if err != nil {
		return Book{}, fmt.Errorf("update book: %w", err)
	}
	return toBook(row), nil
}

// SetCover stores coverURL on the book, or removes the cover when it is nil.
// It is one statement, so concurrent calls need no transaction: the last wins.
func (s *PgStore) SetCover(ctx context.Context, id int64, coverURL *string) (Book, error) {
	row, err := s.q.SetBookCover(ctx, bookdb.SetBookCoverParams{ID: id, CoverUrl: toText(coverURL)})
	if errors.Is(err, pgx.ErrNoRows) {
		return Book{}, ErrNotFound
	}
	if err != nil {
		return Book{}, fmt.Errorf("update book cover: %w", err)
	}
	return toBook(row), nil
}

func toText(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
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
