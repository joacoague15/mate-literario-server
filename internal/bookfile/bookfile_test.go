package bookfile

import (
	"context"
	"errors"
	"io"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

var (
	admin  = account.Identity{SessionID: 1, UserID: 1, IsAdmin: true}
	admin2 = account.Identity{SessionID: 3, UserID: 9, IsAdmin: true}
	member = account.Identity{SessionID: 2, UserID: 8}
)

// knownBook is the only book the fake store has.
const (
	knownBook  = 12
	knownTitle = "Cien años: soledad/2"
)

// fixedNow is the clock every test service uses.
var fixedNow = time.Date(2026, 11, 30, 18, 0, 0, 0, time.UTC)

type fileKey struct {
	bookID int64
	format string
}

type storedFile struct {
	file File
	path string
}

// fakeStore keeps the rows in memory. writes counts SaveFile calls that
// changed a row. err fails every call; saveErr fails only SaveFile. events is
// shared with fakeStorage to observe the order of the two writes.
type fakeStore struct {
	files   map[fileKey]storedFile
	nextID  int64
	writes  int
	err     error
	saveErr error
	events  *[]string
}

func (f *fakeStore) BookTitle(_ context.Context, bookID int64) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	if bookID != knownBook {
		return "", ErrBookNotFound
	}
	return knownTitle, nil
}

func (f *fakeStore) SaveFile(_ context.Context, bookID int64, format, storagePath string, size, uploadedBy int64) (File, error) {
	if f.err != nil {
		return File{}, f.err
	}
	if f.saveErr != nil {
		return File{}, f.saveErr
	}
	*f.events = append(*f.events, "row")
	f.writes++
	key := fileKey{bookID, format}
	cur, ok := f.files[key]
	if !ok {
		f.nextID++
		cur = storedFile{file: File{ID: f.nextID, BookID: bookID, Format: format}, path: storagePath}
	}
	cur.file.SizeBytes = size
	cur.file.UploadedBy = uploadedBy
	cur.file.CreatedAt = fixedNow.Add(time.Duration(f.writes) * time.Minute)
	f.files[key] = cur
	return cur.file, nil
}

func (f *fakeStore) ListFiles(_ context.Context, bookID int64) ([]File, error) {
	if f.err != nil {
		return nil, f.err
	}
	var files []File
	for key, sf := range f.files {
		if key.bookID == bookID {
			files = append(files, sf.file)
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Format < files[j].Format })
	return files, nil
}

func (f *fakeStore) StoragePath(_ context.Context, bookID int64, format string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	sf, ok := f.files[fileKey{bookID, format}]
	if !ok {
		return "", ErrFileNotFound
	}
	return sf.path, nil
}

// upload is one Upload call seen by fakeStorage.
type upload struct {
	path, contentType string
	size, read        int64
	head              string // the first bytes read, at most 64
	hadDeadline       bool
}

// sign is one SignedURL call seen by fakeStorage.
type sign struct {
	path, downloadName string
	expiresIn          time.Duration
	hadDeadline        bool
}

// fakeStorage records every call. err, when set, fails every call; an upload
// then fails without reading the body.
type fakeStorage struct {
	uploads []upload
	signs   []sign
	err     error
	events  *[]string
}

func (f *fakeStorage) Upload(ctx context.Context, objectPath, contentType string, size int64, body io.Reader) error {
	_, hadDeadline := ctx.Deadline()
	u := upload{path: objectPath, contentType: contentType, size: size, hadDeadline: hadDeadline}
	if f.err != nil {
		f.uploads = append(f.uploads, u)
		return f.err
	}
	head := make([]byte, 64)
	n, _ := io.ReadFull(body, head)
	rest, err := io.Copy(io.Discard, body)
	u.head, u.read = string(head[:n]), int64(n)+rest
	f.uploads = append(f.uploads, u)
	if err != nil {
		return err
	}
	if u.read != size {
		// A real client refuses a body that does not match its length.
		return errors.New("body length does not match the declared size")
	}
	*f.events = append(*f.events, "object")
	return nil
}

func (f *fakeStorage) SignedURL(ctx context.Context, objectPath string, expiresIn time.Duration, downloadName string) (string, error) {
	_, hadDeadline := ctx.Deadline()
	f.signs = append(f.signs, sign{path: objectPath, downloadName: downloadName, expiresIn: expiresIn, hadDeadline: hadDeadline})
	if f.err != nil {
		return "", f.err
	}
	return "https://storage.test/signed/" + objectPath + "?token=t", nil
}

