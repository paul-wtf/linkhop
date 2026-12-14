package deezer

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

func newFakeDeezer(t *testing.T, logger *slog.Logger, routes map[string]http.HandlerFunc) *Adapter {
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
	a := New(srv.Client(), logger)
	a.apiBase = srv.URL
	return a
}

func respond(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }
}

func deref[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

const trackJSON = `{
  "id": 3135556,
  "title": "Nightcall",
  "duration": 257,
  "isrc": "FR6V81200001",
  "link": "https://www.deezer.com/track/3135556",
  "artist": { "name": "Kavinsky", "picture_xl": "https://e-cdns-images.dzcdn.net/a.jpg" },
  "album": { "id": 302127, "title": "OutRun", "cover_xl": "https://e-cdns-images.dzcdn.net/c.jpg" }
}`

const albumJSON = `{
  "id": 302127,
  "title": "OutRun",
  "upc": "602537360697",
  "link": "https://www.deezer.com/album/302127",
  "cover_xl": "https://e-cdns-images.dzcdn.net/c.jpg",
  "artist": { "name": "Kavinsky" }
}`

const artistJSON = `{
  "id": 27,
  "name": "Kavinsky",
  "link": "https://www.deezer.com/artist/27",
  "picture_xl": "https://e-cdns-images.dzcdn.net/a.jpg"
}`

const noDataJSON = `{"error": {"code": 800, "message": "no data"}}`

func TestResolveTrack(t *testing.T) {
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /track/3135556": respond(trackJSON),
	})

	got, err := a.Resolve(context.Background(), adapters.ParsedURL{Service: "deezer", Type: models.ContentTypeTrack, ID: "3135556"})
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if got.Service != "deezer" || got.ContentType != models.ContentTypeTrack || got.ID != "3135556" {
		t.Fatalf("service/type/id: %q %q %q", got.Service, got.ContentType, got.ID)
	}
	if got.URL != "https://www.deezer.com/track/3135556" || got.Title != "Nightcall" {
		t.Fatalf("url/title: %q %q", got.URL, got.Title)
	}
	if len(got.Artists) != 1 || got.Artists[0] != "Kavinsky" {
		t.Fatalf("artists: %v", got.Artists)
	}
	if deref(got.Album) != "OutRun" || deref(got.DurationMS) != 257000 || deref(got.ISRC) != "FR6V81200001" {
		t.Fatalf("album/duration/isrc: %v %v %v", deref(got.Album), deref(got.DurationMS), deref(got.ISRC))
	}
	if got.Artwork != "https://e-cdns-images.dzcdn.net/c.jpg" || deref(got.AlbumURL) != "https://www.deezer.com/album/302127" {
		t.Fatalf("artwork/album url: %q %v", got.Artwork, deref(got.AlbumURL))
	}
	if got.UPC != nil || got.PreviewURL != nil {
		t.Fatalf("upc/preview must be nil: %v %v", deref(got.UPC), deref(got.PreviewURL))
	}
}

func TestResolveTrackWithoutOptionalFields(t *testing.T) {
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /track/1": respond(`{"id": 1, "title": "Bare", "link": "https://www.deezer.com/track/1", "artist": {"name": "Band"}}`),
	})

	got, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeTrack, ID: "1"})
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if got.Album != nil || got.DurationMS != nil || got.ISRC != nil || got.AlbumURL != nil || got.Artwork != "" {
		t.Fatalf("optional fields must be empty: %+v", got)
	}
}

