package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/paul-wtf/linkhop/backend-go/internal/db"
)

const replacement = string(utf8.RuneError)

type recordingShares struct {
	ShareStore
	mu  sync.Mutex
	ids []string
}

func (r *recordingShares) record(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ids = append(r.ids, id)
}

func (r *recordingShares) seen() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.ids...)
}

func (r *recordingShares) LookupConversion(ctx context.Context, shortID string) (db.Conversion, error) {
	r.record(shortID)
	return r.ShareStore.LookupConversion(ctx, shortID)
}

func (r *recordingShares) PeekConversion(ctx context.Context, shortID string) (db.Conversion, error) {
	r.record(shortID)
	return r.ShareStore.PeekConversion(ctx, shortID)
}

func TestInvalidUTF8InQueryIsReplacedInErrorMessages(t *testing.T) {
	env := newConvertServer(t)
	for _, path := range []string{
		"/api/v1/convert?url=https://%FF.example/x",
		"/api/v1/convert/stream?url=https://%FF.example/x",
		"/go/spotify?url=https://%FF.example/x",
	} {
		t.Run(path, func(t *testing.T) {
			rec := env.get(path)
			assertError(t, rec, http.StatusBadRequest, "unsupported_service", "no matching service for host: "+replacement+".example")
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q", ct)
			}
		})
	}
}

type invalidPathCase struct {
	path    string
	status  int
	code    string
	message string
}

var invalidPathCases = []invalidPathCase{
	{"/api/v1/c/%FF", http.StatusNotFound, "share_not_found", "short id not found: " + replacement},
	{"/c/%FF/og.png", http.StatusNotFound, "share_not_found", "short id not found: " + replacement},
	{"/c/%FF/spotify", http.StatusNotFound, "share_not_found", "short id not found: " + replacement},
	{"/c/%FF", http.StatusNotFound, "", ""},
	{"/api/v1/oembed?url=http://example.com/c/%FF", http.StatusBadRequest, "invalid_url", "expected a /c/<id> share URL"},
}

func checkInvalidPath(t *testing.T, rec *httptest.ResponseRecorder, c invalidPathCase) {
	t.Helper()
	if c.code == "" {
		if rec.Code != c.status {
			t.Fatalf("status = %d, want %d, body = %s", rec.Code, c.status, rec.Body)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("Content-Type = %q, want the HTML shell", ct)
		}
		return
	}
	assertError(t, rec, c.status, c.code, c.message)
}

func TestInvalidUTF8InPathReachesTheShareStoreReplaced(t *testing.T) {
	for _, c := range invalidPathCases {
		t.Run(c.path, func(t *testing.T) {
			shares := &recordingShares{ShareStore: newMemShares()}
			env := newConvertServer(t, func(d *Deps) { d.Shares = shares })
			checkInvalidPath(t, env.get(c.path), c)
			for _, id := range shares.seen() {
				if id != replacement {
					t.Errorf("share store got %q, want U+FFFD", id)
				}
			}
			if c.code != "invalid_url" && len(shares.seen()) == 0 {
				t.Error("share store was not asked")
			}
		})
	}
}

func TestInvalidUTF8InPathAgainstPostgres(t *testing.T) {
	queries := postgresShares(t)
	env := newConvertServer(t, func(d *Deps) { d.Shares = queries })
	for _, c := range invalidPathCases {
		t.Run(c.path, func(t *testing.T) {
			checkInvalidPath(t, env.get(c.path), c)
		})
	}
	if logs := env.logs.String(); strings.Contains(logs, `"level":"ERROR"`) {
		t.Errorf("logged at ERROR:\n%s", logs)
	}
}

func TestWriteJSONAnswers500WhenTheBodyCannotBeEncoded(t *testing.T) {
	rec := httptest.NewRecorder()
	if err := writeJSON(rec, http.StatusOK, map[string]any{"c": make(chan int)}); err == nil {
		t.Error("writeJSON returned no error")
	}
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	if want := `{"error":{"code":"server_error","message":"internal server error"}}`; rec.Body.String() != want {
		t.Errorf("body = %s, want %s", rec.Body, want)
	}
}
