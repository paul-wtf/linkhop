package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const spotifyTrackURL = "https://open.spotify.com/track/sp1"

func newRedirectServer(t *testing.T, mutate ...func(*Deps)) *testEnv {
	t.Helper()
	tidal, spotify, deezer := convertStubs()
	tidal.search = hitting(models.SearchHit{
		Service: "tidal", ID: "1", URL: nightcallURL, Confidence: 0, Match: models.MatchMetadata,
	})
	return newTestServer(t, append([]func(*Deps){withAdapters(tidal, spotify, deezer)}, mutate...)...)
}

func (e *testEnv) shares() *memShares {
	return e.srv.Shares.(*memShares)
}

func redirectPath(prefix string, params ...string) string {
	q := url.Values{}
	for i := 0; i+1 < len(params); i += 2 {
		q.Set(params[i], params[i+1])
	}
	return prefix + "?" + q.Encode()
}

func assertRedirect(t *testing.T, rec *httptest.ResponseRecorder, location string) {
	t.Helper()
	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302, body = %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Location"); got != location {
		t.Errorf("Location = %q, want %q", got, location)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", rec.Body)
	}
}

func TestGoRedirectsDirectlyToTargetWithoutCreatingShare(t *testing.T) {
	env := newRedirectServer(t)
	assertRedirect(t, env.get(redirectPath("/go/spotify", "url", nightcallURL)), spotifyTrackURL)
	if n := len(env.shares().rows); n != 0 {
		t.Errorf("%d shares created, want none", n)
	}
}

func TestGoRedirectsToSourceWhenServiceMatchesSource(t *testing.T) {
	env := newRedirectServer(t)
	assertRedirect(t, env.get(redirectPath("/go/tidal", "url", nightcallURL)), nightcallURL)
}

func TestGoRedirectsToTheAdapterURLNotTheInput(t *testing.T) {
	env := newRedirectServer(t)
	input := nightcallURL + "?utm_source=https://evil.example/"
	assertRedirect(t, env.get(redirectPath("/go/tidal", "url", input)), nightcallURL)
}

func TestGoFallsBackToSharePageWhenTargetNotFound(t *testing.T) {
	env := newRedirectServer(t)
	rec := env.get(redirectPath("/go/deezer", "url", nightcallURL))
	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	id, ok := strings.CutPrefix(rec.Header().Get("Location"), "/c/")
	if !ok || id == "" {
		t.Fatalf("Location = %q, want /c/<id>", rec.Header().Get("Location"))
	}
	if resp := mustOK(t, env.get("/api/v1/c/"+id)); resp.Source.Title != "Nightcall" {
		t.Errorf("share source title = %q", resp.Source.Title)
	}
	if n := len(env.shares().rows); n != 1 {
		t.Errorf("%d shares, want 1", n)
	}
}

func TestGoSharePageFallbackDoesNotCountAnOpen(t *testing.T) {
	env := newRedirectServer(t)
	rec := env.get(redirectPath("/go/deezer", "url", nightcallURL))
	id := strings.TrimPrefix(rec.Header().Get("Location"), "/c/")
	if got := env.shares().rows[id].AccessCount; got != 0 {
		t.Errorf("access count = %d, want 0", got)
	}
}

func TestGoSupportsMetadataMatching(t *testing.T) {
	env := newRedirectServer(t)
	rec := env.get(redirectPath("/go/spotify", "type", "track", "artist", "Kavinsky", "title", "Nightcall"))
	assertRedirect(t, rec, spotifyTrackURL)
}

func TestGoPrefersURLOverMetadataAndIgnoresAnEmptyURL(t *testing.T) {
	env := newRedirectServer(t)
	assertRedirect(t, env.get(redirectPath("/go/spotify", "url", nightcallURL, "title", "Nothing")), spotifyTrackURL)
	assertRedirect(t, env.get(redirectPath("/go/spotify", "url", "", "artist", "Kavinsky", "title", "Nightcall")), spotifyTrackURL)
	assertError(t, env.get(redirectPath("/go/spotify", "url", "")), http.StatusBadRequest, "invalid_query", "url or title/artist is required")
}

