package tidal

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

func TestISO8601ToMS(t *testing.T) {
	tests := []struct {
		in   string
		want *int
	}{
		{"PT2M58S", ptr(178_000)},
		{"PT1H02M30S", ptr(3_750_000)},
		{"PT0.5S", ptr(500)},
		{"PT", nil},
		{"", nil},
		{"3:05", nil},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got := iso8601ToMS(tt.in)
			if (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) {
				t.Fatalf("iso8601ToMS(%q) = %v, want %v", tt.in, deref(got), deref(tt.want))
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

func deref[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

type fakeTidal struct {
	*httptest.Server
	tokenCalls atomic.Int32
}

func newFakeTidal(t *testing.T, routes map[string]http.HandlerFunc) (*fakeTidal, *Adapter) {
	t.Helper()
	f := &fakeTidal{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		f.tokenCalls.Add(1)
		if err := r.ParseForm(); err != nil || r.PostForm.Get("grant_type") != "client_credentials" || r.PostForm.Get("client_id") != "id" {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		w.Write([]byte(`{"access_token": "tok", "expires_in": 3600}`))
	})
	for pattern, handler := range routes {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer tok" {
				http.Error(w, "no token", http.StatusUnauthorized)
				return
			}
			handler(w, r)
		})
	}
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)

	a := New(f.Client(), "id", "secret", " at ")
	a.apiBase = f.URL
	a.tokenURL = f.URL + "/token"
	return f, a
}

func respond(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }
}

const trackJSON = `{
  "data": {
    "id": "123", "type": "tracks",
    "attributes": {"title": "Song", "isrc": "DEABC1234567", "duration": "PT3M5S"},
    "relationships": {
      "artists": {"data": [{"type": "artists", "id": "a1"}, {"type": "artists", "id": "missing"}]},
      "albums":  {"data": [{"type": "albums", "id": "al1"}]}
    }
  },
  "included": [
    {"id": "a1", "type": "artists", "attributes": {"name": "Band"}},
    {"id": "al1", "type": "albums", "attributes": {"title": "Record"},
     "relationships": {"coverArt": {"data": [{"type": "artworks", "id": "c1"}]}}},
    {"id": "c1", "type": "artworks", "attributes": {"files": [
      {"href": "https://img/1280.jpg", "meta": {"width": 1280}},
      {"href": "https://img/640.jpg",  "meta": {"width": 640}}
    ]}}
  ]
}`

func TestResolveTrack(t *testing.T) {
	var gotCountry, gotInclude string
	f, a := newFakeTidal(t, map[string]http.HandlerFunc{
		"GET /tracks/123": func(w http.ResponseWriter, r *http.Request) {
			gotCountry = r.URL.Query().Get("countryCode")
			gotInclude = r.URL.Query().Get("include")
			w.Write([]byte(trackJSON))
		},
	})

	got, err := a.Resolve(context.Background(), adapters.ParsedURL{Service: "tidal", Type: models.ContentTypeTrack, ID: "123"})
	if err != nil {
		t.Fatal(err)
	}
	if gotCountry != "AT" || gotInclude != "artists,albums.coverArt" {
		t.Fatalf("countryCode=%q include=%q", gotCountry, gotInclude)
	}
	if got.URL != "https://tidal.com/track/123" || got.Title != "Song" {
		t.Fatalf("url/title: %q %q", got.URL, got.Title)
	}
	if len(got.Artists) != 1 || got.Artists[0] != "Band" {
		t.Fatalf("artists: %v", got.Artists)
	}
	if deref(got.Album) != "Record" || deref(got.ISRC) != "DEABC1234567" || deref(got.DurationMS) != 185_000 {
		t.Fatalf("album/isrc/duration: %v %v %v", deref(got.Album), deref(got.ISRC), deref(got.DurationMS))
	}
	if got.Artwork != "https://img/640.jpg" || deref(got.AlbumURL) != "https://tidal.com/album/al1" {
		t.Fatalf("artwork/album url: %q %v", got.Artwork, deref(got.AlbumURL))
	}

	if _, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeTrack, ID: "123"}); err != nil {
		t.Fatal(err)
	}
	if n := f.tokenCalls.Load(); n != 1 {
		t.Fatalf("token fetched %d times, want 1 (cached)", n)
	}
}

