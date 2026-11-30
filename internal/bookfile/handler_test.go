package bookfile

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

// withCaller stands in for account.RequireAuth: it injects a fixed caller.
func withCaller(caller account.Identity) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(account.WithIdentity(r.Context(), caller)))
		})
	}
}

// passThrough is a broken auth middleware that sets no identity.
func passThrough(next http.Handler) http.Handler { return next }

// newTestMux returns a mux serving svc for one caller, and the log it writes.
func newTestMux(t *testing.T, svc *Service, auth func(http.Handler) http.Handler) (*http.ServeMux, *bytes.Buffer) {
	t.Helper()
	logs := &bytes.Buffer{}
	h := NewHandler(svc, slog.New(slog.NewTextHandler(logs, nil)), auth)
	mux := http.NewServeMux()
	h.Register(mux)
	return mux, logs
}

func get(mux *http.ServeMux, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	return w
}

// put uploads body with its real length declared.
func put(mux *http.ServeMux, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("PUT", path, strings.NewReader(body)))
	return w
}

// putDeclared uploads body while declaring length; -1 declares none.
func putDeclared(mux *http.ServeMux, path string, body io.Reader, length int64) *httptest.ResponseRecorder {
	r := httptest.NewRequest("PUT", path, body)
	r.ContentLength = length
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func wantBody(t *testing.T, w *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status = %d, want %d; body = %s", w.Code, status, w.Body.String())
	}
	if got := strings.TrimSpace(w.Body.String()); got != body {
		t.Errorf("body =\n%s\nwant\n%s", got, body)
	}
}

func wantError(t *testing.T, w *httptest.ResponseRecorder, status int, code, message string) {
	t.Helper()
	wantBody(t, w, status, `{"error":{"code":"`+code+`","message":"`+message+`"}}`)
}

func TestFileRoutes(t *testing.T) {
	_, _, svc := newFakes()
	adminMux, _ := newTestMux(t, svc, withCaller(admin))
	memberMux, _ := newTestMux(t, svc, withCaller(member))

	w := get(memberMux, "/v1/books/12/files")
	wantBody(t, w, http.StatusOK, `{"files":[]}`)
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	w = put(adminMux, "/v1/books/12/files/pdf", "pdf bytes")
	wantBody(t, w, http.StatusOK, `{"id":"1","book_id":"12","format":"pdf","size_bytes":9,"uploaded_by":"1","created_at":"2026-11-30T18:01:00Z"}`)

	w = put(adminMux, "/v1/books/12/files/epub", "epub")
	wantBody(t, w, http.StatusOK, `{"id":"2","book_id":"12","format":"epub","size_bytes":4,"uploaded_by":"1","created_at":"2026-11-30T18:02:00Z"}`)

	// A replace answers 200 with the same id and the new size and time.
	w = put(adminMux, "/v1/books/12/files/pdf", "a longer pdf")
	wantBody(t, w, http.StatusOK, `{"id":"1","book_id":"12","format":"pdf","size_bytes":12,"uploaded_by":"1","created_at":"2026-11-30T18:03:00Z"}`)

	w = get(memberMux, "/v1/books/12/files")
	wantBody(t, w, http.StatusOK, `{"files":[`+
		`{"id":"2","book_id":"12","format":"epub","size_bytes":4,"uploaded_by":"1","created_at":"2026-11-30T18:02:00Z"},`+
		`{"id":"1","book_id":"12","format":"pdf","size_bytes":12,"uploaded_by":"1","created_at":"2026-11-30T18:03:00Z"}]}`)

	w = get(memberMux, "/v1/books/12/files/pdf/download")
	wantBody(t, w, http.StatusOK, `{"url":"https://storage.test/signed/books/12.pdf?token=t","expires_at":"2026-11-30T18:01:00Z"}`)
}

func TestUploadIgnoresRequestContentType(t *testing.T) {
	_, storage, svc := newFakes()
	mux, _ := newTestMux(t, svc, withCaller(admin))

	r := httptest.NewRequest("PUT", "/v1/books/12/files/epub", strings.NewReader("data"))
	r.Header.Set("Content-Type", "text/html")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}
	if got := storage.uploads[0].contentType; got != "application/epub+zip" {
		t.Errorf("stored content type = %q, want application/epub+zip", got)
	}
}

