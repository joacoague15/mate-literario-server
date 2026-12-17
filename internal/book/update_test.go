package book

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

// updateStore returns a fake store holding book 1 (Rayuela, Cortázar), with a
// cover, and book 2 (Bestiario, Cortázar).
func updateStore(t *testing.T) *fakeStore {
	t.Helper()
	store := storeWithBook(t)
	if _, _, err := NewService(store).Create(context.Background(), 7, "Bestiario", "Cortázar"); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	cover := testCover
	if _, err := store.SetCover(context.Background(), 1, &cover); err != nil {
		t.Fatalf("SetCover() error = %v", err)
	}
	store.calls = 0
	return store
}

func strPtr(s string) *string { return &s }

func TestServiceUpdate(t *testing.T) {
	boom := errors.New("boom")
	admin := account.Identity{UserID: 2, IsAdmin: true}
	tests := []struct {
		name          string
		caller        account.Identity
		id            int64
		title, author *string
		storeErr      error
		want          [2]string // title and author of book 1 afterwards
		wantErr       error
		wantMessage   string // of the ValidationError
		wantCalls     int
	}{
		{name: "title only", caller: admin, id: 1, title: strPtr(" Final del juego "), want: [2]string{"Final del juego", "Cortázar"}, wantCalls: 1},
		{name: "author only", caller: admin, id: 1, author: strPtr(" Julio Cortázar "), want: [2]string{"Rayuela", "Julio Cortázar"}, wantCalls: 1},
		{name: "both", caller: admin, id: 1, title: strPtr("Ficciones"), author: strPtr("Borges"), want: [2]string{"Ficciones", "Borges"}, wantCalls: 1},
		{name: "own title in capitals", caller: admin, id: 1, title: strPtr("RAYUELA"), want: [2]string{"RAYUELA", "Cortázar"}, wantCalls: 1},
		{name: "title completes another book's pair", caller: admin, id: 1, title: strPtr(" BESTIARIO "), wantErr: ErrDuplicate, wantCalls: 1},
		{name: "unknown id", caller: admin, id: 99, title: strPtr("X"), wantErr: ErrNotFound, wantCalls: 1},
		{name: "store failure", caller: admin, id: 1, title: strPtr("X"), storeErr: boom, wantErr: boom, wantCalls: 1},
		{name: "not an admin", caller: account.Identity{UserID: 9}, id: 1, title: strPtr("X"), wantErr: ErrForbidden},
		{name: "neither field", caller: admin, id: 1, wantMessage: "send title, author, or both"},
		{name: "blank title", caller: admin, id: 1, title: strPtr("  "), wantMessage: "title must be 1 to 200 characters"},
		{name: "long author", caller: admin, id: 1, title: strPtr("X"), author: strPtr(strings.Repeat("ñ", maxFieldRunes+1)), wantMessage: "author must be 1 to 200 characters"},
		{name: "NUL in author", caller: admin, id: 1, author: strPtr("a\x00b"), wantMessage: "author must not contain NUL characters"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := updateStore(t)
			store.err = tt.storeErr
			want := tt.want
			if want == ([2]string{}) {
				want = [2]string{"Rayuela", "Cortázar"}
			}

			got, err := NewService(store).Update(context.Background(), tt.caller, tt.id, tt.title, tt.author)

			var verr *ValidationError
			switch {
			case tt.wantMessage != "":
				if !errors.As(err, &verr) || verr.Message != tt.wantMessage {
					t.Errorf("Update() error = %v, want validation error %q", err, tt.wantMessage)
				}
			case !errors.Is(err, tt.wantErr):
				t.Errorf("Update() error = %v, want %v", err, tt.wantErr)
			}
			if err == nil && (got.Title != want[0] || got.Author != want[1]) {
				t.Errorf("Update() = %q by %q, want %q by %q", got.Title, got.Author, want[0], want[1])
			}
			if b := store.byID[1]; b.Title != want[0] || b.Author != want[1] {
				t.Errorf("stored book = %q by %q, want %q by %q", b.Title, b.Author, want[0], want[1])
			}
			if store.calls != tt.wantCalls {
				t.Errorf("store called %d times, want %d", store.calls, tt.wantCalls)
			}
		})
	}
}