func TestResolveAlbum(t *testing.T) {
	_, a := newFakeTidal(t, map[string]http.HandlerFunc{
		"GET /albums/9": respond(`{
		  "data": {"id": "9", "type": "albums",
		    "attributes": {"title": "Record", "barcodeId": "0602445790074"},
		    "relationships": {
		      "artists": {"data": [{"type": "artists", "id": "a1"}]},
		      "coverArt": {"data": [{"type": "artworks", "id": "c1"}]}}},
		  "included": [
		    {"id": "a1", "type": "artists", "attributes": {"name": "Band"}},
		    {"id": "c1", "type": "artworks", "attributes": {"files": [{"href": "https://img/80.jpg", "meta": {"width": 80}}]}}
		  ]}`),
	})

	got, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeAlbum, ID: "9"})
	if err != nil {
		t.Fatal(err)
	}
	if got.URL != "https://tidal.com/album/9" || deref(got.UPC) != "0602445790074" {
		t.Fatalf("url/upc: %q %v", got.URL, deref(got.UPC))
	}
	if got.Artwork != "https://img/80.jpg" {
		t.Fatalf("artwork should fall back to the first file, got %q", got.Artwork)
	}
	if got.Album != nil || got.DurationMS != nil || got.ISRC != nil || got.AlbumURL != nil {
		t.Fatalf("album must leave track-only fields nil: %+v", got)
	}
}

func TestResolveArtist(t *testing.T) {
	_, a := newFakeTidal(t, map[string]http.HandlerFunc{
		"GET /artists/7":  respond(`{"data": {"id": "7", "type": "artists", "attributes": {"name": "Band"}}}`),
		"GET /artists/8":  respond(`{"data": {"id": "8", "type": "artists", "attributes": {}}}`),
		"GET /artists/99": func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
	})
	ctx := context.Background()

	got, err := a.Resolve(ctx, adapters.ParsedURL{Type: models.ContentTypeArtist, ID: "7"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Band" || len(got.Artists) != 1 || got.Artists[0] != "Band" || got.Artwork != "" {
		t.Fatalf("artist: %+v", got)
	}

	nameless, err := a.Resolve(ctx, adapters.ParsedURL{Type: models.ContentTypeArtist, ID: "8"})
	if err != nil {
		t.Fatal(err)
	}
	if nameless.Artists == nil || len(nameless.Artists) != 0 {
		t.Fatalf("nameless artist must have an empty, non-nil Artists slice: %#v", nameless.Artists)
	}

	missing, err := a.Resolve(ctx, adapters.ParsedURL{Type: models.ContentTypeArtist, ID: "99"})
	if err != nil || missing != nil {
		t.Fatalf("404 must be (nil, nil), got (%v, %v)", missing, err)
	}
}

func TestResolveServerErrorIsAdapterError(t *testing.T) {
	_, a := newFakeTidal(t, map[string]http.HandlerFunc{
		"GET /tracks/1": func(w http.ResponseWriter, r *http.Request) { http.Error(w, "boom", http.StatusBadGateway) },
	})
	_, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeTrack, ID: "1"})
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) || adapterErr.Message != "GET /tracks/1: 502" {
		t.Fatalf("got %v, want AdapterError for 502", err)
	}
}

func TestUnauthorizedDropsToken(t *testing.T) {
	var calls atomic.Int32
	f, a := newFakeTidal(t, map[string]http.HandlerFunc{
		"GET /artists/7": func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) == 1 {
				http.Error(w, "expired", http.StatusUnauthorized)
				return
			}
			w.Write([]byte(`{"data": {"id": "7", "type": "artists", "attributes": {"name": "Band"}}}`))
		},
	})
	ctx := context.Background()

	if _, err := a.Resolve(ctx, adapters.ParsedURL{Type: models.ContentTypeArtist, ID: "7"}); err == nil {
		t.Fatal("401 must surface as an error")
	}
	if _, err := a.Resolve(ctx, adapters.ParsedURL{Type: models.ContentTypeArtist, ID: "7"}); err != nil {
		t.Fatalf("second call after 401: %v", err)
	}
	if n := f.tokenCalls.Load(); n != 2 {
		t.Fatalf("token fetched %d times, want 2 (refetch after 401)", n)
	}
}

func TestConcurrentCallsFetchTokenOnce(t *testing.T) {
	f, a := newFakeTidal(t, map[string]http.HandlerFunc{
		"GET /artists/7": respond(`{"data": {"id": "7", "type": "artists", "attributes": {"name": "Band"}}}`),
	})
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if _, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeArtist, ID: "7"}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := f.tokenCalls.Load(); n != 1 {
		t.Fatalf("token fetched %d times by 20 concurrent calls, want 1", n)
	}
}