func newFakes() (*fakeStore, *fakeStorage, *Service) {
	events := &[]string{}
	store := &fakeStore{files: map[fileKey]storedFile{}, events: events}
	storage := &fakeStorage{events: events}
	return store, storage, NewService(store, storage, func() time.Time { return fixedNow })
}

// zeros is an endless stream of zero bytes, for large bodies.
type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestUpload(t *testing.T) {
	ctx := context.Background()
	store, storage, svc := newFakes()

	got, err := svc.Upload(ctx, admin, knownBook, "epub", 10, strings.NewReader("epub bytes"))
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	want := File{ID: 1, BookID: knownBook, Format: "epub", SizeBytes: 10, UploadedBy: admin.UserID, CreatedAt: fixedNow.Add(time.Minute)}
	if got != want {
		t.Errorf("file = %+v, want %+v", got, want)
	}
	if len(storage.uploads) != 1 {
		t.Fatalf("storage uploads = %d, want 1", len(storage.uploads))
	}
	wantUpload := upload{path: "books/12.epub", contentType: "application/epub+zip", size: 10, read: 10, head: "epub bytes", hadDeadline: true}
	if storage.uploads[0] != wantUpload {
		t.Errorf("storage saw %+v, want %+v", storage.uploads[0], wantUpload)
	}
	if order := strings.Join(*store.events, ","); order != "object,row" {
		t.Errorf("write order = %s, want object,row", order)
	}
	if store.files[fileKey{knownBook, "epub"}].path != "books/12.epub" {
		t.Errorf("stored path = %q, want books/12.epub", store.files[fileKey{knownBook, "epub"}].path)
	}
}

func TestUploadReplaces(t *testing.T) {
	ctx := context.Background()
	store, storage, svc := newFakes()

	first, err := svc.Upload(ctx, admin, knownBook, "pdf", 3, strings.NewReader("one"))
	if err != nil {
		t.Fatalf("first Upload: %v", err)
	}
	second, err := svc.Upload(ctx, admin2, knownBook, "pdf", 5, strings.NewReader("three"))
	if err != nil {
		t.Fatalf("second Upload: %v", err)
	}
	if second.ID != first.ID || second.SizeBytes != 5 || second.UploadedBy != admin2.UserID || !second.CreatedAt.After(first.CreatedAt) {
		t.Errorf("replaced file = %+v, want the id of %+v with the new size, uploader, and time", second, first)
	}
	if storage.uploads[0].path != storage.uploads[1].path || storage.uploads[1].path != "books/12.pdf" {
		t.Errorf("paths = %q then %q, want books/12.pdf both times", storage.uploads[0].path, storage.uploads[1].path)
	}
	if len(store.files) != 1 {
		t.Errorf("stored rows = %d, want 1", len(store.files))
	}
}

func TestUploadContentTypes(t *testing.T) {
	want := map[string]string{
		"epub": "application/epub+zip",
		"pdf":  "application/pdf",
		"mobi": "application/x-mobipocket-ebook",
	}
	for format, contentType := range want {
		_, storage, svc := newFakes()
		if _, err := svc.Upload(context.Background(), admin, knownBook, format, 1, strings.NewReader("x")); err != nil {
			t.Fatalf("Upload(%s): %v", format, err)
		}
		if got := storage.uploads[0]; got.contentType != contentType || got.path != "books/12."+format {
			t.Errorf("Upload(%s) stored %s as %s, want books/12.%s as %s", format, got.path, got.contentType, format, contentType)
		}
	}
}

