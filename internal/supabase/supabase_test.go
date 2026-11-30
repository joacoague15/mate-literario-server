package supabase

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testKey = "service-key-do-not-leak"

// captured is what the fake Storage server saw of one request.
type captured struct {
	method, path, body string
	header             http.Header
	contentLength      int64
	chunked            bool
}

// newServer answers every request with status and response, and records it.
func newServer(t *testing.T, status int, response string) (*Client, *captured) {
	t.Helper()
	got := &captured{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*got = captured{
			method:        r.Method,
			path:          r.URL.EscapedPath(),
			body:          string(body),
			header:        r.Header.Clone(),
			contentLength: r.ContentLength,
			chunked:       len(r.TransferEncoding) > 0,
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL, testKey, "book files"), got
}

// plainReader hides every interface but io.Reader, as a streamed body would.
type plainReader struct{ r io.Reader }

func (p plainReader) Read(b []byte) (int, error) { return p.r.Read(b) }

func TestUpload(t *testing.T) {
	c, got := newServer(t, http.StatusOK, `{"Key":"book files/books/12.epub"}`)
	content := strings.Repeat("epub bytes ", 1000)

	err := c.Upload(context.Background(), "books/12 a.epub", "application/epub+zip", int64(len(content)), plainReader{strings.NewReader(content)})
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if want := "/storage/v1/object/book%20files/books/12%20a.epub"; got.method != "POST" || got.path != want {
		t.Errorf("request = %s %s, want POST %s", got.method, got.path, want)
	}
	for name, want := range map[string]string{
		"Authorization": "Bearer " + testKey,
		"Apikey":        testKey,
		"Content-Type":  "application/epub+zip",
		"X-Upsert":      "true",
	} {
		if v := got.header.Get(name); v != want {
			t.Errorf("header %s = %q, want %q", name, v, want)
		}
	}
	if got.contentLength != int64(len(content)) || got.chunked {
		t.Errorf("Content-Length = %d (chunked %v), want %d and not chunked", got.contentLength, got.chunked, len(content))
	}
	if got.body != content {
		t.Errorf("uploaded body has %d bytes, want the %d sent", len(got.body), len(content))
	}
}

func TestSignedURL(t *testing.T) {
	c, got := newServer(t, http.StatusOK, `{"signedURL":"/object/sign/book%20files/books/12.epub?token=abc.def"}`)

	link, err := c.SignedURL(context.Background(), "books/12.epub", 60*time.Second, "Cien años & más.epub")
	if err != nil {
		t.Fatalf("SignedURL: %v", err)
	}
	if want := "/storage/v1/object/sign/book%20files/books/12.epub"; got.method != "POST" || got.path != want {
		t.Errorf("request = %s %s, want POST %s", got.method, got.path, want)
	}
	if want := `{"expiresIn":60}`; got.body != want {
		t.Errorf("body = %s, want %s", got.body, want)
	}
	if v := got.header.Get("Authorization"); v != "Bearer "+testKey {
		t.Errorf("Authorization = %q, want the bearer key", v)
	}
	if v := got.header.Get("Content-Type"); v != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", v)
	}
	want := c.storageURL + "/object/sign/book%20files/books/12.epub?token=abc.def&download=Cien+a%C3%B1os+%26+m%C3%A1s.epub"
	if link != want {
		t.Errorf("link =\n%s\nwant\n%s", link, want)
	}
	if strings.Contains(link, testKey) {
		t.Errorf("link contains the service key: %s", link)
	}
}

func TestSignedURLWithoutAPath(t *testing.T) {
	for _, response := range []string{`{}`, `{"signedURL":"https://elsewhere.example/x"}`, `not json`} {
		c, _ := newServer(t, http.StatusOK, response)
		if link, err := c.SignedURL(context.Background(), "books/12.epub", time.Minute, "a.epub"); err == nil {
			t.Errorf("SignedURL with response %s = %q, want an error", response, link)
		}
	}
}

func TestErrorAnswers(t *testing.T) {
	long := strings.Repeat("x", 500)
	tests := []struct {
		name     string
		status   int
		response string
		wantBody string
	}{
		{name: "bad request", status: 400, response: `{"error":"Bucket not found"}`, wantBody: `{"error":"Bucket not found"}`},
		{name: "server error with a long body", status: 500, response: long, wantBody: long[:200]},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newServer(t, tt.status, tt.response)
			ctx := context.Background()

			errs := map[string]error{"Upload": c.Upload(ctx, "books/1.pdf", "application/pdf", 3, strings.NewReader("pdf"))}
			_, errs["SignedURL"] = c.SignedURL(ctx, "books/1.pdf", time.Minute, "a.pdf")

			for call, err := range errs {
				var serr *StatusError
				if !errors.As(err, &serr) {
					t.Fatalf("%s error = %v, want a *StatusError", call, err)
				}
				if serr.Status != tt.status || serr.Body != tt.wantBody {
					t.Errorf("%s error = status %d, body %d bytes; want status %d and the first %d bytes", call, serr.Status, len(serr.Body), tt.status, len(tt.wantBody))
				}
				if strings.Contains(err.Error(), testKey) {
					t.Errorf("%s error leaks the service key: %v", call, err)
				}
			}
		})
	}
}

func TestUnreachableServer(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	c := New(srv.URL, testKey, "books")
	srv.Close()

	err := c.Upload(context.Background(), "books/1.pdf", "application/pdf", 3, strings.NewReader("pdf"))
	if err == nil {
		t.Fatal("Upload to a closed server succeeded, want an error")
	}
	if strings.Contains(err.Error(), testKey) {
		t.Errorf("error leaks the service key: %v", err)
	}
}