const fourTracks = `{"data": [
  {"type": "tracks", "id": "1"}, {"type": "tracks", "id": "2"},
  {"type": "tracks", "id": "3"}, {"type": "tracks", "id": "4"}]}`

func TestSearchTrackByISRC(t *testing.T) {
	var gotFilter string
	_, a := newFakeTidal(t, map[string]http.HandlerFunc{
		"GET /tracks": func(w http.ResponseWriter, r *http.Request) {
			gotFilter = r.URL.Query().Get("filter[isrc]")
			w.Write([]byte(fourTracks))
		},
	})
	isrc := "DEABC1234567"
	hits, err := a.Search(context.Background(), models.ResolvedContent{ISRC: &isrc}, models.ContentTypeTrack)
	if err != nil {
		t.Fatal(err)
	}
	if gotFilter != isrc {
		t.Fatalf("filter[isrc]=%q", gotFilter)
	}
	if len(hits) != searchLimit {
		t.Fatalf("%d hits, want %d", len(hits), searchLimit)
	}
	if h := hits[0]; h.URL != "https://tidal.com/track/1" || h.Confidence != 1.0 || h.Match != models.MatchISRC {
		t.Fatalf("hit: %+v", h)
	}
}

func TestSearchFallsBackToMetadata(t *testing.T) {
	var gotQuery, gotRawPath string
	_, a := newFakeTidal(t, map[string]http.HandlerFunc{
		"GET /tracks": respond(`{"data": []}`),
		"GET /searchResults/{query}/relationships/tracks": func(w http.ResponseWriter, r *http.Request) {
			gotQuery = r.PathValue("query")
			gotRawPath = r.URL.EscapedPath()
			w.Write([]byte(`{"data": [{"type": "tracks", "id": "5"}]}`))
		},
	})
	isrc := "DEABC1234567"
	meta := models.ResolvedContent{Title: "Back In Black", Artists: []string{"AC/DC"}, ISRC: &isrc}

	hits, err := a.Search(context.Background(), meta, models.ContentTypeTrack)
	if err != nil {
		t.Fatal(err)
	}
	if gotQuery != "AC/DC Back In Black" {
		t.Fatalf("query=%q", gotQuery)
	}
	if gotRawPath != "/searchResults/AC%2FDC%20Back%20In%20Black/relationships/tracks" {
		t.Fatalf("raw path=%q", gotRawPath)
	}
	if len(hits) != 1 || hits[0].URL != "https://tidal.com/track/5" || hits[0].Confidence != 0 || hits[0].Match != models.MatchMetadata {
		t.Fatalf("hits: %+v", hits)
	}
}

func TestSearchAlbumByUPC(t *testing.T) {
	_, a := newFakeTidal(t, map[string]http.HandlerFunc{
		"GET /albums": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("filter[barcodeId]") != "0602445790074" {
				http.Error(w, "wrong filter", http.StatusBadRequest)
				return
			}
			w.Write([]byte(`{"data": [{"type": "albums", "id": "9"}]}`))
		},
	})
	upc := "0602445790074"
	hits, err := a.Search(context.Background(), models.ResolvedContent{UPC: &upc}, models.ContentTypeAlbum)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].URL != "https://tidal.com/album/9" || hits[0].Match != models.MatchUPC {
		t.Fatalf("hits: %+v", hits)
	}
}

func TestSearchArtistUsesTitle(t *testing.T) {
	var gotQuery string
	_, a := newFakeTidal(t, map[string]http.HandlerFunc{
		"GET /searchResults/{query}/relationships/artists": func(w http.ResponseWriter, r *http.Request) {
			gotQuery = r.PathValue("query")
			w.Write([]byte(`{"data": [{"type": "artists", "id": "7"}]}`))
		},
	})
	ctx := context.Background()

	hits, err := a.Search(ctx, models.ResolvedContent{Title: "  Band  "}, models.ContentTypeArtist)
	if err != nil {
		t.Fatal(err)
	}
	if gotQuery != "Band" || len(hits) != 1 || hits[0].URL != "https://tidal.com/artist/7" {
		t.Fatalf("query=%q hits=%+v", gotQuery, hits)
	}

	empty, err := a.Search(ctx, models.ResolvedContent{Title: "   "}, models.ContentTypeArtist)
	if err != nil || len(empty) != 0 {
		t.Fatalf("blank title must give no hits without a request: %v %v", empty, err)
	}
}
