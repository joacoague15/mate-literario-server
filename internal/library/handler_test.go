package library

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

// withCaller stands in for account.RequireAuth: it injects a fixed caller.
func withCaller(userID int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := account.WithIdentity(r.Context(), account.Identity{SessionID: 1, UserID: userID})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// passThrough is a broken auth middleware that sets no identity.
func passThrough(next http.Handler) http.Handler { return next }

// denyAll stands in for account.RequireAuth rejecting a request.
func denyAll(http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
}

func newTestMux(t *testing.T, store *fakeStore, auth func(http.Handler) http.Handler) *http.ServeMux {
	t.Helper()
	h := NewHandler(NewService(store), slog.New(slog.NewTextHandler(io.Discard, nil)), auth)
	mux := http.NewServeMux()
	h.Register(mux)
	return mux
}

func get(mux *http.ServeMux, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	return w
}

func TestListRouteBody(t *testing.T) {
	pitch := "Read it in any order."
	startsOn := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	pickedBy := int64(1)
	// A non-UTC zone checks that picked_at is written in UTC.
	pickedAt := time.Date(2026, 11, 27, 15, 0, 0, 0, time.FixedZone("ART", -3*60*60))
	// A non-UTC zone checks that timestamps are written in UTC.
	bookTime := time.Date(2026, 11, 26, 15, 0, 0, 0, time.FixedZone("ART", -3*60*60))
	// The first book has a cover and the second has none.
	cover := "https://covers.example.com/rayuela.jpg"
	store := &fakeStore{entries: []Entry{
		{
			Book: Book{ID: 12, Title: "Rayuela", Author: "Julio Cortázar", CreatedBy: 3, CreatedAt: bookTime, CoverURL: &cover},
			Proposal: Proposal{
				ID: 5, ProposedBy: 3, ProposedByName: "Ana", Status: StatusCurrentlyReading, CreatedAt: time.Date(2026, 11, 26, 19, 0, 0, 0, time.UTC), VoteCount: 4, Voted: true,
				PickedBy: &pickedBy, PickedAt: &pickedAt, StartsOn: &startsOn,
			},
		},
		{
			Book:     Book{ID: 8, Title: "Ficciones", Author: "Borges", CreatedBy: 4, CreatedAt: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)},
			Proposal: Proposal{ID: 4, ProposedBy: 4, ProposedByName: "Beto", Status: StatusReadingProposal, Pitch: &pitch, CreatedAt: time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC)},
		},
	}}
	mux := newTestMux(t, store, withCaller(7))

	w := get(mux, "/v1/library?status=currently_reading")

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}
	want := `{"entries":[` +
		`{"book":{"id":"12","title":"Rayuela","author":"Julio Cortázar","cover_url":"https://covers.example.com/rayuela.jpg","created_by":"3","created_at":"2026-11-26T18:00:00Z"},` +
		`"proposal":{"id":"5","book_id":"12","proposed_by":"3","proposed_by_display_name":"Ana","status":"currently_reading","pitch":null,"created_at":"2026-11-26T19:00:00Z","vote_count":4,"voted":true,` +
		`"picked_by":"1","picked_at":"2026-11-27T18:00:00Z","starts_on":"2026-12-01","ends_on":null}},` +
		`{"book":{"id":"8","title":"Ficciones","author":"Borges","cover_url":null,"created_by":"4","created_at":"2026-11-20T10:00:00Z"},` +
		`"proposal":{"id":"4","book_id":"8","proposed_by":"4","proposed_by_display_name":"Beto","status":"reading_proposal","pitch":"Read it in any order.","created_at":"2026-11-21T10:00:00Z","vote_count":0,"voted":false,` +
		`"picked_by":null,"picked_at":null,"starts_on":null,"ends_on":null}}` +
		`],"next_cursor":null}`
	if got := strings.TrimSpace(w.Body.String()); got != want {
		t.Errorf("body =\n%s\nwant\n%s", got, want)
	}
	if store.callerID != 7 {
		t.Errorf("store caller = %d, want the session's user 7", store.callerID)
	}
}

func TestListRouteEmpty(t *testing.T) {
	mux := newTestMux(t, &fakeStore{}, withCaller(7))

	w := get(mux, "/v1/library?status=already_read")

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if got, want := strings.TrimSpace(w.Body.String()), `{"entries":[],"next_cursor":null}`; got != want {
		t.Errorf("body = %s, want %s", got, want)
	}
}

func TestListRouteNextCursor(t *testing.T) {
	store := &fakeStore{entries: entriesDesc(3)}
	mux := newTestMux(t, store, withCaller(7))

	w := get(mux, "/v1/library?status=reading_proposal&limit=2")

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"next_cursor":"2"`) {
		t.Errorf("body = %s, want next_cursor \"2\"", w.Body.String())
	}

	get(mux, "/v1/library?status=reading_proposal&limit=2&cursor=2")
	if store.beforeID != 2 {
		t.Errorf("store beforeID = %d, want the cursor 2", store.beforeID)
	}
}

func TestListRouteValidation(t *testing.T) {
	tests := []struct {
		name        string
		query       string
		wantMessage string
	}{
		{name: "missing status", query: "", wantMessage: "status must be one of reading_proposal, currently_reading, already_read"},
		{name: "unknown status", query: "?status=finished", wantMessage: "status must be one of reading_proposal, currently_reading, already_read"},
		{name: "bad limit", query: "?status=already_read&limit=101", wantMessage: "limit must be an integer from 1 to 100"},
		{name: "bad cursor", query: "?status=already_read&cursor=abc", wantMessage: "cursor is not a value returned as next_cursor"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{}
			mux := newTestMux(t, store, withCaller(7))

			w := get(mux, "/v1/library"+tt.query)

			if w.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422; body = %s", w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), `"code":"validation_failed","message":"`+tt.wantMessage+`"`) {
				t.Errorf("body = %s, want validation_failed with message %q", w.Body.String(), tt.wantMessage)
			}
			if store.calls != 0 {
				t.Errorf("store called %d times for invalid input", store.calls)
			}
		})
	}
}

func TestListRouteStoreError(t *testing.T) {
	store := &fakeStore{err: context.DeadlineExceeded}
	mux := newTestMux(t, store, withCaller(7))

	w := get(mux, "/v1/library?status=already_read")

	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), `"code":"internal","message":"internal server error"`) {
		t.Errorf("response = %d %s, want 500 internal", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "deadline") {
		t.Errorf("body = %s, want no error detail", w.Body.String())
	}
}

func TestListRouteRequiresAuth(t *testing.T) {
	t.Run("rejected by the auth middleware", func(t *testing.T) {
		store := &fakeStore{}
		mux := newTestMux(t, store, denyAll)

		w := get(mux, "/v1/library?status=already_read")

		if w.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want the middleware's 401", w.Code)
		}
		if store.calls != 0 {
			t.Errorf("store called %d times for a rejected request", store.calls)
		}
	})

	t.Run("no identity in the context", func(t *testing.T) {
		store := &fakeStore{}
		mux := newTestMux(t, store, passThrough)

		w := get(mux, "/v1/library?status=already_read")

		if w.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want 500", w.Code)
		}
		if store.calls != 0 {
			t.Errorf("store called %d times without an identity", store.calls)
		}
	})
}