func TestUpdateRoute(t *testing.T) {
	const (
		notFound  = `"code":"not_found","message":"book not found"`
		forbidden = `"code":"forbidden","message":"admin access required"`
		invalid   = `"code":"invalid_json"`
	)
	tests := []struct {
		name       string
		member     bool // call as a member instead of an admin
		id         string
		body       string
		storeErr   error
		wantStatus int
		wantBody   string
	}{
		{name: "title only", id: "1", body: `{"title":" Final del juego "}`, wantStatus: http.StatusOK, wantBody: `{"id":"1","title":"Final del juego","author":"Cortázar","cover_url":"` + testCover + `","created_by":"7","created_at":"2026-11-26T18:00:00Z"}`},
		{name: "null counts as not sent", id: "1", body: `{"title":null,"author":"Julio Cortázar"}`, wantStatus: http.StatusOK, wantBody: `"title":"Rayuela","author":"Julio Cortázar"`},
		{name: "both", id: "1", body: `{"title":"Ficciones","author":"Borges"}`, wantStatus: http.StatusOK, wantBody: `"title":"Ficciones","author":"Borges"`},
		{name: "own title in capitals", id: "1", body: `{"title":"RAYUELA"}`, wantStatus: http.StatusOK, wantBody: `"title":"RAYUELA"`},
		{name: "already equal", id: "1", body: `{"title":"Rayuela"}`, wantStatus: http.StatusOK, wantBody: `"title":"Rayuela"`},
		{name: "another book's pair", id: "1", body: `{"title":"bestiario"}`, wantStatus: http.StatusConflict, wantBody: `"code":"book_already_exists","message":"another book already has this title and author"`},
		{name: "not an admin", member: true, id: "1", body: `{"title":"X"}`, wantStatus: http.StatusForbidden, wantBody: forbidden},
		{name: "not an admin, bad id and body", member: true, id: "abc", body: `not json`, wantStatus: http.StatusForbidden, wantBody: forbidden},
		{name: "unknown id", id: "99", body: `{"title":"X"}`, wantStatus: http.StatusNotFound, wantBody: notFound},
		{name: "id zero, bad body", id: "0", body: `not json`, wantStatus: http.StatusNotFound, wantBody: notFound},
		{name: "id not a number", id: "abc", body: `{"title":"X"}`, wantStatus: http.StatusNotFound, wantBody: notFound},
		{name: "id overflow", id: "99999999999999999999", body: `{"title":"X"}`, wantStatus: http.StatusNotFound, wantBody: notFound},
		{name: "not JSON", id: "1", body: `title=X`, wantStatus: http.StatusBadRequest, wantBody: invalid},
		{name: "empty body", id: "1", body: "", wantStatus: http.StatusBadRequest, wantBody: invalid},
		{name: "cover_url", id: "1", body: `{"title":"X","cover_url":null}`, wantStatus: http.StatusBadRequest, wantBody: invalid},
		{name: "wrong type", id: "1", body: `{"title":12}`, wantStatus: http.StatusBadRequest, wantBody: invalid},
		{name: "neither field", id: "1", body: `{}`, wantStatus: http.StatusUnprocessableEntity, wantBody: `"code":"validation_failed","message":"send title, author, or both"`},
		{name: "neither field, unknown id", id: "99", body: `{"title":null}`, wantStatus: http.StatusUnprocessableEntity, wantBody: `"message":"send title, author, or both"`},
		{name: "blank author", id: "1", body: `{"title":"X","author":" "}`, wantStatus: http.StatusUnprocessableEntity, wantBody: `"message":"author must be 1 to 200 characters"`},
		{name: "unexpected store error", id: "1", body: `{"title":"X"}`, storeErr: errors.New("connection reset"), wantStatus: http.StatusInternalServerError, wantBody: `"code":"internal","message":"internal server error"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := updateStore(t)
			store.err = tt.storeErr
			before := store.byID[1]
			auth := withAdmin(2)
			if tt.member {
				auth = withCaller(9)
			}

			w := serve(newTestMux(t, store, auth), http.MethodPut, "/v1/books/"+tt.id, tt.body)

			if w.Code != tt.wantStatus || !strings.Contains(w.Body.String(), tt.wantBody) {
				t.Errorf("got %d %s, want %d with %s", w.Code, w.Body.String(), tt.wantStatus, tt.wantBody)
			}
			if tt.wantStatus != http.StatusOK && store.byID[1] != before {
				t.Errorf("book changed by a refused edit: %+v", store.byID[1])
			}
		})
	}
}

func TestUpdateRouteWithoutIdentity(t *testing.T) {
	store := updateStore(t)
	w := serve(newTestMux(t, store, passThrough), http.MethodPut, "/v1/books/1", `{"title":"X"}`)
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), `"code":"internal"`) {
		t.Errorf("got %d %s, want 500 internal", w.Code, w.Body.String())
	}
	if store.calls != 0 {
		t.Errorf("store called %d times without an identity", store.calls)
	}
}