func TestGoRejectsUnknownServiceAndEmptyQuery(t *testing.T) {
	env := newRedirectServer(t)
	assertError(t, env.get(redirectPath("/go/unknown", "url", nightcallURL)),
		http.StatusNotFound, "unknown_service", "unknown service: unknown")
	assertError(t, env.get("/go/spotify"),
		http.StatusBadRequest, "invalid_query", "url or title/artist is required")
}

func TestGoAcceptsKnownServiceWithoutAdapter(t *testing.T) {
	env := newRedirectServer(t)
	rec := env.get(redirectPath("/go/qobuz", "url", nightcallURL))
	if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "/c/") {
		t.Errorf("status = %d, Location = %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestGoValidatesQueryParameters(t *testing.T) {
	env := newRedirectServer(t)
	for name, path := range map[string]string{
		"type":         redirectPath("/go/spotify", "url", nightcallURL, "type", "playlist"),
		"empty title":  redirectPath("/go/spotify", "title", ""),
		"empty artist": redirectPath("/go/spotify", "artist", ""),
		"long title":   redirectPath("/go/spotify", "title", strings.Repeat("a", 201)),
		"long album":   redirectPath("/go/spotify", "title", "a", "album", strings.Repeat("a", 201)),
	} {
		t.Run(name, func(t *testing.T) {
			rec := env.get(path)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Errorf("status = %d, want 422, body = %s", rec.Code, rec.Body)
			}
		})
	}
}