func TestUploadRefusals(t *testing.T) {
	tests := []struct {
		name    string
		caller  account.Identity
		bookID  int64
		format  string
		size    int64
		wantErr error  // matched with errors.Is; nil with wantMsg means a ValidationError
		wantMsg string // the ValidationError message
	}{
		{name: "member", caller: member, bookID: knownBook, format: "epub", size: 4, wantErr: ErrForbidden},
		{name: "member with an oversized file", caller: member, bookID: knownBook, format: "epub", size: MaxFileBytes + 1, wantErr: ErrForbidden},
		{name: "member on an unknown book", caller: member, bookID: 99, format: "epub", size: 4, wantErr: ErrForbidden},
		{name: "unknown format", caller: admin, bookID: knownBook, format: "txt", size: 4, wantErr: ErrFormatNotFound},
		{name: "uppercase format", caller: admin, bookID: knownBook, format: "EPUB", size: 4, wantErr: ErrFormatNotFound},
		{name: "empty format", caller: admin, bookID: knownBook, format: "", size: 4, wantErr: ErrFormatNotFound},
		{name: "unknown format from a member", caller: member, bookID: knownBook, format: "txt", size: 4, wantErr: ErrFormatNotFound},
		{name: "unknown book", caller: admin, bookID: 99, format: "epub", size: 4, wantErr: ErrBookNotFound},
		{name: "no declared size", caller: admin, bookID: knownBook, format: "epub", size: -1, wantErr: ErrLengthRequired},
		{name: "empty file", caller: admin, bookID: knownBook, format: "epub", size: 0, wantMsg: "the file must not be empty"},
		{name: "one byte over the limit", caller: admin, bookID: knownBook, format: "epub", size: MaxFileBytes + 1, wantErr: ErrTooLarge},
		{name: "oversized on an unknown book", caller: admin, bookID: 99, format: "epub", size: MaxFileBytes + 1, wantErr: ErrTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, storage, svc := newFakes()
			body := &countingReader{r: strings.NewReader("data")}
			_, err := svc.Upload(context.Background(), tt.caller, tt.bookID, tt.format, tt.size, body)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
			} else {
				var verr *ValidationError
				if !errors.As(err, &verr) || verr.Message != tt.wantMsg {
					t.Fatalf("error = %v, want the ValidationError %q", err, tt.wantMsg)
				}
			}
			if len(storage.uploads) != 0 || store.writes != 0 || body.n != 0 {
				t.Errorf("storage uploads = %d, store writes = %d, body bytes read = %d; want none", len(storage.uploads), store.writes, body.n)
			}
		})
	}
}

func TestUploadSizeLimits(t *testing.T) {
	for _, size := range []int64{1, MaxFileBytes} {
		store, storage, svc := newFakes()
		got, err := svc.Upload(context.Background(), admin, knownBook, "pdf", size, io.LimitReader(zeros{}, size))
		if err != nil {
			t.Fatalf("Upload of %d bytes: %v", size, err)
		}
		if got.SizeBytes != size || storage.uploads[0].read != size || store.writes != 1 {
			t.Errorf("Upload of %d bytes: file size %d, storage read %d, writes %d", size, got.SizeBytes, storage.uploads[0].read, store.writes)
		}
	}
}

func TestUploadBodyMismatch(t *testing.T) {
	boom := errors.New("connection reset")
	tests := []struct {
		name string
		size int64
		body io.Reader
	}{
		{name: "shorter than declared", size: 10, body: strings.NewReader("short")},
		{name: "longer than declared", size: 3, body: strings.NewReader("too long")},
		{name: "read failure", size: 10, body: io.MultiReader(strings.NewReader("part"), failingReader{boom})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, _, svc := newFakes()
			_, err := svc.Upload(context.Background(), admin, knownBook, "epub", tt.size, tt.body)
			if !errors.Is(err, ErrBodyMismatch) {
				t.Fatalf("error = %v, want ErrBodyMismatch", err)
			}
			if store.writes != 0 {
				t.Errorf("store writes = %d, want 0", store.writes)
			}
		})
	}
}

type failingReader struct{ err error }

func (f failingReader) Read([]byte) (int, error) { return 0, f.err }

func TestUploadStorageFailure(t *testing.T) {
	boom := errors.New("supabase storage answered status 500: boom")
	store, storage, svc := newFakes()
	storage.err = boom

	_, err := svc.Upload(context.Background(), admin, knownBook, "epub", 4, strings.NewReader("data"))
	var serr *StorageError
	if !errors.As(err, &serr) || !errors.Is(err, boom) {
		t.Fatalf("error = %v, want a StorageError wrapping the storage error", err)
	}
	if store.writes != 0 || len(store.files) != 0 {
		t.Errorf("store writes = %d, rows = %d; want none", store.writes, len(store.files))
	}
}

func TestUploadStoreFailure(t *testing.T) {
	boom := errors.New("boom")
	store, storage, svc := newFakes()
	store.saveErr = boom

	_, err := svc.Upload(context.Background(), admin, knownBook, "epub", 4, strings.NewReader("data"))
	var serr *StorageError
	if !errors.Is(err, boom) || errors.As(err, &serr) {
		t.Fatalf("error = %v, want the store error and no StorageError", err)
	}
	if len(storage.uploads) != 1 {
		t.Errorf("storage uploads = %d, want 1", len(storage.uploads))
	}
}