func TestResolveAlbum(t *testing.T) {
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /album/302127": respond(albumJSON),
	})

	got, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeAlbum, ID: "302127"})
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if got.ContentType != models.ContentTypeAlbum || got.ID != "302127" || got.URL != "https://www.deezer.com/album/302127" || got.Title != "OutRun" {
		t.Fatalf("type/id/url/title: %q %q %q %q", got.ContentType, got.ID, got.URL, got.Title)
	}
	if len(got.Artists) != 1 || got.Artists[0] != "Kavinsky" {
		t.Fatalf("artists: %v", got.Artists)
	}
	if deref(got.UPC) != "602537360697" || got.Artwork != "https://e-cdns-images.dzcdn.net/c.jpg" {
		t.Fatalf("upc/artwork: %v %q", deref(got.UPC), got.Artwork)
	}
	if got.Album != nil || got.DurationMS != nil || got.ISRC != nil || got.AlbumURL != nil {
		t.Fatalf("album must leave track-only fields nil: %+v", got)
	}
}

func TestResolveArtist(t *testing.T) {
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /artist/27": respond(artistJSON),
	})

	got, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeArtist, ID: "27"})
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if got.ContentType != models.ContentTypeArtist || got.ID != "27" || got.URL != "https://www.deezer.com/artist/27" {
		t.Fatalf("type/id/url: %q %q %q", got.ContentType, got.ID, got.URL)
	}
	if got.Title != "Kavinsky" || len(got.Artists) != 1 || got.Artists[0] != "Kavinsky" || got.Artwork != "https://e-cdns-images.dzcdn.net/a.jpg" {
		t.Fatalf("title/artists/artwork: %q %v %q", got.Title, got.Artists, got.Artwork)
	}
}

func TestResolveNotFoundCode800ReturnsNil(t *testing.T) {
	var logs bytes.Buffer
	a := newFakeDeezer(t, slog.New(slog.NewJSONHandler(&logs, nil)), map[string]http.HandlerFunc{
		"GET /track/missing":  respond(noDataJSON),
		"GET /album/missing":  respond(noDataJSON),
		"GET /artist/missing": respond(noDataJSON),
	})

	for _, typ := range []models.ContentType{models.ContentTypeTrack, models.ContentTypeAlbum, models.ContentTypeArtist} {
		got, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: typ, ID: "missing"})
		if got != nil || err != nil {
			t.Errorf("%s: code 800 must be (nil, nil), got (%v, %v)", typ, got, err)
		}
	}
	if logs.Len() != 0 {
		t.Fatalf("code 800 must not log warnings, got:\n%s", logs.String())
	}
}

func TestResolveServerErrorReturnsAdapterErrorAndLogsBody(t *testing.T) {
	var logs bytes.Buffer
	a := newFakeDeezer(t, slog.New(slog.NewJSONHandler(&logs, nil)), map[string]http.HandlerFunc{
		"GET /track/boom": func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "upstream down", http.StatusInternalServerError)
		},
	})

	_, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeTrack, ID: "boom"})
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) || adapterErr.Service != "deezer" || adapterErr.Message != "GET /track/boom: 500" {
		t.Fatalf("got %v, want AdapterError for 500", err)
	}
	if strings.Contains(adapterErr.Message, "upstream down") {
		t.Fatal("response body must stay out of AdapterError")
	}
	if !strings.Contains(logs.String(), "upstream down") || !strings.Contains(logs.String(), `"service":"deezer"`) {
		t.Fatalf("log line must carry the body and service:\n%s", logs.String())
	}
}

func TestSearchNon800ErrorPayloadReturnsAdapterError(t *testing.T) {
	var logs bytes.Buffer
	a := newFakeDeezer(t, slog.New(slog.NewJSONHandler(&logs, nil)), map[string]http.HandlerFunc{
		"GET /search/track": respond(`{"error": {"type": "Exception", "code": 4, "message": "Quota exceeded"}}`),
	})

	meta := models.ResolvedContent{Title: "Nightcall", Artists: []string{"Kavinsky"}}
	_, err := a.Search(context.Background(), meta, models.ContentTypeTrack)
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) || adapterErr.Service != "deezer" || !strings.Contains(adapterErr.Message, "4") {
		t.Fatalf("got %v, want AdapterError for code 4", err)
	}
	if !strings.Contains(logs.String(), "Quota exceeded") || !strings.Contains(logs.String(), `"error_code":4`) {
		t.Fatalf("log line must carry error details:\n%s", logs.String())
	}
}

