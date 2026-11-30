// Package bookfile holds the downloadable files of a book: admins upload an
// epub, pdf, or mobi, which is kept in a private storage bucket, and any
// member gets a short-lived signed link to download it.
package bookfile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

const (
	// MaxFileBytes is the largest accepted file: 50 MB.
	MaxFileBytes = 50 << 20
	// LinkLifetime is how long a download link stays valid.
	LinkLifetime = 60 * time.Second

	uploadTimeout = 5 * time.Minute
	signTimeout   = 10 * time.Second
)

// contentTypes maps each accepted format to the content type it is stored
// under. The formats mirror the check on book_files.format.
var contentTypes = map[string]string{
	"epub": "application/epub+zip",
	"pdf":  "application/pdf",
	"mobi": "application/x-mobipocket-ebook",
}

var (
	// ErrBookNotFound is returned when no book has the requested id.
	ErrBookNotFound = errors.New("book not found")
	// ErrFormatNotFound is returned for a format other than epub, pdf, or mobi.
	ErrFormatNotFound = errors.New("file format not found")
	// ErrFileNotFound is returned when the book has no file in the format.
	ErrFileNotFound = errors.New("file not found")
	// ErrForbidden means the caller is authenticated but is not an admin.
	ErrForbidden = errors.New("admin access required")
	// ErrLengthRequired means the upload did not declare its size.
	ErrLengthRequired = errors.New("Content-Length is required")
	// ErrTooLarge means the upload declares more than MaxFileBytes.
	ErrTooLarge = errors.New("the file must be at most 50 MB")
	// ErrBodyMismatch means the upload's body was not as long as declared.
	ErrBodyMismatch = errors.New("the request body does not match its Content-Length")
)

// ValidationError reports a request value that breaks an input rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// StorageError wraps a failure of the file storage service, as opposed to a
// failure of this server.
type StorageError struct {
	Err error
}

func (e *StorageError) Error() string { return "file storage: " + e.Err.Error() }
func (e *StorageError) Unwrap() error { return e.Err }

// File is one stored file of a book.
type File struct {
	ID         int64
	BookID     int64
	Format     string
	SizeBytes  int64
	UploadedBy int64
	CreatedAt  time.Time // when the current bytes were uploaded
}

// Link is a signed download URL and the moment it stops working.
type Link struct {
	URL       string
	ExpiresAt time.Time
}

// Store persists the book_files rows.
type Store interface {
	// BookTitle returns the book's title, or ErrBookNotFound.
	BookTitle(ctx context.Context, bookID int64) (string, error)
	// SaveFile records the file for (bookID, format), replacing the size,
	// uploader, and upload time of an earlier one.
	SaveFile(ctx context.Context, bookID int64, format, storagePath string, size, uploadedBy int64) (File, error)
	// ListFiles returns the book's files ordered by format.
	ListFiles(ctx context.Context, bookID int64) ([]File, error)
	// StoragePath returns where the book's file in format is stored, or
	// ErrFileNotFound.
	StoragePath(ctx context.Context, bookID int64, format string) (string, error)
}

// Storage is the object storage the files live in.
type Storage interface {
	// Upload stores size bytes from body at objectPath, replacing any object
	// already there.
	Upload(ctx context.Context, objectPath, contentType string, size int64, body io.Reader) error
	// SignedURL returns a URL that downloads objectPath as downloadName until
	// expiresIn has passed.
	SignedURL(ctx context.Context, objectPath string, expiresIn time.Duration, downloadName string) (string, error)
}

// Service holds the book file rules.
type Service struct {
	store   Store
	storage Storage
	now     func() time.Time
}

// NewService returns a Service backed by store and storage. now is the clock
// used for link expiry.
func NewService(store Store, storage Storage, now func() time.Time) *Service {
	return &Service{store: store, storage: storage, now: now}
}

