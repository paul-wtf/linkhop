package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUnknownAPIPathIsJSON404(t *testing.T) {
	env := newTestServer(t)
	for _, path := range []string{"/api", "/api/", "/api/v1/nope", "/api/v2/convert", "/api/v1/c/abc/def"} {
		rec := env.get(path)
		assertError(t, rec, http.StatusNotFound, "not_found", "Not Found")
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
			t.Errorf("%s: Content-Type = %q", path, ct)
		}
		if rec.Header().Get("X-RateLimit-Limit") != "" {
			t.Errorf("%s went through the rate limiter", path)
		}
	}
}

func TestWrongMethodOnAPIPathIsJSON405(t *testing.T) {
	env := newTestServer(t)
	tests := []struct{ method, path, allow string }{
		{http.MethodPost, "/api/v1/health", "GET"},
		{http.MethodDelete, "/api/v1/convert", "GET"},
		{http.MethodPut, "/api/v1/c/abc", "GET"},
		{http.MethodGet, "/api/v1/convert/batch", "POST"},
		{http.MethodGet, "/api/v1/discord/interactions", "POST"},
	}
	for _, tc := range tests {
		rec := env.do(httptest.NewRequest(tc.method, tc.path, nil))
		assertError(t, rec, http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed")
		if got := rec.Header().Get("Allow"); got != tc.allow {
			t.Errorf("%s %s: Allow = %q, want %q", tc.method, tc.path, got, tc.allow)
		}
	}
}

func TestSpecificAPIRoutesKeepPrecedenceOverTheFallback(t *testing.T) {
	env := newTestServer(t)
	if rec := env.get("/api/v1/health"); rec.Code != http.StatusOK {
		t.Errorf("health: status = %d, body = %s", rec.Code, rec.Body)
	}
	assertError(t, env.get("/api/v1/c/notthere"), http.StatusNotFound, "share_not_found", "short id not found: notthere")
	rec := env.do(httptest.NewRequest(http.MethodHead, "/api/v1/health", nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" {
		t.Errorf("HEAD health: status = %d, Allow = %q", rec.Code, rec.Header().Get("Allow"))
	}
}

func TestPathsOutsideAPIKeepThePlainMuxAnswers(t *testing.T) {
	env := newTestServer(t)
	for _, path := range []string{"/nope", "/apix/v1/health"} {
		rec := env.get(path)
		if rec.Code != http.StatusNotFound || strings.TrimSpace(rec.Body.String()) != "404 page not found" {
			t.Errorf("%s: status = %d, body = %q", path, rec.Code, rec.Body)
		}
	}
	rec := env.do(httptest.NewRequest(http.MethodPost, "/c/abc", nil))
	if rec.Code != http.StatusMethodNotAllowed || strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		t.Errorf("POST /c/abc: status = %d, Content-Type = %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}