func TestSearchTrackByISRC(t *testing.T) {
	var metadataCalls atomic.Int32
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /track/isrc:FR6V81200001": respond(trackJSON),
		"GET /search/track": func(w http.ResponseWriter, r *http.Request) {
			metadataCalls.Add(1)
			w.Write([]byte(`{"data": []}`))
		},
	})
	isrc := "FR6V81200001"
	meta := models.ResolvedContent{Title: "Nightcall", Artists: []string{"Kavinsky"}, ISRC: &isrc}

	hits, err := a.Search(context.Background(), meta, models.ContentTypeTrack)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Service != "deezer" || hits[0].ID != "3135556" ||
		hits[0].URL != "https://www.deezer.com/track/3135556" || hits[0].Match != models.MatchISRC || hits[0].Confidence != 1.0 {
		t.Fatalf("hits: %+v", hits)
	}
	if metadataCalls.Load() != 0 {
		t.Fatalf("metadata search must not run after an ISRC hit")
	}
}

func TestSearchISRCErrorDoesNotFallBackToMetadata(t *testing.T) {
	var metadataCalls atomic.Int32
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /track/isrc:FR6V81200001": respond(`{"error": {"code": 4, "message": "Quota exceeded"}}`),
		"GET /search/track": func(w http.ResponseWriter, r *http.Request) {
			metadataCalls.Add(1)
			w.Write([]byte(`{"data": []}`))
		},
	})
	isrc := "FR6V81200001"
	meta := models.ResolvedContent{Title: "Nightcall", Artists: []string{"Kavinsky"}, ISRC: &isrc}

	_, err := a.Search(context.Background(), meta, models.ContentTypeTrack)
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) {
		t.Fatalf("got %v, want AdapterError", err)
	}
	if metadataCalls.Load() != 0 {
		t.Fatalf("metadata search must not run after a real ISRC error")
	}
}

func TestSearchISRCMissFallsBackToMetadata(t *testing.T) {
	var isrcCalls, metadataCalls atomic.Int32
	var gotQuery string
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /track/isrc:NOPE": func(w http.ResponseWriter, r *http.Request) {
			isrcCalls.Add(1)
			w.Write([]byte(noDataJSON))
		},
		"GET /search/track": func(w http.ResponseWriter, r *http.Request) {
			metadataCalls.Add(1)
			gotQuery = r.URL.Query().Get("q")
			w.Write([]byte(`{"data": [{"id": 3135556, "link": "https://www.deezer.com/track/3135556"}]}`))
		},
	})
	isrc := "NOPE"
	meta := models.ResolvedContent{Title: "Nightcall", Artists: []string{"Kavinsky"}, ISRC: &isrc}

	hits, err := a.Search(context.Background(), meta, models.ContentTypeTrack)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != "3135556" || hits[0].Match != models.MatchMetadata || hits[0].Confidence != 0.0 {
		t.Fatalf("hits: %+v", hits)
	}
	if gotQuery != `track:"Nightcall" artist:"Kavinsky"` {
		t.Fatalf("q = %q, want %q", gotQuery, `track:"Nightcall" artist:"Kavinsky"`)
	}
	if isrcCalls.Load() != 1 || metadataCalls.Load() != 1 {
		t.Fatalf("calls: isrc=%d metadata=%d, want 1 and 1", isrcCalls.Load(), metadataCalls.Load())
	}
}

func TestSearchAlbumByUPC(t *testing.T) {
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /album/upc:602537360697": respond(albumJSON),
	})
	upc := "602537360697"
	meta := models.ResolvedContent{Title: "OutRun", Artists: []string{"Kavinsky"}, UPC: &upc}

	hits, err := a.Search(context.Background(), meta, models.ContentTypeAlbum)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != "302127" || hits[0].URL != "https://www.deezer.com/album/302127" ||
		hits[0].Match != models.MatchUPC || hits[0].Confidence != 1.0 {
		t.Fatalf("hits: %+v", hits)
	}
}