// Upload stores body as the book's file in format, replacing an earlier one,
// and records it. Only admins may upload. size is the declared length of
// body; a negative size means it was not declared.
func (s *Service) Upload(ctx context.Context, caller account.Identity, bookID int64, format string, size int64, body io.Reader) (File, error) {
	contentType, ok := contentTypes[format]
	if !ok {
		return File{}, ErrFormatNotFound
	}
	if !caller.IsAdmin {
		return File{}, ErrForbidden
	}
	switch {
	case size < 0:
		return File{}, ErrLengthRequired
	case size == 0:
		return File{}, &ValidationError{Field: "file", Message: "the file must not be empty"}
	case size > MaxFileBytes:
		return File{}, ErrTooLarge
	}
	if _, err := s.store.BookTitle(ctx, bookID); err != nil {
		return File{}, fmt.Errorf("upload book file: %w", err)
	}

	// Storage first, then the row: a failed upload must leave no row behind.
	path := objectPath(bookID, format)
	counted := &countingReader{r: io.LimitReader(body, size+1)}
	uploadCtx, cancel := context.WithTimeout(ctx, uploadTimeout)
	defer cancel()
	err := s.storage.Upload(uploadCtx, path, contentType, size, counted)
	if counted.mismatch(size) {
		return File{}, ErrBodyMismatch
	}
	if err != nil {
		return File{}, fmt.Errorf("upload book file: %w", &StorageError{Err: err})
	}

	file, err := s.store.SaveFile(ctx, bookID, format, path, size, caller.UserID)
	if err != nil {
		return File{}, fmt.Errorf("upload book file: %w", err)
	}
	return file, nil
}

// List returns the book's files ordered by format.
func (s *Service) List(ctx context.Context, bookID int64) ([]File, error) {
	if _, err := s.store.BookTitle(ctx, bookID); err != nil {
		return nil, fmt.Errorf("list book files: %w", err)
	}
	files, err := s.store.ListFiles(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("list book files: %w", err)
	}
	return files, nil
}

// DownloadLink returns a new signed link to the book's file in format.
func (s *Service) DownloadLink(ctx context.Context, bookID int64, format string) (Link, error) {
	if _, ok := contentTypes[format]; !ok {
		return Link{}, ErrFormatNotFound
	}
	title, err := s.store.BookTitle(ctx, bookID)
	if err != nil {
		return Link{}, fmt.Errorf("book file link: %w", err)
	}
	path, err := s.store.StoragePath(ctx, bookID, format)
	if err != nil {
		return Link{}, fmt.Errorf("book file link: %w", err)
	}

	// The clock is read before signing, so the promised expiry is never later
	// than the real one.
	expiresAt := s.now().Add(LinkLifetime)
	signCtx, cancel := context.WithTimeout(ctx, signTimeout)
	defer cancel()
	url, err := s.storage.SignedURL(signCtx, path, LinkLifetime, downloadName(title, format))
	if err != nil {
		return Link{}, fmt.Errorf("book file link: %w", &StorageError{Err: err})
	}
	return Link{URL: url, ExpiresAt: expiresAt}, nil
}

// objectPath is where a book's file lives in the bucket. It is derived, never
// taken from the client, so a replace overwrites the same object.
func objectPath(bookID int64, format string) string {
	return "books/" + strconv.FormatInt(bookID, 10) + "." + format
}

// downloadName is the file name a link downloads under: the title with every
// character other than letters, digits, space, '-', and '_' replaced by '_'.
func downloadName(title, format string) string {
	safe := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, title)
	return safe + "." + format
}

// countingReader records how much of the request body was read and how the
// reading ended, so a body that does not match its declared length can be
// told apart from a storage failure.
type countingReader struct {
	r   io.Reader
	n   int64
	eof bool
	err error // the first read error other than io.EOF
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	switch {
	case err == io.EOF:
		c.eof = true
	case err != nil && c.err == nil:
		c.err = err
	}
	return n, err
}

// mismatch reports whether the body failed to read, ended before size bytes,
// or went past them. A body that storage stopped reading early is no mismatch.
func (c *countingReader) mismatch(size int64) bool {
	return c.err != nil || c.n > size || (c.eof && c.n < size)
}
