package bookfile

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/joacoague15/mate-literario-server/internal/bookfile/bookfiledb"
)

const (
	foreignKeyViolation = "23503"
	// bookFilesBookFK is Postgres's default name for the inline
	// "book_id ... references books (id)" in 00001_initial_schema.sql.
	bookFilesBookFK = "book_files_book_id_fkey"
)

// PgStore is the PostgreSQL Store, built on the sqlc queries.
type PgStore struct {
	q *bookfiledb.Queries
}

// NewStore returns a Store backed by pool.
func NewStore(pool *pgxpool.Pool) *PgStore {
	return &PgStore{q: bookfiledb.New(pool)}
}

// BookTitle returns the book's title, or ErrBookNotFound.
func (s *PgStore) BookTitle(ctx context.Context, bookID int64) (string, error) {
	title, err := s.q.GetBookTitle(ctx, bookID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrBookNotFound
	}
	if err != nil {
		return "", fmt.Errorf("select book: %w", err)
	}
	return title, nil
}

// SaveFile upserts the row for (bookID, format). It returns ErrBookNotFound
// when the book was deleted during the upload; the stored object is then left
// unused, since book ids, and so object paths, are never reused.
func (s *PgStore) SaveFile(ctx context.Context, bookID int64, format, storagePath string, size, uploadedBy int64) (File, error) {
	row, err := s.q.UpsertBookFile(ctx, bookfiledb.UpsertBookFileParams{
		BookID:      bookID,
		Format:      format,
		StoragePath: storagePath,
		SizeBytes:   size,
		UploadedBy:  uploadedBy,
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == foreignKeyViolation && pgErr.ConstraintName == bookFilesBookFK {
		return File{}, ErrBookNotFound
	}
	if err != nil {
		return File{}, fmt.Errorf("upsert book file: %w", err)
	}
	return File{
		ID:         row.ID,
		BookID:     row.BookID,
		Format:     row.Format,
		SizeBytes:  row.SizeBytes,
		UploadedBy: row.UploadedBy,
		CreatedAt:  row.CreatedAt,
	}, nil
}

// ListFiles returns the book's files ordered by format.
func (s *PgStore) ListFiles(ctx context.Context, bookID int64) ([]File, error) {
	rows, err := s.q.ListBookFiles(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("select book files: %w", err)
	}
	files := make([]File, 0, len(rows))
	for _, row := range rows {
		files = append(files, File{
			ID:         row.ID,
			BookID:     row.BookID,
			Format:     row.Format,
			SizeBytes:  row.SizeBytes,
			UploadedBy: row.UploadedBy,
			CreatedAt:  row.CreatedAt,
		})
	}
	return files, nil
}

// StoragePath returns where the file is stored, or ErrFileNotFound.
func (s *PgStore) StoragePath(ctx context.Context, bookID int64, format string) (string, error) {
	row, err := s.q.GetBookFile(ctx, bookfiledb.GetBookFileParams{BookID: bookID, Format: format})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrFileNotFound
	}
	if err != nil {
		return "", fmt.Errorf("select book file: %w", err)
	}
	return row.StoragePath, nil
}
