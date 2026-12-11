package spotify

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

type fakeSpotify struct {
	*httptest.Server
	tokenCalls atomic.Int32
}

func newFakeSpotify(t *testing.T, logger *slog.Logger, routes map[string]http.HandlerFunc) (*fakeSpotify, *Adapter) {
	t.Helper()
	f := &fakeSpotify{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		f.tokenCalls.Add(1)
		user, pass, ok := r.BasicAuth()
		if !ok || user != "id" || pass != "secret" {
			http.Error(w, "bad basic auth", http.StatusUnauthorized)
			return
		}
		if err := r.ParseForm(); err != nil || r.PostForm.Get("grant_type") != "client_credentials" {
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

	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	a := New(f.Client(), "id", "secret", logger)
	a.apiBase = f.URL
	a.tokenURL = f.URL + "/token"
	return f, a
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
  "id": "4uLU", "name": "Song", "duration_ms": 185000,
  "artists": [{"id": "a1", "name": "Band"}, {"id": "a2", "name": "Guest"}],
  "album": {"id": "al1", "name": "Record", "images": [{"url": "https://i/640.jpg"}, {"url": "https://i/300.jpg"}]},
  "external_ids": {"isrc": "DEABC1234567"},
  "external_urls": {"spotify": "https://open.spotify.com/track/4uLU"}
}`

func TestResolveTrack(t *testing.T) {
	f, a := newFakeSpotify(t, nil, map[string]http.HandlerFunc{
		"GET /tracks/4uLU": respond(trackJSON),
	})
	ctx := context.Background()

	got, err := a.Resolve(ctx, adapters.ParsedURL{Service: "spotify", Type: models.ContentTypeTrack, ID: "4uLU"})
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if got.Service != "spotify" || got.ContentType != models.ContentTypeTrack || got.ID != "4uLU" {
		t.Fatalf("service/type/id: %q %q %q", got.Service, got.ContentType, got.ID)
	}
	if got.URL != "https://open.spotify.com/track/4uLU" || got.Title != "Song" {
		t.Fatalf("url/title: %q %q", got.URL, got.Title)
	}
	if len(got.Artists) != 2 || got.Artists[0] != "Band" || got.Artists[1] != "Guest" {
		t.Fatalf("artists: %v", got.Artists)
	}
	if deref(got.Album) != "Record" || deref(got.DurationMS) != 185000 || deref(got.ISRC) != "DEABC1234567" {
		t.Fatalf("album/duration/isrc: %v %v %v", deref(got.Album), deref(got.DurationMS), deref(got.ISRC))
	}
	if got.Artwork != "https://i/640.jpg" || deref(got.AlbumURL) != "https://open.spotify.com/album/al1" {
		t.Fatalf("artwork/album url: %q %v", got.Artwork, deref(got.AlbumURL))
	}
	if got.UPC != nil {
		t.Fatalf("track must not carry a UPC: %v", deref(got.UPC))
	}

	if _, err := a.Resolve(ctx, adapters.ParsedURL{Type: models.ContentTypeTrack, ID: "4uLU"}); err != nil {
		t.Fatal(err)
	}
	if n := f.tokenCalls.Load(); n != 1 {
		t.Fatalf("token fetched %d times, want 1 (cached)", n)
	}
}

func TestResolveTrackWithoutOptionalFields(t *testing.T) {
	_, a := newFakeSpotify(t, nil, map[string]http.HandlerFunc{
		"GET /tracks/bare": respond(`{"id": "bare", "name": "Song", "duration_ms": 1000,
		  "artists": [], "album": {"name": "Record", "images": []},
		  "external_urls": {"spotify": "https://open.spotify.com/track/bare"}}`),
	})

	got, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeTrack, ID: "bare"})
	if err != nil {
		t.Fatal(err)
	}
	if got.ISRC != nil || got.AlbumURL != nil || got.Artwork != "" {
		t.Fatalf("isrc/album url/artwork must be empty: %v %v %q", deref(got.ISRC), deref(got.AlbumURL), got.Artwork)
	}
	if got.Artists == nil || len(got.Artists) != 0 {
		t.Fatalf("artists must be an empty, non-nil slice: %#v", got.Artists)
	}
}

func TestResolveAlbum(t *testing.T) {
	_, a := newFakeSpotify(t, nil, map[string]http.HandlerFunc{
		"GET /albums/al1": respond(`{"id": "al1", "name": "Record",
		  "artists": [{"id": "a1", "name": "Band"}],
		  "images": [{"url": "https://i/album.jpg"}],
		  "external_ids": {"upc": "0602445790074"},
		  "external_urls": {"spotify": "https://open.spotify.com/album/al1"}}`),
	})

	got, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeAlbum, ID: "al1"})
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if got.ContentType != models.ContentTypeAlbum || got.URL != "https://open.spotify.com/album/al1" || got.Title != "Record" {
		t.Fatalf("type/url/title: %q %q %q", got.ContentType, got.URL, got.Title)
	}
	if len(got.Artists) != 1 || got.Artists[0] != "Band" {
		t.Fatalf("artists: %v", got.Artists)
	}
	if deref(got.UPC) != "0602445790074" || got.Artwork != "https://i/album.jpg" {
		t.Fatalf("upc/artwork: %v %q", deref(got.UPC), got.Artwork)
	}
	if got.Album != nil || got.DurationMS != nil || got.ISRC != nil || got.AlbumURL != nil {
		t.Fatalf("album must leave track-only fields nil: %+v", got)
	}
}

func TestResolveArtist(t *testing.T) {
	_, a := newFakeSpotify(t, nil, map[string]http.HandlerFunc{
		"GET /artists/a1": respond(`{"id": "a1", "name": "Band",
		  "images": [{"url": "https://i/artist.jpg"}],
		  "external_urls": {"spotify": "https://open.spotify.com/artist/a1"}}`),
	})

	got, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeArtist, ID: "a1"})
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if got.ContentType != models.ContentTypeArtist || got.URL != "https://open.spotify.com/artist/a1" {
		t.Fatalf("type/url: %q %q", got.ContentType, got.URL)
	}
	if got.Title != "Band" {
		t.Fatalf("title = %q, want the artist name", got.Title)
	}
	if len(got.Artists) != 1 || got.Artists[0] != "Band" || got.Artwork != "https://i/artist.jpg" {
		t.Fatalf("artists/artwork: %v %q", got.Artists, got.Artwork)
	}
}

func TestResolveNotFound(t *testing.T) {
	_, a := newFakeSpotify(t, nil, map[string]http.HandlerFunc{})
	for _, typ := range []models.ContentType{models.ContentTypeTrack, models.ContentTypeAlbum, models.ContentTypeArtist} {
		got, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: typ, ID: "nope"})
		if got != nil || err != nil {
			t.Errorf("%s: 404 must be (nil, nil), got (%v, %v)", typ, got, err)
		}
	}
}

func TestServerErrorIsLoggedWithBody(t *testing.T) {
	var logs bytes.Buffer
	_, a := newFakeSpotify(t, slog.New(slog.NewJSONHandler(&logs, nil)), map[string]http.HandlerFunc{
		"GET /tracks/boom": func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, `{"error": {"status": 502, "message": "upstream down"}}`, http.StatusBadGateway)
		},
	})

	_, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeTrack, ID: "boom"})
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) || adapterErr.Message != "GET /tracks/boom: 502" {
		t.Fatalf("got %v, want AdapterError for 502", err)
	}
	if strings.Contains(adapterErr.Message, "upstream down") {
		t.Fatal("response body must stay out of the error, it reaches the frontend")
	}
	if !strings.Contains(logs.String(), "upstream down") || !strings.Contains(logs.String(), `"service":"spotify"`) {
		t.Fatalf("log line must carry the body and the service:\n%s", logs.String())
	}
}

func TestUnauthorizedDropsToken(t *testing.T) {
	var calls atomic.Int32
	f, a := newFakeSpotify(t, nil, map[string]http.HandlerFunc{
		"GET /tracks/4uLU": func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) == 1 {
				http.Error(w, "expired", http.StatusUnauthorized)
				return
			}
			w.Write([]byte(trackJSON))
		},
	})
	ctx := context.Background()

	if _, err := a.Resolve(ctx, adapters.ParsedURL{Type: models.ContentTypeTrack, ID: "4uLU"}); err == nil {
		t.Fatal("401 must surface as an error")
	}
	if _, err := a.Resolve(ctx, adapters.ParsedURL{Type: models.ContentTypeTrack, ID: "4uLU"}); err != nil {
		t.Fatalf("second call after 401: %v", err)
	}
	if n := f.tokenCalls.Load(); n != 2 {
		t.Fatalf("token fetched %d times, want 2 (refetch after 401)", n)
	}
}