func TestSearchUPCMissFallsBackToMetadata(t *testing.T) {
	var upcCalls, metadataCalls atomic.Int32
	var gotQuery string
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /album/upc:NOPE": func(w http.ResponseWriter, r *http.Request) {
			upcCalls.Add(1)
			w.Write([]byte(noDataJSON))
		},
		"GET /search/album": func(w http.ResponseWriter, r *http.Request) {
			metadataCalls.Add(1)
			gotQuery = r.URL.Query().Get("q")
			w.Write([]byte(`{"data": [{"id": 302127, "link": "https://www.deezer.com/album/302127"}]}`))
		},
	})
	upc := "NOPE"
	meta := models.ResolvedContent{Title: "OutRun", Artists: []string{"Kavinsky"}, UPC: &upc}

	hits, err := a.Search(context.Background(), meta, models.ContentTypeAlbum)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != "302127" || hits[0].Match != models.MatchMetadata || hits[0].Confidence != 0.0 {
		t.Fatalf("hits: %+v", hits)
	}
	if gotQuery != `album:"OutRun" artist:"Kavinsky"` {
		t.Fatalf("q = %q, want %q", gotQuery, `album:"OutRun" artist:"Kavinsky"`)
	}
	if upcCalls.Load() != 1 || metadataCalls.Load() != 1 {
		t.Fatalf("calls: upc=%d metadata=%d, want 1 and 1", upcCalls.Load(), metadataCalls.Load())
	}
}

func TestSearchArtistUsesPlainTitle(t *testing.T) {
	var gotQuery string
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /search/artist": func(w http.ResponseWriter, r *http.Request) {
			gotQuery = r.URL.Query().Get("q")
			w.Write([]byte(`{"data": [{"id": 27, "link": "https://www.deezer.com/artist/27"}]}`))
		},
	})
	meta := models.ResolvedContent{Title: "Kavinsky", Artists: []string{"Kavinsky"}}

	hits, err := a.Search(context.Background(), meta, models.ContentTypeArtist)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != "27" || hits[0].Match != models.MatchMetadata || hits[0].Confidence != 0.0 {
		t.Fatalf("hits: %+v", hits)
	}
	if gotQuery != "Kavinsky" {
		t.Fatalf("q = %q, want %q", gotQuery, "Kavinsky")
	}
}

func TestSearchQueryStripsEmbeddedQuotes(t *testing.T) {
	var gotQuery string
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /search/track": func(w http.ResponseWriter, r *http.Request) {
			gotQuery = r.URL.Query().Get("q")
			w.Write([]byte(`{"data": []}`))
		},
	})
	meta := models.ResolvedContent{Title: `She Said "Yeah"`, Artists: []string{`AC/DC "The Band"`}}

	if _, err := a.Search(context.Background(), meta, models.ContentTypeTrack); err != nil {
		t.Fatal(err)
	}
	want := `track:"She Said Yeah" artist:"AC/DC The Band"`
	if gotQuery != want {
		t.Fatalf("q = %q, want %q", gotQuery, want)
	}
}

func TestSearchOmitsArtistClauseWhenArtistsEmpty(t *testing.T) {
	var gotQuery string
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /search/track": func(w http.ResponseWriter, r *http.Request) {
			gotQuery = r.URL.Query().Get("q")
			w.Write([]byte(`{"data": []}`))
		},
	})
	meta := models.ResolvedContent{Title: "Nightcall"}

	if _, err := a.Search(context.Background(), meta, models.ContentTypeTrack); err != nil {
		t.Fatal(err)
	}
	if gotQuery != `track:"Nightcall"` {
		t.Fatalf("q = %q, want %q", gotQuery, `track:"Nightcall"`)
	}
}

