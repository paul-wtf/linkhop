package applemusic

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const (
	emptyJSON = `{"resultCount": 0, "results": []}`
	preview   = "https://audio-ssl.itunes.apple.com/itunes-assets/AudioPreview/v4/outrun/nightcall.p.m4a"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newFakeITunes(t *testing.T, logger *slog.Logger, routes map[string]http.HandlerFunc) *Adapter {
	t.Helper()
	mux := http.NewServeMux()
	for pattern, handler := range routes {
		mux.HandleFunc(pattern, handler)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	a := New(srv.Client(), "de", logger)
	a.apiBase = srv.URL
	return a
}

func respond(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }
}

func capture(body string, into *url.Values) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		*into = r.URL.Query()
		w.Write([]byte(body))
	}
}

func deref[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

func parsed(typ models.ContentType, id string) adapters.ParsedURL {
	return adapters.ParsedURL{Service: "apple_music", Type: typ, ID: id}
}

func nightcall(overrides ...func(*models.ResolvedContent)) models.ResolvedContent {
	album := "OutRun"
	duration := 258000
	m := models.ResolvedContent{
		Service:     "spotify",
		ContentType: models.ContentTypeTrack,
		ID:          "x",
		Title:       "Nightcall",
		Artists:     []string{"Kavinsky"},
		Album:       &album,
		DurationMS:  &duration,
	}
	for _, o := range overrides {
		o(&m)
	}
	return m
}

func TestNewNormalisesStorefront(t *testing.T) {
	for in, want := range map[string]string{"": "de", "  ": "de", "US": "us", " Fr ": "fr", "de": "de"} {
		if got := New(http.DefaultClient, in, slog.New(slog.DiscardHandler)).storefront; got != want {
			t.Errorf("storefront %q -> %q, want %q", in, got, want)
		}
	}
}

func TestResolveTrack(t *testing.T) {
	var q url.Values
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /lookup": capture(fixture(t, "track.json"), &q),
	})

	got, err := a.Resolve(context.Background(), parsed(models.ContentTypeTrack, "719245988"))
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if got.Service != "apple_music" || got.ContentType != models.ContentTypeTrack || got.ID != "719245988" {
		t.Fatalf("service/type/id: %q %q %q", got.Service, got.ContentType, got.ID)
	}
	if got.URL != "https://music.apple.com/de/album/nightcall/719245563?i=719245988" || got.Title != "Nightcall" {
		t.Fatalf("url/title: %q %q", got.URL, got.Title)
	}
	if len(got.Artists) != 1 || got.Artists[0] != "Kavinsky" {
		t.Fatalf("artists: %v", got.Artists)
	}
	if deref(got.Album) != "OutRun" || deref(got.DurationMS) != 258373 {
		t.Fatalf("album/duration: %v %v", deref(got.Album), deref(got.DurationMS))
	}
	if got.ISRC != nil || got.UPC != nil {
		t.Fatalf("iTunes carries no industry ids: %v %v", deref(got.ISRC), deref(got.UPC))
	}
	if got.Artwork != "https://is1-ssl.mzstatic.com/image/thumb/Music/v4/outrun/600x600bb.jpg" {
		t.Fatalf("artwork not upscaled: %q", got.Artwork)
	}
	if q.Get("id") != "719245988" || q.Get("country") != "de" {
		t.Fatalf("query: %v", q)
	}
}

func TestResolveTrackCarriesPreviewAndAlbumURL(t *testing.T) {
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /lookup": respond(fixture(t, "track.json")),
	})

	got, err := a.Resolve(context.Background(), parsed(models.ContentTypeTrack, "719245988"))
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if deref(got.PreviewURL) != preview {
		t.Fatalf("preview: %v", deref(got.PreviewURL))
	}
	if deref(got.AlbumURL) != "https://music.apple.com/de/album/719245563" {
		t.Fatalf("album url: %v", deref(got.AlbumURL))
	}
}

func TestResolveAlbumURLFollowsStorefront(t *testing.T) {
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /lookup": respond(fixture(t, "track.json")),
	})
	a.storefront = "us"

	got, err := a.Resolve(context.Background(), parsed(models.ContentTypeTrack, "719245988"))
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if deref(got.AlbumURL) != "https://music.apple.com/us/album/719245563" {
		t.Fatalf("album url: %v", deref(got.AlbumURL))
	}
}

