package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

type searchingAdapter struct {
	*fakeAdapter

	mu      sync.Mutex
	queries []string
	text    func(ctx context.Context, query string) ([]models.ResolvedContent, error)
}

var _ adapters.TextSearcher = (*searchingAdapter)(nil)

func newSearching(id string) *searchingAdapter {
	return &searchingAdapter{fakeAdapter: newFakeAdapter(id)}
}

func (a *searchingAdapter) TextSearch(ctx context.Context, query string) ([]models.ResolvedContent, error) {
	a.mu.Lock()
	a.queries = append(a.queries, query)
	a.mu.Unlock()
	if a.text != nil {
		return a.text(ctx, query)
	}
	return []models.ResolvedContent{{
		Service: a.id, ContentType: models.ContentTypeTrack, ID: "1",
		URL: "https://" + a.id + "/track/1", Title: "Nightcall",
		Artists: []string{"Kavinsky"}, Album: new("OutRun"), Artwork: "https://covers/a.jpg",
	}}, nil
}

func (a *searchingAdapter) seen() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.queries...)
}

func searchPath(q string) string {
	return "/api/v1/search?" + url.Values{"q": {q}}.Encode()
}

const deezerNightcallResults = `{"results":[{"service":"deezer","type":"track","url":"https://deezer/track/1","title":"Nightcall","artists":["Kavinsky"],"album":"OutRun","artwork":"https://covers/a.jpg"}]}`

func TestSearchAsksDeezerFirst(t *testing.T) {
	deezer, apple := newSearching("deezer"), newSearching("apple_music")
	env := newTestServer(t, withAdapters(apple, deezer))
	rec := env.get(searchPath("  kavinsky \t nightcall "))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if got := rec.Body.String(); got != deezerNightcallResults {
		t.Errorf("body = %s, want %s", got, deezerNightcallResults)
	}
	if got := deezer.seen(); len(got) != 1 || got[0] != "kavinsky nightcall" {
		t.Errorf("deezer queries = %q", got)
	}
	if got := apple.seen(); len(got) != 0 {
		t.Errorf("apple_music queries = %q, want none", got)
	}
	if rec.Header().Get("X-RateLimit-Limit") == "" {
		t.Error("search skipped the rate limiter")
	}
}

func TestSearchFallsBackToAppleMusic(t *testing.T) {
	apple := newSearching("apple_music")
	env := newTestServer(t, withAdapters(apple, newFakeAdapter("spotify")))
	resp := decodeBody[models.SearchResponse](t, env.get(searchPath("kavinsky")))
	if len(resp.Results) != 1 || resp.Results[0].Service != "apple_music" {
		t.Errorf("results = %+v", resp.Results)
	}
}

func TestSearchIsCached(t *testing.T) {
	deezer := newSearching("deezer")
	env := newTestServer(t, withAdapters(deezer))
	env.get(searchPath("Kavinsky"))
	rec := env.get(searchPath("kavinsky"))
	if got := rec.Body.String(); got != `{"results":[{"service":"deezer","type":"track","url":"https://deezer/track/1","title":"Nightcall","artists":["Kavinsky"],"album":"OutRun","artwork":"https://covers/a.jpg"}]}` {
		t.Errorf("cached body = %s", got)
	}
	if got := deezer.seen(); len(got) != 1 {
		t.Errorf("deezer queries = %q, want one", got)
	}
	stored, err := env.mr.Get("search:deezer:kavinsky")
	if err != nil {
		t.Fatal(err)
	}
	if want := `[{"service":"deezer","type":"track","url":"https://deezer/track/1","title":"Nightcall","artists":["Kavinsky"],"album":"OutRun","artwork":"https://covers/a.jpg"}]`; stored != want {
		t.Errorf("stored = %s, want %s", stored, want)
	}
	if got := env.mr.TTL("search:deezer:kavinsky"); got != time.Hour {
		t.Errorf("stored TTL = %v, want 1h", got)
	}
}

func TestSearchCacheTreatsAnEmptyListAsAHitAndNullAsAMiss(t *testing.T) {
	deezer := newSearching("deezer")
	env := newTestServer(t, withAdapters(deezer))
	if err := env.mr.Set("search:deezer:empty", "[]"); err != nil {
		t.Fatal(err)
	}
	if err := env.mr.Set("search:deezer:nothing", "null"); err != nil {
		t.Fatal(err)
	}
	if got := env.get(searchPath("empty")).Body.String(); got != `{"results":[]}` {
		t.Errorf("cached empty list: body = %s", got)
	}
	if got := deezer.seen(); len(got) != 0 {
		t.Errorf("queries after an empty cached list = %q, want none", got)
	}
	if got := env.get(searchPath("nothing")).Body.String(); got != deezerNightcallResults {
		t.Errorf("cached null: body = %s", got)
	}
}