func TestSearchLimitsResultsToThree(t *testing.T) {
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /search/track": respond(`{"data": [
		  {"id": 1, "link": "https://www.deezer.com/track/1"},
		  {"id": 2, "link": "https://www.deezer.com/track/2"},
		  {"id": 3, "link": "https://www.deezer.com/track/3"},
		  {"id": 4, "link": "https://www.deezer.com/track/4"},
		  {"id": 5, "link": "https://www.deezer.com/track/5"}
		]}`),
	})

	hits, err := a.Search(context.Background(), models.ResolvedContent{Title: "Many"}, models.ContentTypeTrack)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 3 || hits[0].ID != "1" || hits[1].ID != "2" || hits[2].ID != "3" {
		t.Fatalf("want first 3 hits, got %+v", hits)
	}
}

func TestSearchWithoutResults(t *testing.T) {
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /search/track": respond(`{"data": []}`),
	})

	hits, err := a.Search(context.Background(), models.ResolvedContent{Title: "Nothing"}, models.ContentTypeTrack)
	if err != nil || len(hits) != 0 {
		t.Fatalf("want empty hits and nil error, got %+v, %v", hits, err)
	}
}

func TestTextSearchReturnsTracksAlbumsAndArtistsInOrder(t *testing.T) {
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /search/track": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("q") != "kavinsky nightcall" || r.URL.Query().Get("limit") != "4" {
				http.Error(w, "unexpected track params", http.StatusBadRequest)
				return
			}
			w.Write([]byte(`{"data": [` + trackJSON + `]}`))
		},
		"GET /search/album": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("q") != "kavinsky nightcall" || r.URL.Query().Get("limit") != "3" {
				http.Error(w, "unexpected album params", http.StatusBadRequest)
				return
			}
			w.Write([]byte(`{"data": [` + albumJSON + `]}`))
		},
		"GET /search/artist": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("q") != "kavinsky nightcall" || r.URL.Query().Get("limit") != "2" {
				http.Error(w, "unexpected artist params", http.StatusBadRequest)
				return
			}
			w.Write([]byte(`{"data": [` + artistJSON + `]}`))
		},
	})

	got, err := a.TextSearch(context.Background(), "kavinsky nightcall")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("len(got) = %d, want 3: %+v", len(got), got)
	}
	if got[0].ContentType != models.ContentTypeTrack || got[1].ContentType != models.ContentTypeAlbum || got[2].ContentType != models.ContentTypeArtist {
		t.Fatalf("types out of order: %q, %q, %q", got[0].ContentType, got[1].ContentType, got[2].ContentType)
	}
	if got[0].Title != "Nightcall" || deref(got[0].Album) != "OutRun" || got[0].Artwork != "https://e-cdns-images.dzcdn.net/c.jpg" {
		t.Fatalf("track: %+v", got[0])
	}
	if got[1].Title != "OutRun" || got[1].URL != "https://www.deezer.com/album/302127" || got[1].Artwork != "https://e-cdns-images.dzcdn.net/c.jpg" {
		t.Fatalf("album: %+v", got[1])
	}
	if got[2].Title != "Kavinsky" || len(got[2].Artists) != 1 || got[2].Artists[0] != "Kavinsky" || got[2].Artwork != "https://e-cdns-images.dzcdn.net/a.jpg" {
		t.Fatalf("artist: %+v", got[2])
	}
}

func TestTextSearchPropagatesError(t *testing.T) {
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /search/track":  respond(`{"data": []}`),
		"GET /search/album":  respond(`{"error": {"code": 4, "message": "Quota exceeded"}}`),
		"GET /search/artist": respond(`{"data": []}`),
	})

	_, err := a.TextSearch(context.Background(), "kavinsky")
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) || adapterErr.Service != "deezer" {
		t.Fatalf("got %v, want AdapterError", err)
	}
}