func TestResolveTrackWithoutOptionalFields(t *testing.T) {
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /lookup": respond(`{"resultCount": 1, "results": [{
		  "wrapperType": "track", "trackId": 1, "artistName": "Band", "trackName": "Bare",
		  "trackViewUrl": "https://music.apple.com/de/album/bare/9?i=1"
		}]}`),
	})

	got, err := a.Resolve(context.Background(), parsed(models.ContentTypeTrack, "1"))
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if got.Album != nil || got.DurationMS != nil || got.PreviewURL != nil || got.AlbumURL != nil || got.Artwork != "" {
		t.Fatalf("optional fields must be empty: %+v", got)
	}
}

func TestResolveAlbum(t *testing.T) {
	var q url.Values
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /lookup": capture(fixture(t, "album.json"), &q),
	})

	got, err := a.Resolve(context.Background(), parsed(models.ContentTypeAlbum, "719245563"))
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if got.ContentType != models.ContentTypeAlbum || got.ID != "719245563" || got.Title != "OutRun" ||
		got.URL != "https://music.apple.com/de/album/outrun/719245563" {
		t.Fatalf("type/id/title/url: %q %q %q %q", got.ContentType, got.ID, got.Title, got.URL)
	}
	if len(got.Artists) != 1 || got.Artists[0] != "Kavinsky" || !strings.Contains(got.Artwork, "600x600") {
		t.Fatalf("artists/artwork: %v %q", got.Artists, got.Artwork)
	}
	if got.Album != nil || got.DurationMS != nil || got.ISRC != nil || got.UPC != nil || got.AlbumURL != nil || got.PreviewURL != nil {
		t.Fatalf("album must leave track-only fields nil: %+v", got)
	}
	if q.Get("id") != "719245563" || q.Get("country") != "de" {
		t.Fatalf("query: %v", q)
	}
}

func TestResolveArtist(t *testing.T) {
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /lookup": respond(fixture(t, "artist.json")),
	})

	got, err := a.Resolve(context.Background(), parsed(models.ContentTypeArtist, "358714030"))
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if got.ContentType != models.ContentTypeArtist || got.ID != "358714030" || got.Title != "Kavinsky" ||
		got.URL != "https://music.apple.com/de/artist/kavinsky/358714030" {
		t.Fatalf("type/id/title/url: %q %q %q %q", got.ContentType, got.ID, got.Title, got.URL)
	}
	if len(got.Artists) != 1 || got.Artists[0] != "Kavinsky" || got.Artwork != "" {
		t.Fatalf("artists/artwork: %v %q", got.Artists, got.Artwork)
	}
}

func TestResolveNotFoundReturnsNil(t *testing.T) {
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /lookup": respond(emptyJSON),
	})

	got, err := a.Resolve(context.Background(), parsed(models.ContentTypeTrack, "0"))
	if got != nil || err != nil {
		t.Fatalf("want (nil, nil), got (%v, %v)", got, err)
	}
}

func TestResolveTypeMismatchReturnsNil(t *testing.T) {
	fixtures := map[models.ContentType]string{
		models.ContentTypeTrack:  "track.json",
		models.ContentTypeAlbum:  "album.json",
		models.ContentTypeArtist: "artist.json",
	}
	for have, file := range fixtures {
		for want := range fixtures {
			if have == want {
				continue
			}
			a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
				"GET /lookup": respond(fixture(t, file)),
			})
			got, err := a.Resolve(context.Background(), parsed(want, "1"))
			if got != nil || err != nil {
				t.Errorf("%s id requested as %s: want (nil, nil), got (%v, %v)", have, want, got, err)
			}
		}
	}
}

func TestResolveServerErrorReturnsAdapterErrorAndLogsBody(t *testing.T) {
	var logs bytes.Buffer
	a := newFakeITunes(t, slog.New(slog.NewJSONHandler(&logs, nil)), map[string]http.HandlerFunc{
		"GET /lookup": func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "upstream down", http.StatusTooManyRequests)
		},
	})

	_, err := a.Resolve(context.Background(), parsed(models.ContentTypeTrack, "429429"))
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) || adapterErr.Service != "apple_music" || adapterErr.Message != "GET /lookup: 429" {
		t.Fatalf("got %v, want AdapterError for 429", err)
	}
	if strings.Contains(adapterErr.Message, "upstream down") {
		t.Fatal("response body must stay out of AdapterError")
	}
	if !strings.Contains(logs.String(), "upstream down") || !strings.Contains(logs.String(), `"service":"apple_music"`) {
		t.Fatalf("log line must carry the body and service:\n%s", logs.String())
	}
}

func TestErrorBodyInLogIsCappedAt500Bytes(t *testing.T) {
	var logs bytes.Buffer
	a := newFakeITunes(t, slog.New(slog.NewJSONHandler(&logs, nil)), map[string]http.HandlerFunc{
		"GET /lookup": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(strings.Repeat("a", 500) + "TAIL"))
		},
	})

	if _, err := a.Resolve(context.Background(), parsed(models.ContentTypeTrack, "1")); err == nil {
		t.Fatal("want error")
	}
	if strings.Contains(logs.String(), "TAIL") || !strings.Contains(logs.String(), strings.Repeat("a", 500)) {
		t.Fatalf("log body must be exactly the first 500 bytes:\n%s", logs.String())
	}
}

func TestResolveNonJSONBodyReturnsAdapterError(t *testing.T) {
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /lookup": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<html>error</html>"))
		},
	})

	_, err := a.Resolve(context.Background(), parsed(models.ContentTypeTrack, "1"))
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) || adapterErr.Service != "apple_music" || adapterErr.Message != "GET /lookup: non-JSON response" {
		t.Fatalf("got %v, want AdapterError for non-JSON body", err)
	}
}

func TestResolveTransportErrorIsWrapped(t *testing.T) {
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{})
	a.apiBase = "http://127.0.0.1:1"

	_, err := a.Resolve(context.Background(), parsed(models.ContentTypeTrack, "1"))
	if err == nil || !strings.HasPrefix(err.Error(), "apple_music: GET /lookup: ") {
		t.Fatalf("got %v, want wrapped transport error", err)
	}
}

func TestSearchTrackNeverTouchesLookup(t *testing.T) {
	var lookupCalls atomic.Int32
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /lookup": func(w http.ResponseWriter, r *http.Request) {
			lookupCalls.Add(1)
			w.Write([]byte(emptyJSON))
		},
		"GET /search": respond(fixture(t, "search_song.json")),
	})
	isrc := "FR6V81200001"

	hits, err := a.Search(context.Background(), nightcall(func(m *models.ResolvedContent) { m.ISRC = &isrc }), models.ContentTypeTrack)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 3 {
		t.Fatalf("len(hits) = %d, want 3", len(hits))
	}
	for _, h := range hits {
		if h.Match != models.MatchMetadata {
			t.Fatalf("match = %q, want metadata", h.Match)
		}
	}
	if lookupCalls.Load() != 0 {
		t.Fatalf("lookup must not be called for tracks, got %d calls", lookupCalls.Load())
	}
}

func TestSearchTrackByMetadata(t *testing.T) {
	var q url.Values
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /search": capture(fixture(t, "search_song.json"), &q),
	})

	hits, err := a.Search(context.Background(), nightcall(), models.ContentTypeTrack)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 3 {
		t.Fatalf("len(hits) = %d, want 3", len(hits))
	}
	for _, h := range hits {
		if h.Service != "apple_music" || h.Match != models.MatchMetadata || h.Confidence != 0.0 {
			t.Fatalf("hit: %+v", h)
		}
	}
	if hits[0].ID != "719245988" || hits[0].URL != "https://music.apple.com/de/album/nightcall/719245563?i=719245988" {
		t.Fatalf("first hit: %+v", hits[0])
	}
	want := url.Values{"term": {"Nightcall Kavinsky"}, "media": {"music"}, "entity": {"song"}, "limit": {"3"}, "country": {"de"}}
	if q.Encode() != want.Encode() {
		t.Fatalf("query = %v, want %v", q, want)
	}
}

func TestSearchAlbumByMetadata(t *testing.T) {
	var q url.Values
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /search": capture(fixture(t, "search_album.json"), &q),
	})
	meta := nightcall(func(m *models.ResolvedContent) {
		m.ContentType = models.ContentTypeAlbum
		m.Title = "OutRun"
		m.Album = nil
		m.DurationMS = nil
	})

	hits, err := a.Search(context.Background(), meta, models.ContentTypeAlbum)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Match != models.MatchMetadata || hits[0].ID != "719245563" ||
		hits[0].URL != "https://music.apple.com/de/album/outrun/719245563" {
		t.Fatalf("hits: %+v", hits)
	}
	if q.Get("entity") != "album" || q.Get("term") != "OutRun Kavinsky" {
		t.Fatalf("query: %v", q)
	}
}

func TestSearchArtistUsesTitleOnly(t *testing.T) {
	var q url.Values
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /search": capture(fixture(t, "search_artist.json"), &q),
	})
	meta := nightcall(func(m *models.ResolvedContent) {
		m.ContentType = models.ContentTypeArtist
		m.Title = "Kavinsky"
	})

	hits, err := a.Search(context.Background(), meta, models.ContentTypeArtist)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != "358714030" || hits[0].URL != "https://music.apple.com/de/artist/kavinsky/358714030" {
		t.Fatalf("hits: %+v", hits)
	}
	if q.Get("term") != "Kavinsky" || q.Get("entity") != "musicArtist" {
		t.Fatalf("query: %v", q)
	}
}

func TestSearchTrackWithoutArtistsUsesTitleOnly(t *testing.T) {
	var q url.Values
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /search": capture(fixture(t, "search_song.json"), &q),
	})

	hits, err := a.Search(context.Background(), nightcall(func(m *models.ResolvedContent) { m.Artists = nil }), models.ContentTypeTrack)
	if err != nil || len(hits) == 0 {
		t.Fatalf("hits = %v, err = %v", hits, err)
	}
	if q.Get("term") != "Nightcall" {
		t.Fatalf("term = %q, want %q", q.Get("term"), "Nightcall")
	}
}

func TestSearchAlbumByUPC(t *testing.T) {
	var q url.Values
	var searchCalls atomic.Int32
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /lookup": capture(fixture(t, "album.json"), &q),
		"GET /search": func(w http.ResponseWriter, r *http.Request) {
			searchCalls.Add(1)
			w.Write([]byte(emptyJSON))
		},
	})
	upc := "3596972882128"
	meta := nightcall(func(m *models.ResolvedContent) {
		m.ContentType = models.ContentTypeAlbum
		m.Album = nil
		m.DurationMS = nil
		m.UPC = &upc
	})

	hits, err := a.Search(context.Background(), meta, models.ContentTypeAlbum)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Match != models.MatchUPC || hits[0].Confidence != 1.0 || hits[0].ID != "719245563" ||
		hits[0].URL != "https://music.apple.com/de/album/outrun/719245563" {
		t.Fatalf("hits: %+v", hits)
	}
	if q.Get("upc") != upc || q.Get("country") != "de" {
		t.Fatalf("query: %v", q)
	}
	if searchCalls.Load() != 0 {
		t.Fatal("metadata search must not run after a UPC hit")
	}
}

func TestSearchUPCMissFallsBackToMetadata(t *testing.T) {
	var upcCalls, searchCalls atomic.Int32
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /lookup": func(w http.ResponseWriter, r *http.Request) {
			upcCalls.Add(1)
			w.Write([]byte(emptyJSON))
		},
		"GET /search": func(w http.ResponseWriter, r *http.Request) {
			searchCalls.Add(1)
			w.Write([]byte(fixture(t, "search_album.json")))
		},
	})
	upc := "NOPE"
	meta := nightcall(func(m *models.ResolvedContent) {
		m.ContentType = models.ContentTypeAlbum
		m.Title = "OutRun"
		m.Album = nil
		m.UPC = &upc
	})

	hits, err := a.Search(context.Background(), meta, models.ContentTypeAlbum)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Match != models.MatchMetadata {
		t.Fatalf("hits: %+v", hits)
	}
	if upcCalls.Load() != 1 || searchCalls.Load() != 1 {
		t.Fatalf("calls: upc=%d search=%d, want 1 and 1", upcCalls.Load(), searchCalls.Load())
	}
}

func TestSearchUPCIgnoresNonCollectionResults(t *testing.T) {
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /lookup": respond(fixture(t, "track.json")),
		"GET /search": respond(fixture(t, "search_album.json")),
	})
	upc := "123"
	meta := nightcall(func(m *models.ResolvedContent) { m.UPC = &upc })

	hits, err := a.Search(context.Background(), meta, models.ContentTypeAlbum)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Match != models.MatchMetadata {
		t.Fatalf("hits: %+v", hits)
	}
}

func TestSearchUPCErrorDoesNotFallBackToMetadata(t *testing.T) {
	var searchCalls atomic.Int32
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /lookup": func(w http.ResponseWriter, r *http.Request) { http.Error(w, "boom", http.StatusInternalServerError) },
		"GET /search": func(w http.ResponseWriter, r *http.Request) {
			searchCalls.Add(1)
			w.Write([]byte(emptyJSON))
		},
	})
	upc := "123"
	meta := nightcall(func(m *models.ResolvedContent) { m.UPC = &upc })

	_, err := a.Search(context.Background(), meta, models.ContentTypeAlbum)
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) {
		t.Fatalf("got %v, want AdapterError", err)
	}
	if searchCalls.Load() != 0 {
		t.Fatal("metadata search must not run after a real UPC error")
	}
}

func TestSearchTrackIgnoresUPC(t *testing.T) {
	var lookupCalls atomic.Int32
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /lookup": func(w http.ResponseWriter, r *http.Request) {
			lookupCalls.Add(1)
			w.Write([]byte(emptyJSON))
		},
		"GET /search": respond(fixture(t, "search_song.json")),
	})
	upc := "123"

	if _, err := a.Search(context.Background(), nightcall(func(m *models.ResolvedContent) { m.UPC = &upc }), models.ContentTypeTrack); err != nil {
		t.Fatal(err)
	}
	if lookupCalls.Load() != 0 {
		t.Fatal("UPC lookup is for albums only")
	}
}

func TestSearchHitsCarryPreview(t *testing.T) {
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /search": respond(fixture(t, "search_song.json")),
	})

	hits, err := a.Search(context.Background(), nightcall(), models.ContentTypeTrack)
	if err != nil || len(hits) != 3 {
		t.Fatalf("hits = %v, err = %v", hits, err)
	}
	if deref(hits[0].PreviewURL) != preview {
		t.Fatalf("first preview: %v", deref(hits[0].PreviewURL))
	}
	if hits[1].PreviewURL != nil {
		t.Fatalf("second hit has no preview, got %v", deref(hits[1].PreviewURL))
	}
}

func TestSearchLimitsResultsToThree(t *testing.T) {
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /search": respond(`{"results": [
		  {"wrapperType": "track", "trackId": 1, "trackViewUrl": "u1"},
		  {"wrapperType": "track", "trackId": 2, "trackViewUrl": "u2"},
		  {"wrapperType": "track", "trackId": 3, "trackViewUrl": "u3"},
		  {"wrapperType": "track", "trackId": 4, "trackViewUrl": "u4"},
		  {"wrapperType": "track", "trackId": 5, "trackViewUrl": "u5"}
		]}`),
	})

	hits, err := a.Search(context.Background(), nightcall(), models.ContentTypeTrack)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 3 || hits[0].ID != "1" || hits[1].ID != "2" || hits[2].ID != "3" {
		t.Fatalf("want first 3 hits, got %+v", hits)
	}
}

func TestSearchWithoutResults(t *testing.T) {
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /search": respond(emptyJSON),
	})

	hits, err := a.Search(context.Background(), nightcall(), models.ContentTypeTrack)
	if err != nil || len(hits) != 0 {
		t.Fatalf("want empty hits and nil error, got %+v, %v", hits, err)
	}
}

func TestSearchServerErrorReturnsAdapterError(t *testing.T) {
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /search": func(w http.ResponseWriter, r *http.Request) { http.Error(w, "boom", http.StatusInternalServerError) },
	})

	_, err := a.Search(context.Background(), nightcall(), models.ContentTypeTrack)
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) || adapterErr.Message != "GET /search: 500" {
		t.Fatalf("got %v, want AdapterError for 500", err)
	}
}

func TestSearchNonJSONBodyReturnsAdapterError(t *testing.T) {
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /search": respond("<html>error</html>"),
	})

	_, err := a.Search(context.Background(), nightcall(), models.ContentTypeTrack)
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) || adapterErr.Message != "GET /search: non-JSON response" {
		t.Fatalf("got %v, want AdapterError for non-JSON body", err)
	}
}

func TestTextSearchReturnsTracksAlbumsAndArtistsInOrder(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]url.Values{}
	files := map[string]string{"song": "search_song.json", "album": "search_album.json", "musicArtist": "search_artist.json"}
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /search": func(w http.ResponseWriter, r *http.Request) {
			entity := r.URL.Query().Get("entity")
			file, ok := files[entity]
			if !ok {
				http.Error(w, "unexpected entity", http.StatusBadRequest)
				return
			}
			mu.Lock()
			seen[entity] = r.URL.Query()
			mu.Unlock()
			w.Write([]byte(fixture(t, file)))
		},
	})

	got, err := a.TextSearch(context.Background(), "kavinsky nightcall")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 {
		t.Fatalf("len(got) = %d, want 5 (3 tracks, 1 album, 1 artist): %+v", len(got), got)
	}
	for i, want := range []models.ContentType{
		models.ContentTypeTrack, models.ContentTypeTrack, models.ContentTypeTrack,
		models.ContentTypeAlbum, models.ContentTypeArtist,
	} {
		if got[i].ContentType != want || got[i].Service != "apple_music" {
			t.Fatalf("result %d: type %q, want %q", i, got[i].ContentType, want)
		}
	}

	track := got[0]
	if track.ID != "719245988" || track.Title != "Nightcall" || deref(track.Album) != "OutRun" ||
		len(track.Artists) != 1 || track.Artists[0] != "Kavinsky" || !strings.HasSuffix(track.Artwork, "600x600bb.jpg") {
		t.Fatalf("track: %+v", track)
	}
	if track.PreviewURL != nil || track.DurationMS != nil || track.AlbumURL != nil {
		t.Fatalf("text search leaves preview/duration/album url empty: %+v", track)
	}
	album := got[3]
	if album.ID != "719245563" || album.Title != "OutRun" || album.URL != "https://music.apple.com/de/album/outrun/719245563" || album.Album != nil {
		t.Fatalf("album: %+v", album)
	}
	artist := got[4]
	if artist.ID != "358714030" || artist.Title != "Kavinsky" || artist.URL != "https://music.apple.com/de/artist/kavinsky/358714030" ||
		len(artist.Artists) != 1 || artist.Artists[0] != "Kavinsky" {
		t.Fatalf("artist: %+v", artist)
	}

	for entity, limit := range map[string]string{"song": "4", "album": "3", "musicArtist": "2"} {
		q := seen[entity]
		if q.Get("term") != "kavinsky nightcall" || q.Get("media") != "music" || q.Get("limit") != limit || q.Get("country") != "de" {
			t.Errorf("entity %s: query %v, want limit %s", entity, q, limit)
		}
	}
}

func TestTextSearchCapsEachTypeAtItsLimit(t *testing.T) {
	many := func(n int) string {
		items := make([]string, n)
		for i := range items {
			items[i] = `{"wrapperType": "artist", "artistId": 1, "artistName": "A"}`
		}
		return `{"results": [` + strings.Join(items, ",") + `]}`
	}
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /search": func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(many(10)))
		},
	})

	got, err := a.TextSearch(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	counts := map[models.ContentType]int{}
	for _, r := range got {
		counts[r.ContentType]++
	}
	if counts[models.ContentTypeTrack] != 4 || counts[models.ContentTypeAlbum] != 3 || counts[models.ContentTypeArtist] != 2 {
		t.Fatalf("counts: %v, want 4/3/2", counts)
	}
}

func TestTextSearchPropagatesError(t *testing.T) {
	a := newFakeITunes(t, nil, map[string]http.HandlerFunc{
		"GET /search": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("entity") == "album" {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			w.Write([]byte(emptyJSON))
		},
	})

	_, err := a.TextSearch(context.Background(), "kavinsky")
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) || adapterErr.Service != "apple_music" {
		t.Fatalf("got %v, want AdapterError", err)
	}
}

func TestMetadata(t *testing.T) {
	a := New(http.DefaultClient, "de", slog.New(slog.DiscardHandler))
	if a.ServiceID() != "apple_music" {
		t.Fatalf("ServiceID = %q", a.ServiceID())
	}
	c := a.Capabilities()
	if !c.Track || !c.Album || !c.Artist {
		t.Fatalf("Capabilities = %+v", c)
	}
}