func TestGoSurfacesUnsupportedURLs(t *testing.T) {
	env := newRedirectServer(t)
	rec := env.get(redirectPath("/go/spotify", "url", "https://evil.example/track/1"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Location") != "" {
		t.Errorf("Location = %q on an error", rec.Header().Get("Location"))
	}
}

func TestShareServiceRedirectsAndCountsOpens(t *testing.T) {
	env := newRedirectServer(t)
	id := shareSource(t, env)

	assertRedirect(t, env.get("/c/"+id+"/spotify"), spotifyTrackURL)
	assertRedirect(t, env.get("/c/"+id+"/tidal"), nightcallURL)

	resp := mustOK(t, env.get("/api/v1/c/"+id))
	if resp.Opens == nil || *resp.Opens != 3 {
		t.Errorf("opens = %v, want 3", resp.Opens)
	}
}

func TestShareServiceFallsBackToSharePageWhenTargetNotFound(t *testing.T) {
	env := newRedirectServer(t)
	id := shareSource(t, env)
	assertRedirect(t, env.get("/c/"+id+"/deezer"), "/c/"+id)
}

func TestShareServiceAnswers404ForUnknownShareOrService(t *testing.T) {
	env := newRedirectServer(t)
	assertError(t, env.get("/c/missing/spotify"), http.StatusNotFound, "share_not_found", "short id not found: missing")
	assertError(t, env.get("/c/missing/bogus"), http.StatusNotFound, "unknown_service", "unknown service: bogus")
}

func TestShareServiceRejectsAnUnknownServiceWithoutCountingAnOpen(t *testing.T) {
	env := newRedirectServer(t)
	id := shareSource(t, env)
	assertError(t, env.get("/c/"+id+"/bogus"), http.StatusNotFound, "unknown_service", "unknown service: bogus")
	if got := env.shares().rows[id].AccessCount; got != 0 {
		t.Errorf("access count = %d, want 0", got)
	}
}

func TestMatchRedirectJumpsToTheShareCard(t *testing.T) {
	env := newRedirectServer(t)
	rec := env.get(redirectPath("/match", "type", "track", "artist", "Kavinsky", "title", "Nightcall"))
	id := shareSource(t, env)
	assertRedirect(t, rec, "/c/"+id)
	if n := len(env.shares().rows); n != 1 {
		t.Errorf("%d shares, want 1", n)
	}
}

func TestMatchRedirectFallsBackToSearchWhenNothingMatches(t *testing.T) {
	env := newRedirectServer(t)
	rec := env.get(redirectPath("/match", "type", "track", "artist", "Nobody", "title", "Nonexistent Track"))
	assertRedirect(t, rec, "/?q=Nobody+Nonexistent+Track")
}

func TestMatchFallbackQueryIsEncodedLikePythonUrlencode(t *testing.T) {
	env := newRedirectServer(t)
	rec := env.get(redirectPath("/match", "artist", "  Beyoncé & Jay-Z ", "title", "Nonexistent*~ (x)"))
	assertRedirect(t, rec, "/?q=Beyonc%C3%A9+%26+Jay-Z+Nonexistent%2A~+%28x%29")
}

func TestMatchFallbackNeverLeavesTheOrigin(t *testing.T) {
	env := newRedirectServer(t)
	rec := env.get(redirectPath("/match", "artist", "https://evil.example/", "title", "//evil.example"))
	loc := rec.Header().Get("Location")
	parsed, err := url.Parse(loc)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusFound || parsed.Scheme != "" || parsed.Host != "" || !strings.HasPrefix(loc, "/?q=") {
		t.Errorf("status = %d, Location = %q", rec.Code, loc)
	}
}

func TestMatchRedirectPassesOtherErrorsThrough(t *testing.T) {
	env := newRedirectServer(t)
	assertError(t, env.get("/match"), http.StatusBadRequest, "invalid_query", "title is required for track and album matches")
	assertError(t, env.get(redirectPath("/match", "type", "playlist", "title", "x")), http.StatusUnprocessableEntity, "invalid_request", "")
}

func TestMatchRedirectToArtistUsesTheArtistName(t *testing.T) {
	env := newRedirectServer(t)
	rec := env.get(redirectPath("/match", "type", "artist", "artist", "Nobody At All"))
	assertRedirect(t, rec, "/?q=Nobody+At+All")
}

func TestRedirectLocationIsPercentEncodedLikeStarlette(t *testing.T) {
	env := newRedirectServer(t, func(d *Deps) {
		spotify := newFakeAdapter("spotify")
		spotify.search = hitting(models.SearchHit{
			Service: "spotify", ID: "sp1", Match: models.MatchISRC, Confidence: 1,
			URL: "https://open.spotify.com/a b/é?q=ü&r=1#f\r\nX-Injected: 1",
		})
		tidal, _, _ := convertStubs()
		withAdapters(tidal, spotify)(d)
	})
	rec := env.get(redirectPath("/go/spotify", "url", nightcallURL))
	assertRedirect(t, rec, "https://open.spotify.com/a%20b/%C3%A9?q=%C3%BC&r=1#f%0D%0AX-Injected:%201")
	if rec.Header().Get("X-Injected") != "" {
		t.Error("a header was injected through Location")
	}
}

func TestRedirectRoutesAreRateLimited(t *testing.T) {
	for _, path := range []string{
		redirectPath("/go/spotify", "url", nightcallURL),
		"/c/missing/spotify",
		redirectPath("/match", "title", "Nightcall"),
	} {
		t.Run(path, func(t *testing.T) {
			env := newRedirectServer(t, func(d *Deps) { d.Settings.RateAnonymousPerMinute = 1 })
			if rec := env.get(path); rec.Header().Get("X-RateLimit-Limit") != "1" {
				t.Fatalf("X-RateLimit-Limit = %q", rec.Header().Get("X-RateLimit-Limit"))
			}
			assertError(t, env.get(path), http.StatusTooManyRequests, "rate_limited", "rate limit exceeded")
		})
	}
}

func TestRedirectRoutesAreNotInTheOpenAPIDocument(t *testing.T) {
	raw, err := Spec("test")
	if err != nil {
		t.Fatal(err)
	}
	spec := string(raw)
	for _, path := range []string{`"/go/`, `"/c/{short_id}/{service}"`, `"/match"`} {
		if strings.Contains(spec, path) {
			t.Errorf("spec contains %s", path)
		}
	}
}