func TestUploadRouteErrors(t *testing.T) {
	tests := []struct {
		name        string
		caller      account.Identity
		path        string
		body        io.Reader
		length      int64
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{name: "member", caller: member, path: "/v1/books/12/files/epub", body: strings.NewReader("data"), length: 4, wantStatus: 403, wantCode: "forbidden", wantMessage: "admin access required"},
		{name: "member without a length", caller: member, path: "/v1/books/12/files/epub", body: strings.NewReader("data"), length: -1, wantStatus: 403, wantCode: "forbidden", wantMessage: "admin access required"},
		{name: "unknown format", caller: admin, path: "/v1/books/12/files/txt", body: strings.NewReader("data"), length: 4, wantStatus: 404, wantCode: "not_found", wantMessage: "file format not found"},
		{name: "uppercase format", caller: admin, path: "/v1/books/12/files/PDF", body: strings.NewReader("data"), length: 4, wantStatus: 404, wantCode: "not_found", wantMessage: "file format not found"},
		{name: "unknown book", caller: admin, path: "/v1/books/99/files/epub", body: strings.NewReader("data"), length: 4, wantStatus: 404, wantCode: "not_found", wantMessage: "book not found"},
		{name: "non-numeric book id", caller: admin, path: "/v1/books/abc/files/epub", body: strings.NewReader("data"), length: 4, wantStatus: 404, wantCode: "not_found", wantMessage: "book not found"},
		{name: "zero book id", caller: admin, path: "/v1/books/0/files/epub", body: strings.NewReader("data"), length: 4, wantStatus: 404, wantCode: "not_found", wantMessage: "book not found"},
		{name: "missing Content-Length", caller: admin, path: "/v1/books/12/files/epub", body: strings.NewReader("data"), length: -1, wantStatus: 411, wantCode: "length_required", wantMessage: "Content-Length is required"},
		{name: "empty file", caller: admin, path: "/v1/books/12/files/epub", body: http.NoBody, length: 0, wantStatus: 422, wantCode: "validation_failed", wantMessage: "the file must not be empty"},
		{name: "declared length over the limit", caller: admin, path: "/v1/books/12/files/epub", body: strings.NewReader("data"), length: MaxFileBytes + 1, wantStatus: 413, wantCode: "file_too_large", wantMessage: "the file must be at most 50 MB"},
		{name: "body shorter than declared", caller: admin, path: "/v1/books/12/files/epub", body: strings.NewReader("data"), length: 9, wantStatus: 400, wantCode: "invalid_body", wantMessage: "the request body does not match its Content-Length"},
		{name: "body longer than declared", caller: admin, path: "/v1/books/12/files/epub", body: strings.NewReader("data and more"), length: 4, wantStatus: 400, wantCode: "invalid_body", wantMessage: "the request body does not match its Content-Length"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, storage, svc := newFakes()
			mux, _ := newTestMux(t, svc, withCaller(tt.caller))
			body := &countingReader{r: tt.body}

			wantError(t, putDeclared(mux, tt.path, body, tt.length), tt.wantStatus, tt.wantCode, tt.wantMessage)
			if store.writes != 0 {
				t.Errorf("store writes = %d, want 0", store.writes)
			}
			if tt.wantCode != "invalid_body" && (len(storage.uploads) != 0 || body.n != 0) {
				t.Errorf("storage uploads = %d, body bytes read = %d; want an answer before the body is read", len(storage.uploads), body.n)
			}
		})
	}
}