func TestList(t *testing.T) {
	ctx := context.Background()
	_, _, svc := newFakes()

	files, err := svc.List(ctx, knownBook)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(files) != 0 {
		t.Errorf("files = %+v, want none", files)
	}

	for _, format := range []string{"pdf", "mobi", "epub"} {
		if _, err := svc.Upload(ctx, admin, knownBook, format, 1, strings.NewReader("x")); err != nil {
			t.Fatalf("Upload(%s): %v", format, err)
		}
	}
	if files, err = svc.List(ctx, knownBook); err != nil {
		t.Fatalf("List: %v", err)
	}
	var formats []string
	for _, f := range files {
		formats = append(formats, f.Format)
	}
	if got := strings.Join(formats, ","); got != "epub,mobi,pdf" {
		t.Errorf("formats = %s, want epub,mobi,pdf", got)
	}

	if _, err := svc.List(ctx, 99); !errors.Is(err, ErrBookNotFound) {
		t.Errorf("List(unknown book) error = %v, want ErrBookNotFound", err)
	}
}

func TestDownloadLink(t *testing.T) {
	ctx := context.Background()
	_, storage, svc := newFakes()
	if _, err := svc.Upload(ctx, admin, knownBook, "epub", 1, strings.NewReader("x")); err != nil {
		t.Fatalf("Upload: %v", err)
	}

	link, err := svc.DownloadLink(ctx, knownBook, "epub")
	if err != nil {
		t.Fatalf("DownloadLink: %v", err)
	}
	want := Link{URL: "https://storage.test/signed/books/12.epub?token=t", ExpiresAt: fixedNow.Add(60 * time.Second)}
	if link != want {
		t.Errorf("link = %+v, want %+v", link, want)
	}
	wantSign := sign{path: "books/12.epub", downloadName: "Cien años_ soledad_2.epub", expiresIn: 60 * time.Second, hadDeadline: true}
	if len(storage.signs) != 1 || storage.signs[0] != wantSign {
		t.Errorf("storage signs = %+v, want one %+v", storage.signs, wantSign)
	}
}

func TestDownloadLinkRefusals(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		bookID  int64
		format  string
		wantErr error
	}{
		{name: "format the book lacks", bookID: knownBook, format: "pdf", wantErr: ErrFileNotFound},
		{name: "unknown format", bookID: knownBook, format: "txt", wantErr: ErrFormatNotFound},
		{name: "unknown book", bookID: 99, format: "epub", wantErr: ErrBookNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, storage, svc := newFakes()
			if _, err := svc.Upload(ctx, admin, knownBook, "epub", 1, strings.NewReader("x")); err != nil {
				t.Fatalf("Upload: %v", err)
			}
			if _, err := svc.DownloadLink(ctx, tt.bookID, tt.format); !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if len(storage.signs) != 0 {
				t.Errorf("storage signs = %d, want 0", len(storage.signs))
			}
		})
	}
}

func TestDownloadLinkSigningFailure(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("supabase storage answered status 503: down")
	_, storage, svc := newFakes()
	if _, err := svc.Upload(ctx, admin, knownBook, "epub", 1, strings.NewReader("x")); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	storage.err = boom

	_, err := svc.DownloadLink(ctx, knownBook, "epub")
	var serr *StorageError
	if !errors.As(err, &serr) || !errors.Is(err, boom) {
		t.Fatalf("error = %v, want a StorageError wrapping the storage error", err)
	}
}

func TestStoreErrorsAreWrapped(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("boom")
	store, storage, svc := newFakes()
	store.err = boom

	_, uploadErr := svc.Upload(ctx, admin, knownBook, "epub", 4, strings.NewReader("data"))
	_, listErr := svc.List(ctx, knownBook)
	_, linkErr := svc.DownloadLink(ctx, knownBook, "epub")
	for call, err := range map[string]error{"Upload": uploadErr, "List": listErr, "DownloadLink": linkErr} {
		var serr *StorageError
		if !errors.Is(err, boom) || errors.As(err, &serr) {
			t.Errorf("%s error = %v, want the store error and no StorageError", call, err)
		}
	}
	if len(storage.uploads) != 0 {
		t.Errorf("storage uploads = %d, want 0", len(storage.uploads))
	}
}

func TestDownloadName(t *testing.T) {
	tests := []struct{ title, format, want string }{
		{"Rayuela", "epub", "Rayuela.epub"},
		{"El túnel - 2a edición_final", "pdf", "El túnel - 2a edición_final.pdf"},
		{`a/b\c:d*e?f"g<h>i|j.k`, "mobi", "a_b_c_d_e_f_g_h_i_j_k.mobi"},
		{"línea\nnueva\ty; \"comillas\"", "pdf", "línea_nueva_y_ _comillas_.pdf"},
	}
	for _, tt := range tests {
		if got := downloadName(tt.title, tt.format); got != tt.want {
			t.Errorf("downloadName(%q, %q) = %q, want %q", tt.title, tt.format, got, tt.want)
		}
	}
}