func TestSearchCachesAnEmptyResult(t *testing.T) {
	deezer := newSearching("deezer")
	deezer.text = func(context.Context, string) ([]models.ResolvedContent, error) { return nil, nil }
	env := newTestServer(t, withAdapters(deezer))
	for range 2 {
		if got := env.get(searchPath("nobody")).Body.String(); got != `{"results":[]}` {
			t.Errorf("body = %s", got)
		}
	}
	if got := deezer.seen(); len(got) != 1 {
		t.Errorf("queries = %q, want one", got)
	}
}

func TestSearchEncodesMissingArtistsAsAnEmptyList(t *testing.T) {
	deezer := newSearching("deezer")
	deezer.text = func(context.Context, string) ([]models.ResolvedContent, error) {
		return []models.ResolvedContent{{Service: "deezer", ContentType: models.ContentTypeArtist, ID: "27", URL: "https://deezer/artist/27", Title: "Kavinsky"}}, nil
	}
	env := newTestServer(t, withAdapters(deezer))
	const want = `{"results":[{"service":"deezer","type":"artist","url":"https://deezer/artist/27","title":"Kavinsky","artists":[],"album":null,"artwork":""}]}`
	for range 2 {
		if got := env.get(searchPath("kavinsky")).Body.String(); got != want {
			t.Errorf("body = %s, want %s", got, want)
		}
	}
}

func TestSearchKeyLowercasesLikePython(t *testing.T) {
	for query, key := range map[string]string{
		"ΕΛΛΑΣ":    "search:deezer:ελλας",
		"İstanbul": "search:deezer:i\xcc\x87stanbul",
	} {
		deezer := newSearching("deezer")
		env := newTestServer(t, withAdapters(deezer))
		if err := env.mr.Set(key, "[]"); err != nil {
			t.Fatal(err)
		}
		if got := env.get(searchPath(query)).Body.String(); got != `{"results":[]}` || len(deezer.seen()) != 0 {
			t.Errorf("%q: body = %s, queries = %q, want the entry under %q", query, got, deezer.seen(), key)
		}
	}
}

func TestSearchWithoutASearchableServiceIsUnavailable(t *testing.T) {
	env := newTestServer(t, withAdapters(newFakeAdapter("spotify")))
	assertError(t, env.get(searchPath("kavinsky")), http.StatusServiceUnavailable,
		"search_unavailable", "no enabled service can search by text")
}

func TestSearchValidatesTheQuery(t *testing.T) {
	env := newTestServer(t, withAdapters(newSearching("deezer")))
	tests := []struct {
		target  string
		message string
	}{
		{"/api/v1/search", "q: field required"},
		{searchPath("k"), "q: string should have at least 2 characters"},
		{searchPath(strings.Repeat("x", 101)), "q: string should have at most 100 characters"},
	}
	for _, tc := range tests {
		assertError(t, env.get(tc.target), http.StatusUnprocessableEntity, "invalid_request", tc.message)
	}
	if rec := env.get(searchPath(strings.Repeat("ü", 100))); rec.Code != http.StatusOK {
		t.Errorf("100 characters: status = %d", rec.Code)
	}
}

func TestSearchReportsAFailingServiceAsBadGateway(t *testing.T) {
	deezer := newSearching("deezer")
	deezer.text = func(context.Context, string) ([]models.ResolvedContent, error) {
		return nil, &adapters.AdapterError{Service: "deezer", Message: "GET /search/track: 500"}
	}
	env := newTestServer(t, withAdapters(deezer))
	assertError(t, env.get(searchPath("kavinsky")), http.StatusBadGateway,
		"search_failed", "deezer: GET /search/track: 500")
	if env.mr.Exists("search:deezer:kavinsky") {
		t.Error("a failed search was cached")
	}
}

func TestSearchWrapsAdapterErrors(t *testing.T) {
	deezer := newSearching("deezer")
	deezer.text = func(context.Context, string) ([]models.ResolvedContent, error) {
		return nil, errors.Join(errors.New("context"), &adapters.AdapterError{Service: "deezer", Message: "timeout"})
	}
	env := newTestServer(t, withAdapters(deezer))
	assertError(t, env.get(searchPath("kavinsky")), http.StatusBadGateway, "search_failed", "deezer: timeout")
}

func TestSearchTurnsOtherFailuresIntoInternalErrors(t *testing.T) {
	deezer := newSearching("deezer")
	deezer.text = func(context.Context, string) ([]models.ResolvedContent, error) {
		return nil, errors.New("boom")
	}
	env := newTestServer(t, withAdapters(deezer))
	assertError(t, env.get(searchPath("kavinsky")), http.StatusInternalServerError, "server_error", "internal server error")
}

func TestSearchCollapsesWhitespaceLikePython(t *testing.T) {
	deezer := newSearching("deezer")
	env := newTestServer(t, withAdapters(deezer))
	env.get(searchPath("a\xc2\xa0b\xe3\x80\x80c\x1dd\xe2\x80\x8be"))
	if got := deezer.seen(); len(got) != 1 || got[0] != "a b c d\xe2\x80\x8be" {
		t.Errorf("queries = %q", got)
	}
}
