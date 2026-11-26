// Package book holds the club's catalog: adding books and reading a book's
// details.
package book

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// maxFieldRunes caps title and author. It keeps both well under the size
// limit of a Postgres btree entry in books_title_author_key, so a long value
// is a validation error instead of an insert failure.
const maxFieldRunes = 200

// ErrNotFound is returned when no book has the requested id.
var ErrNotFound = errors.New("book not found")

// ValidationError reports a request field that breaks an input rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// Book is a catalog entry.
type Book struct {
	ID        int64
	Title     string
	Author    string
	CreatedBy int64
	CreatedAt time.Time
}

// Store persists books.
type Store interface {
	// FindOrCreate inserts the book, or returns the existing one with the same
	// trimmed, case-insensitive title and author. created reports an insert.
	FindOrCreate(ctx context.Context, title, author string, createdBy int64) (b Book, created bool, err error)
	// Get returns ErrNotFound for an unknown id.
	Get(ctx context.Context, id int64) (Book, error)
}

// Service holds the catalog rules.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Create validates title and author and adds the book for callerID, or
// returns the existing book with the same title and author (created false).
func (s *Service) Create(ctx context.Context, callerID int64, title, author string) (Book, bool, error) {
	title, err := validateField("title", title)
	if err != nil {
		return Book{}, false, err
	}
	author, err = validateField("author", author)
	if err != nil {
		return Book{}, false, err
	}
	b, created, err := s.store.FindOrCreate(ctx, title, author, callerID)
	if err != nil {
		return Book{}, false, fmt.Errorf("find or create book: %w", err)
	}
	return b, created, nil
}

// Get returns the book with the given id.
func (s *Service) Get(ctx context.Context, id int64) (Book, error) {
	b, err := s.store.Get(ctx, id)
	if err != nil {
		return Book{}, fmt.Errorf("get book: %w", err)
	}
	return b, nil
}

// validateField returns value trimmed, or a ValidationError naming field.
func validateField(field, value string) (string, error) {
	value = strings.TrimSpace(value)
	if n := utf8.RuneCountInString(value); n < 1 || n > maxFieldRunes {
		return "", &ValidationError{Field: field, Message: field + " must be 1 to 200 characters"}
	}
	// Postgres text cannot hold a NUL byte; the insert would fail with a 500.
	if strings.ContainsRune(value, 0) {
		return "", &ValidationError{Field: field, Message: field + " must not contain NUL characters"}
	}
	return value, nil
}