func TestReadRouteErrors(t *testing.T) {
	_, _, svc := newFakes()
	adminMux, _ := newTestMux(t, svc, withCaller(admin))
	mux, _ := newTestMux(t, svc, withCaller(member))
	wantBody(t, put(adminMux, "/v1/books/12/files/epub", "data"), http.StatusOK,
		`{"id":"1","book_id":"12","format":"epub","size_bytes":4,"uploaded_by":"1","created_at":"2026-11-30T18:01:00Z"}`)

	tests := []struct{ path, message string }{
		{"/v1/books/99/files", "book not found"},
		{"/v1/books/abc/files", "book not found"},
		{"/v1/books/-1/files", "book not found"},
		{"/v1/books/99/files/epub/download", "book not found"},
		{"/v1/books/abc/files/epub/download", "book not found"},
		{"/v1/books/12/files/txt/download", "file format not found"},
		{"/v1/books/12/files/EPUB/download", "file format not found"},
		{"/v1/books/12/files/pdf/download", "file not found"},
	}
	for _, tt := range tests {
		wantError(t, get(mux, tt.path), http.StatusNotFound, "not_found", tt.message)
	}
}

func TestStorageFailuresAre502(t *testing.T) {
	_, storage, svc := newFakes()
	mux, logs := newTestMux(t, svc, withCaller(admin))
	wantBody(t, put(mux, "/v1/books/12/files/epub", "data"), http.StatusOK,
		`{"id":"1","book_id":"12","format":"epub","size_bytes":4,"uploaded_by":"1","created_at":"2026-11-30T18:01:00Z"}`)
	storage.err = errors.New("supabase storage answered status 503: secret-upstream-text")

	responses := map[string]*httptest.ResponseRecorder{
		"upload":   put(mux, "/v1/books/12/files/epub", "data"),
		"download": get(mux, "/v1/books/12/files/epub/download"),
	}
	for name, w := range responses {
		wantError(t, w, http.StatusBadGateway, "storage_unavailable", "file storage is unavailable")
		if strings.Contains(w.Body.String(), "secret-upstream-text") {
			t.Errorf("%s leaked the upstream answer: %s", name, w.Body.String())
		}
	}
	if n := strings.Count(logs.String(), "status 503"); n != 2 {
		t.Errorf("log mentions the upstream status %d times, want once per failed request (2):\n%s", n, logs.String())
	}
}

func TestDownloadLinkIsNotLogged(t *testing.T) {
	_, _, svc := newFakes()
	mux, logs := newTestMux(t, svc, withCaller(admin))
	put(mux, "/v1/books/12/files/epub", "data")
	wantBody(t, get(mux, "/v1/books/12/files/epub/download"), http.StatusOK,
		`{"url":"https://storage.test/signed/books/12.epub?token=t","expires_at":"2026-11-30T18:01:00Z"}`)
	if strings.Contains(logs.String(), "token=") {
		t.Errorf("the signed link was logged:\n%s", logs.String())
	}
}

func TestUnexpectedErrorsAre500(t *testing.T) {
	store, _, svc := newFakes()
	store.err = errors.New("connection refused: secret-host")
	mux, _ := newTestMux(t, svc, withCaller(admin))

	responses := map[string]*httptest.ResponseRecorder{
		"upload":   put(mux, "/v1/books/12/files/epub", "data"),
		"list":     get(mux, "/v1/books/12/files"),
		"download": get(mux, "/v1/books/12/files/epub/download"),
	}
	for name, w := range responses {
		wantError(t, w, http.StatusInternalServerError, "internal", "internal server error")
		if strings.Contains(w.Body.String(), "secret-host") {
			t.Errorf("%s leaked the internal error: %s", name, w.Body.String())
		}
	}
}

func TestSaveFailureAfterUploadIs500(t *testing.T) {
	store, _, svc := newFakes()
	store.saveErr = errors.New("deadlock detected")
	mux, _ := newTestMux(t, svc, withCaller(admin))
	wantError(t, put(mux, "/v1/books/12/files/epub", "data"), http.StatusInternalServerError, "internal", "internal server error")
}

func TestRoutesWithoutIdentityAre500(t *testing.T) {
	_, storage, svc := newFakes()
	mux, _ := newTestMux(t, svc, passThrough)

	responses := []*httptest.ResponseRecorder{
		put(mux, "/v1/books/12/files/epub", "data"),
		get(mux, "/v1/books/12/files"),
		get(mux, "/v1/books/12/files/epub/download"),
	}
	for _, w := range responses {
		wantError(t, w, http.StatusInternalServerError, "internal", "internal server error")
	}
	if len(storage.uploads) != 0 {
		t.Errorf("storage uploads = %d, want 0", len(storage.uploads))
	}
}
