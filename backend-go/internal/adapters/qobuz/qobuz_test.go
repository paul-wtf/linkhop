package qobuz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const testAppID = "test-app-id"

func newFakeQobuz(t *testing.T, logger *slog.Logger, routes map[string]http.HandlerFunc) *Adapter {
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
	a := New(srv.Client(), testAppID, logger)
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

type recorder struct {
	mu      sync.Mutex
	queries []url.Values
}

func (r *recorder) wrap(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.queries = append(r.queries, req.URL.Query())
		r.mu.Unlock()
		h(w, req)
	}
}

func (r *recorder) all() []url.Values {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]url.Values(nil), r.queries...)
}

func (r *recorder) only(t *testing.T) url.Values {
	t.Helper()
	q := r.all()
	if len(q) != 1 {
		t.Fatalf("want exactly one request, got %d: %v", len(q), q)
	}
	return q[0]
}

const trackJSON = `{
  "id": 12345,
  "title": "Nightcall",
  "isrc": "FR6V81200001",
  "duration": 257,
  "performer": { "id": 99, "name": "Kavinsky" },
  "album": {
    "id": "0060254728859",
    "title": "OutRun",
    "image": { "large": "https://static.qobuz.com/c_600.jpg", "small": "https://static.qobuz.com/c_230.jpg", "thumbnail": "https://static.qobuz.com/c_50.jpg" },
    "artist": { "id": 99, "name": "Kavinsky" }
  }
}`

const albumJSON = `{
  "id": "0060254728859",
  "title": "OutRun",
  "upc": "0060254728859",
  "image": { "large": "https://static.qobuz.com/c_600.jpg", "small": "https://static.qobuz.com/c_230.jpg" },
  "artist": { "id": 99, "name": "Kavinsky" }
}`

const artistJSON = `{
  "id": 99,
  "name": "Kavinsky",
  "image": { "large": "https://static.qobuz.com/a_600.jpg" }
}`

func parsed(typ models.ContentType, id string) adapters.ParsedURL {
	return adapters.ParsedURL{Service: "qobuz", Type: typ, ID: id}
}

func TestResolveTrack(t *testing.T) {
	var rec recorder
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /track/get": rec.wrap(respond(trackJSON)),
	})

	got, err := a.Resolve(context.Background(), parsed(models.ContentTypeTrack, "12345"))
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	q := rec.only(t)
	if q.Get("app_id") != testAppID || q.Get("track_id") != "12345" {
		t.Fatalf("query = %v, want app_id and track_id", q)
	}
	if got.Service != "qobuz" || got.ContentType != models.ContentTypeTrack || got.ID != "12345" {
		t.Fatalf("service/type/id: %q %q %q", got.Service, got.ContentType, got.ID)
	}
	if got.URL != "https://open.qobuz.com/track/12345" || got.Title != "Nightcall" {
		t.Fatalf("url/title: %q %q", got.URL, got.Title)
	}
	if len(got.Artists) != 1 || got.Artists[0] != "Kavinsky" {
		t.Fatalf("artists: %v", got.Artists)
	}
	if deref(got.Album) != "OutRun" || deref(got.DurationMS) != 257000 || deref(got.ISRC) != "FR6V81200001" {
		t.Fatalf("album/duration/isrc: %v %v %v", deref(got.Album), deref(got.DurationMS), deref(got.ISRC))
	}
	if got.Artwork != "https://static.qobuz.com/c_600.jpg" || deref(got.AlbumURL) != "https://open.qobuz.com/album/0060254728859" {
		t.Fatalf("artwork/album url: %q %v", got.Artwork, deref(got.AlbumURL))
	}
	if got.UPC != nil || got.PreviewURL != nil {
		t.Fatalf("upc/preview must be nil: %v %v", deref(got.UPC), deref(got.PreviewURL))
	}
}

func TestResolveTrackFallsBackToAlbumArtistAndTruncatesFloatDuration(t *testing.T) {
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /track/get": respond(`{"id": 7, "title": "Solo", "duration": 257.9, "album": {"id": "x1", "artist": {"name": "  Album Artist "}}}`),
	})

	got, err := a.Resolve(context.Background(), parsed(models.ContentTypeTrack, "7"))
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if len(got.Artists) != 1 || got.Artists[0] != "Album Artist" {
		t.Fatalf("artists: %q", got.Artists)
	}
	if deref(got.DurationMS) != 257000 {
		t.Fatalf("duration = %v, want 257000", deref(got.DurationMS))
	}
}

func TestResolveTrackWithoutOptionalFields(t *testing.T) {
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /track/get": respond(`{"id": 1, "title": "Bare"}`),
	})

	got, err := a.Resolve(context.Background(), parsed(models.ContentTypeTrack, "1"))
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if len(got.Artists) != 0 || got.Album != nil || got.DurationMS != nil || got.ISRC != nil || got.AlbumURL != nil || got.Artwork != "" {
		t.Fatalf("optional fields must be empty: %+v", got)
	}
}

func TestResolveTrackImagePreference(t *testing.T) {
	tests := []struct {
		name  string
		image string
		want  string
	}{
		{"large wins", `{"large": "L", "medium": "M", "small": "S", "thumbnail": "T"}`, "L"},
		{"medium after large", `{"large": "", "medium": "M", "small": "S", "thumbnail": "T"}`, "M"},
		{"small after medium", `{"small": "S", "thumbnail": "T"}`, "S"},
		{"thumbnail last", `{"large": null, "thumbnail": "T"}`, "T"},
		{"none", `{}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
				"GET /track/get": respond(`{"id": 1, "title": "x", "album": {"image": ` + tt.image + `}}`),
			})
			got, err := a.Resolve(context.Background(), parsed(models.ContentTypeTrack, "1"))
			if err != nil || got == nil {
				t.Fatalf("Resolve = %v, %v", got, err)
			}
			if got.Artwork != tt.want {
				t.Fatalf("artwork = %q, want %q", got.Artwork, tt.want)
			}
		})
	}
}

func TestResolveAlbum(t *testing.T) {
	var rec recorder
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /album/get": rec.wrap(respond(albumJSON)),
	})

	got, err := a.Resolve(context.Background(), parsed(models.ContentTypeAlbum, "0060254728859"))
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	q := rec.only(t)
	if q.Get("app_id") != testAppID || q.Get("album_id") != "0060254728859" {
		t.Fatalf("query = %v, want app_id and album_id", q)
	}
	if got.ContentType != models.ContentTypeAlbum || got.ID != "0060254728859" || got.URL != "https://open.qobuz.com/album/0060254728859" || got.Title != "OutRun" {
		t.Fatalf("type/id/url/title: %q %q %q %q", got.ContentType, got.ID, got.URL, got.Title)
	}
	if len(got.Artists) != 1 || got.Artists[0] != "Kavinsky" {
		t.Fatalf("artists: %v", got.Artists)
	}
	if deref(got.UPC) != "0060254728859" || got.Artwork != "https://static.qobuz.com/c_600.jpg" {
		t.Fatalf("upc/artwork: %v %q", deref(got.UPC), got.Artwork)
	}
	if got.Album != nil || got.DurationMS != nil || got.ISRC != nil || got.AlbumURL != nil {
		t.Fatalf("album must leave track-only fields nil: %+v", got)
	}
}

func TestResolveAlbumWithAlphanumericID(t *testing.T) {
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /album/get": respond(`{"id": "abc123xyz", "title": "Streaming Only"}`),
	})

	got, err := a.Resolve(context.Background(), parsed(models.ContentTypeAlbum, "abc123xyz"))
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if got.ID != "abc123xyz" || got.URL != "https://open.qobuz.com/album/abc123xyz" || got.UPC != nil || len(got.Artists) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestResolveArtist(t *testing.T) {
	var rec recorder
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /artist/get": rec.wrap(respond(artistJSON)),
	})

	got, err := a.Resolve(context.Background(), parsed(models.ContentTypeArtist, "99"))
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	q := rec.only(t)
	if q.Get("app_id") != testAppID || q.Get("artist_id") != "99" {
		t.Fatalf("query = %v, want app_id and artist_id", q)
	}
	if got.ContentType != models.ContentTypeArtist || got.ID != "99" || got.URL != "https://open.qobuz.com/artist/99" {
		t.Fatalf("type/id/url: %q %q %q", got.ContentType, got.ID, got.URL)
	}
	if got.Title != "Kavinsky" || len(got.Artists) != 1 || got.Artists[0] != "Kavinsky" || got.Artwork != "https://static.qobuz.com/a_600.jpg" {
		t.Fatalf("title/artists/artwork: %q %v %q", got.Title, got.Artists, got.Artwork)
	}
}

func TestResolveWithoutIDReturnsNil(t *testing.T) {
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /track/get":  respond(`{"status": "error", "message": "no track"}`),
		"GET /album/get":  respond(`{}`),
		"GET /artist/get": respond(`[]`),
	})

	for _, typ := range []models.ContentType{models.ContentTypeTrack, models.ContentTypeAlbum, models.ContentTypeArtist} {
		got, err := a.Resolve(context.Background(), parsed(typ, "1"))
		if got != nil || err != nil {
			t.Errorf("%s: missing id must be (nil, nil), got (%v, %v)", typ, got, err)
		}
	}
}

func TestResolveNotFoundReturnsNil(t *testing.T) {
	var logs bytes.Buffer
	a := newFakeQobuz(t, slog.New(slog.NewJSONHandler(&logs, nil)), map[string]http.HandlerFunc{
		"GET /track/get":  http.NotFound,
		"GET /album/get":  http.NotFound,
		"GET /artist/get": http.NotFound,
	})

	for _, typ := range []models.ContentType{models.ContentTypeTrack, models.ContentTypeAlbum, models.ContentTypeArtist} {
		got, err := a.Resolve(context.Background(), parsed(typ, "missing"))
		if got != nil || err != nil {
			t.Errorf("%s: 404 must be (nil, nil), got (%v, %v)", typ, got, err)
		}
	}
	if logs.Len() != 0 {
		t.Fatalf("404 must not log warnings, got:\n%s", logs.String())
	}
}

func TestResolveServerErrorReturnsAdapterErrorAndLogsBody(t *testing.T) {
	var logs bytes.Buffer
	a := newFakeQobuz(t, slog.New(slog.NewJSONHandler(&logs, nil)), map[string]http.HandlerFunc{
		"GET /track/get": func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "upstream down", http.StatusInternalServerError)
		},
	})

	_, err := a.Resolve(context.Background(), parsed(models.ContentTypeTrack, "1"))
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) || adapterErr.Service != "qobuz" || adapterErr.Message != "GET /track/get: 500" {
		t.Fatalf("got %v, want AdapterError for 500", err)
	}
	if strings.Contains(adapterErr.Message, "upstream down") {
		t.Fatal("response body must stay out of AdapterError")
	}
	if !strings.Contains(logs.String(), "upstream down") || !strings.Contains(logs.String(), `"service":"qobuz"`) {
		t.Fatalf("log line must carry the body and service:\n%s", logs.String())
	}
}

func TestResolveLogsOnlyFirst500BytesOfBody(t *testing.T) {
	var logs bytes.Buffer
	a := newFakeQobuz(t, slog.New(slog.NewJSONHandler(&logs, nil)), map[string]http.HandlerFunc{
		"GET /track/get": func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, strings.Repeat("a", 500)+"TAIL", http.StatusBadGateway)
		},
	})

	if _, err := a.Resolve(context.Background(), parsed(models.ContentTypeTrack, "1")); err == nil {
		t.Fatal("want error")
	}
	if strings.Contains(logs.String(), "TAIL") {
		t.Fatalf("log must cut the body at 500 bytes:\n%s", logs.String())
	}
}

func TestResolveNonJSONResponseReturnsAdapterError(t *testing.T) {
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /album/get": respond(`<html>maintenance</html>`),
	})

	_, err := a.Resolve(context.Background(), parsed(models.ContentTypeAlbum, "1"))
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) || adapterErr.Service != "qobuz" || adapterErr.Message != "GET /album/get: non-JSON response" {
		t.Fatalf("got %v, want AdapterError for non-JSON response", err)
	}
}

func TestResolveTransportErrorIsWrapped(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	a := New(srv.Client(), testAppID, slog.New(slog.DiscardHandler))
	a.apiBase = srv.URL
	srv.Close()

	_, err := a.Resolve(context.Background(), parsed(models.ContentTypeTrack, "1"))
	var adapterErr *adapters.AdapterError
	if err == nil || errors.As(err, &adapterErr) || !strings.HasPrefix(err.Error(), "qobuz: GET /track/get: ") {
		t.Fatalf("got %v, want wrapped transport error", err)
	}
	if strings.Contains(err.Error(), testAppID) {
		t.Fatalf("transport error leaks the app ID: %v", err)
	}
}

func TestIDDecoding(t *testing.T) {
	tests := []struct {
		json    string
		want    id
		wantErr bool
	}{
		{`12345`, "12345", false},
		{`"0060254728859"`, "0060254728859", false},
		{`"abc123xyz"`, "abc123xyz", false},
		{`1.2345e4`, "12345", false},
		{`12345.0`, "12345", false},
		{`1234567890123`, "1234567890123", false},
		{`null`, "", false},
		{`true`, "", true},
		{`{}`, "", true},
	}
	for _, tt := range tests {
		var got id
		err := json.Unmarshal([]byte(tt.json), &got)
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("Unmarshal(%s) = %q, %v; want %q, error=%v", tt.json, got, err, tt.want, tt.wantErr)
		}
	}
}

func TestSearchTrackByISRC(t *testing.T) {
	var rec recorder
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /catalog/search": rec.wrap(respond(`{"tracks": {"items": [
		  {"id": 1, "isrc": "FR6V81200002"},
		  {"id": 12345, "isrc": "FR6V81200001"}
		]}}`)),
	})
	isrc := "FR6V81200001"
	meta := models.ResolvedContent{Title: "Nightcall", Artists: []string{"Kavinsky"}, ISRC: &isrc}

	hits, err := a.Search(context.Background(), meta, models.ContentTypeTrack)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Service != "qobuz" || hits[0].ID != "12345" ||
		hits[0].URL != "https://open.qobuz.com/track/12345" || hits[0].Match != models.MatchISRC || hits[0].Confidence != 1.0 {
		t.Fatalf("hits: %+v", hits)
	}
	q := rec.only(t)
	if q.Get("query") != isrc || q.Get("limit") != "3" || q.Get("app_id") != testAppID {
		t.Fatalf("query = %v, want ISRC, limit 3 and app_id", q)
	}
}

func TestSearchISRCMatchIsCaseInsensitive(t *testing.T) {
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /catalog/search": respond(`{"tracks": {"items": [{"id": 12345, "isrc": "fr6v81200001"}]}}`),
	})
	isrc := "FR6V81200001"
	meta := models.ResolvedContent{Title: "Nightcall", ISRC: &isrc}

	hits, err := a.Search(context.Background(), meta, models.ContentTypeTrack)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != "12345" || hits[0].Match != models.MatchISRC {
		t.Fatalf("hits: %+v", hits)
	}
}

func TestSearchISRCMissFallsBackToMetadata(t *testing.T) {
	var rec recorder
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /catalog/search": rec.wrap(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("query") == "FR6V81200001" {
				w.Write([]byte(`{"tracks": {"items": [{"id": 5, "isrc": "XX0000000000"}]}}`))
				return
			}
			w.Write([]byte(`{"tracks": {"items": [{"id": 12345, "isrc": "FR6V81200001"}]}}`))
		}),
	})
	isrc := "FR6V81200001"
	meta := models.ResolvedContent{Title: "Nightcall", Artists: []string{"Kavinsky", "Other"}, ISRC: &isrc}

	hits, err := a.Search(context.Background(), meta, models.ContentTypeTrack)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != "12345" || hits[0].Match != models.MatchMetadata || hits[0].Confidence != 0.0 {
		t.Fatalf("hits: %+v", hits)
	}
	queries := rec.all()
	if len(queries) != 2 || queries[0].Get("query") != isrc || queries[1].Get("query") != "Nightcall Kavinsky" || queries[1].Get("limit") != "3" {
		t.Fatalf("queries: %v, want ISRC then %q", queries, "Nightcall Kavinsky")
	}
}

func TestSearchISRCErrorDoesNotFallBackToMetadata(t *testing.T) {
	var rec recorder
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /catalog/search": rec.wrap(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "rate limited", http.StatusTooManyRequests)
		}),
	})
	isrc := "FR6V81200001"
	meta := models.ResolvedContent{Title: "Nightcall", Artists: []string{"Kavinsky"}, ISRC: &isrc}

	_, err := a.Search(context.Background(), meta, models.ContentTypeTrack)
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) || adapterErr.Message != "GET /catalog/search: 429" {
		t.Fatalf("got %v, want AdapterError for 429", err)
	}
	if n := len(rec.all()); n != 1 {
		t.Fatalf("metadata search must not run after a real ISRC error, got %d requests", n)
	}
}

func TestSearchAlbumByUPC(t *testing.T) {
	var rec recorder
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /catalog/search": rec.wrap(respond(`{"albums": {"items": [
		  {"id": "other", "upc": "0000000000000"},
		  {"id": "0060254728859", "upc": "0060254728859"}
		]}}`)),
	})
	upc := "0060254728859"
	meta := models.ResolvedContent{Title: "OutRun", Artists: []string{"Kavinsky"}, UPC: &upc}

	hits, err := a.Search(context.Background(), meta, models.ContentTypeAlbum)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != "0060254728859" || hits[0].URL != "https://open.qobuz.com/album/0060254728859" ||
		hits[0].Match != models.MatchUPC || hits[0].Confidence != 1.0 {
		t.Fatalf("hits: %+v", hits)
	}
	if q := rec.only(t); q.Get("query") != upc || q.Get("limit") != "3" {
		t.Fatalf("query = %v, want UPC and limit 3", q)
	}
}

func TestSearchUPCMismatchFallsBackToMetadata(t *testing.T) {
	var rec recorder
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /catalog/search": rec.wrap(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("query") == "0060254728859" {
				w.Write([]byte(`{"albums": {"items": [{"id": "close", "upc": "0060254728850"}]}}`))
				return
			}
			w.Write([]byte(`{"albums": {"items": [{"id": "0060254728859", "upc": "0060254728859"}]}}`))
		}),
	})
	upc := "0060254728859"
	meta := models.ResolvedContent{Title: "OutRun", Artists: []string{"Kavinsky"}, UPC: &upc}

	hits, err := a.Search(context.Background(), meta, models.ContentTypeAlbum)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != "0060254728859" || hits[0].Match != models.MatchMetadata || hits[0].Confidence != 0.0 {
		t.Fatalf("hits: %+v", hits)
	}
	queries := rec.all()
	if len(queries) != 2 || queries[1].Get("query") != "OutRun Kavinsky" {
		t.Fatalf("queries: %v, want UPC then %q", queries, "OutRun Kavinsky")
	}
}

func TestSearchUPCErrorDoesNotFallBackToMetadata(t *testing.T) {
	var rec recorder
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /catalog/search": rec.wrap(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "boom", http.StatusInternalServerError)
		}),
	})
	upc := "0060254728859"
	meta := models.ResolvedContent{Title: "OutRun", UPC: &upc}

	_, err := a.Search(context.Background(), meta, models.ContentTypeAlbum)
	if _, ok := errors.AsType[*adapters.AdapterError](err); !ok {
		t.Fatalf("got %v, want AdapterError", err)
	}
	if n := len(rec.all()); n != 1 {
		t.Fatalf("metadata search must not run after a real UPC error, got %d requests", n)
	}
}

func TestSearchArtistSkipsCodeLookups(t *testing.T) {
	var rec recorder
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /catalog/search": rec.wrap(respond(`{}`)),
	})
	code := "0060254728859"
	meta := models.ResolvedContent{Title: "Title", ISRC: &code, UPC: &code}

	if _, err := a.Search(context.Background(), meta, models.ContentTypeArtist); err != nil {
		t.Fatal(err)
	}
	if q := rec.only(t); q.Get("query") != "Title" {
		t.Fatalf("artist search must go straight to metadata, got %v", q)
	}
}

func TestSearchMetadataLimitsToThreeAndSkipsItemsWithoutID(t *testing.T) {
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /catalog/search": respond(`{"tracks": {"items": [
		  {"id": 1}, {"title": "no id"}, {"id": 3}, {"id": 4}, {"id": 5}
		]}}`),
	})

	hits, err := a.Search(context.Background(), models.ResolvedContent{Title: "Many"}, models.ContentTypeTrack)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 || hits[0].ID != "1" || hits[1].ID != "3" {
		t.Fatalf("want ids [1 3] (first three items, id-less skipped), got %+v", hits)
	}
	if hits[0].URL != "https://open.qobuz.com/track/1" || hits[0].Match != models.MatchMetadata || hits[0].Confidence != 0.0 {
		t.Fatalf("hit: %+v", hits[0])
	}
}

func TestSearchMetadataUsesMatchingBucket(t *testing.T) {
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /catalog/search": respond(`{
		  "albums": {"items": [{"id": "a1"}]},
		  "tracks": {"items": [{"id": 2}]},
		  "artists": {"items": [{"id": 3}]}
		}`),
	})
	meta := models.ResolvedContent{Title: "T", Artists: []string{"A"}}

	for typ, want := range map[models.ContentType]string{
		models.ContentTypeAlbum:  "https://open.qobuz.com/album/a1",
		models.ContentTypeTrack:  "https://open.qobuz.com/track/2",
		models.ContentTypeArtist: "https://open.qobuz.com/artist/3",
	} {
		hits, err := a.Search(context.Background(), meta, typ)
		if err != nil {
			t.Fatal(err)
		}
		if len(hits) != 1 || hits[0].URL != want {
			t.Errorf("%s: hits %+v, want url %s", typ, hits, want)
		}
	}
}

func TestSearchArtistQueryUsesTitleOnly(t *testing.T) {
	var rec recorder
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /catalog/search": rec.wrap(respond(`{"artists": {"items": [{"id": 99}]}}`)),
	})
	meta := models.ResolvedContent{Title: "Kavinsky", Artists: []string{"Kavinsky"}}

	hits, err := a.Search(context.Background(), meta, models.ContentTypeArtist)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != "99" || hits[0].Match != models.MatchMetadata {
		t.Fatalf("hits: %+v", hits)
	}
	if q := rec.only(t); q.Get("query") != "Kavinsky" {
		t.Fatalf("query = %q, want %q", q.Get("query"), "Kavinsky")
	}
}

func TestSearchQueryWithoutArtistsUsesTitleOnly(t *testing.T) {
	var rec recorder
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /catalog/search": rec.wrap(respond(`{}`)),
	})

	if _, err := a.Search(context.Background(), models.ResolvedContent{Title: "Nightcall"}, models.ContentTypeTrack); err != nil {
		t.Fatal(err)
	}
	if q := rec.only(t); q.Get("query") != "Nightcall" {
		t.Fatalf("query = %q, want %q", q.Get("query"), "Nightcall")
	}
}

func TestSearchWithoutResults(t *testing.T) {
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /catalog/search": http.NotFound,
	})

	hits, err := a.Search(context.Background(), models.ResolvedContent{Title: "Nothing"}, models.ContentTypeAlbum)
	if err != nil || len(hits) != 0 {
		t.Fatalf("want empty hits and nil error, got %+v, %v", hits, err)
	}
}

func TestResolveThenSearchRoundTrip(t *testing.T) {
	a := newFakeQobuz(t, nil, map[string]http.HandlerFunc{
		"GET /track/get": respond(`{
		  "id": 999,
		  "title": "Nightcall",
		  "duration": 258,
		  "isrc": "FRUM71000123",
		  "performer": {"name": "Kavinsky"},
		  "album": {"id": "alb1", "title": "OutRun", "image": {"large": "https://static.qobuz.com/img.jpg"}}
		}`),
		"GET /catalog/search": respond(`{"tracks": {"items": [{"id": 999, "isrc": "FRUM71000123"}]}}`),
	})

	resolved, err := a.Resolve(context.Background(), parsed(models.ContentTypeTrack, "999"))
	if err != nil || resolved == nil {
		t.Fatalf("Resolve = %v, %v", resolved, err)
	}
	if deref(resolved.ISRC) != "FRUM71000123" || deref(resolved.DurationMS) != 258000 {
		t.Fatalf("isrc/duration: %v %v", deref(resolved.ISRC), deref(resolved.DurationMS))
	}
	if resolved.Artwork != "https://static.qobuz.com/img.jpg" || deref(resolved.AlbumURL) != "https://open.qobuz.com/album/alb1" {
		t.Fatalf("artwork/album url: %q %v", resolved.Artwork, deref(resolved.AlbumURL))
	}

	hits, err := a.Search(context.Background(), *resolved, models.ContentTypeTrack)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != "999" || hits[0].Match != models.MatchISRC {
		t.Fatalf("hits: %+v", hits)
	}
}
