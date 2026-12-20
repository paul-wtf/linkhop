package soundcloud

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const clientID = "s3cr3t-cid"

func newFakeSoundCloud(t *testing.T, logger *slog.Logger, id string, routes map[string]http.HandlerFunc) *Adapter {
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
	a := New(srv.Client(), id, logger)
	a.oembedURL = srv.URL + "/oembed"
	a.apiBase = srv.URL
	return a
}

func respond(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }
}

func status(code int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(code)
		w.Write([]byte(body))
	}
}

func oembedBody(title, author string) string {
	return `{"title": "` + title + `", "author_name": "` + author + `", "thumbnail_url": "https://i1.sndcdn.com/art.jpg"}`
}

func collection(permalinks ...string) string {
	items := make([]string, len(permalinks))
	for i, p := range permalinks {
		items[i] = `{"permalink_url": "` + p + `"}`
	}
	return `{"collection": [` + strings.Join(items, ",") + `]}`
}

func parsedURL(typ models.ContentType, id string) adapters.ParsedURL {
	return adapters.ParsedURL{Service: "soundcloud", Type: typ, ID: id}
}

func resolveOK(t *testing.T, a *Adapter, p adapters.ParsedURL) *models.ResolvedContent {
	t.Helper()
	got, err := a.Resolve(context.Background(), p)
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	return got
}

func TestResolveTrack(t *testing.T) {
	var gotQuery url.Values
	a := newFakeSoundCloud(t, nil, "", map[string]http.HandlerFunc{
		"GET /oembed": func(w http.ResponseWriter, r *http.Request) {
			gotQuery = r.URL.Query()
			w.Write([]byte(oembedBody("Nightcall by Kavinsky", "Kavinsky")))
		},
	})

	got := resolveOK(t, a, parsedURL(models.ContentTypeTrack, "kavinsky/nightcall"))
	if got.Service != "soundcloud" || got.ContentType != models.ContentTypeTrack || got.ID != "kavinsky/nightcall" {
		t.Fatalf("service/type/id: %q %q %q", got.Service, got.ContentType, got.ID)
	}
	if got.URL != "https://soundcloud.com/kavinsky/nightcall" || got.Title != "Nightcall" {
		t.Fatalf("url/title: %q %q", got.URL, got.Title)
	}
	if len(got.Artists) != 1 || got.Artists[0] != "Kavinsky" {
		t.Fatalf("artists: %v", got.Artists)
	}
	if got.Artwork != "https://i1.sndcdn.com/art.jpg" {
		t.Fatalf("artwork: %q", got.Artwork)
	}
	if got.Album != nil || got.DurationMS != nil || got.ISRC != nil || got.UPC != nil || got.PreviewURL != nil || got.AlbumURL != nil {
		t.Fatalf("optional fields must be nil: %+v", got)
	}
	if gotQuery.Get("format") != "json" || gotQuery.Get("url") != "https://soundcloud.com/kavinsky/nightcall" {
		t.Fatalf("oembed query: %v", gotQuery)
	}
}

func TestResolveAlbumKeepsType(t *testing.T) {
	a := newFakeSoundCloud(t, nil, "", map[string]http.HandlerFunc{
		"GET /oembed": respond(oembedBody("OutRun by Kavinsky", "Kavinsky")),
	})

	got := resolveOK(t, a, parsedURL(models.ContentTypeAlbum, "kavinsky/sets/outrun"))
	if got.ContentType != models.ContentTypeAlbum || got.ID != "kavinsky/sets/outrun" || got.URL != "https://soundcloud.com/kavinsky/sets/outrun" {
		t.Fatalf("type/id/url: %q %q %q", got.ContentType, got.ID, got.URL)
	}
	if got.Title != "OutRun" || len(got.Artists) != 1 || got.Artists[0] != "Kavinsky" {
		t.Fatalf("title/artists: %q %v", got.Title, got.Artists)
	}
}

func TestResolveArtist(t *testing.T) {
	a := newFakeSoundCloud(t, nil, "", map[string]http.HandlerFunc{
		"GET /oembed": respond(oembedBody("Kavinsky", "Kavinsky")),
	})

	got := resolveOK(t, a, parsedURL(models.ContentTypeArtist, "kavinsky"))
	if got.ContentType != models.ContentTypeArtist || got.URL != "https://soundcloud.com/kavinsky" || got.Title != "Kavinsky" {
		t.Fatalf("type/url/title: %q %q %q", got.ContentType, got.URL, got.Title)
	}
	if len(got.Artists) != 1 || got.Artists[0] != "Kavinsky" {
		t.Fatalf("artists: %v", got.Artists)
	}
}

func TestResolveArtistNameFallsBackToTitle(t *testing.T) {
	a := newFakeSoundCloud(t, nil, "", map[string]http.HandlerFunc{
		"GET /oembed": respond(oembedBody("Kavinsky Official", "")),
	})

	got := resolveOK(t, a, parsedURL(models.ContentTypeArtist, "kavinsky"))
	if got.Title != "Kavinsky Official" || len(got.Artists) != 1 || got.Artists[0] != "Kavinsky Official" {
		t.Fatalf("title/artists: %q %v", got.Title, got.Artists)
	}
}

func TestResolveArtistPrefersAuthorOverTitle(t *testing.T) {
	a := newFakeSoundCloud(t, nil, "", map[string]http.HandlerFunc{
		"GET /oembed": respond(oembedBody("Kavinsky | Free Listening", "Kavinsky")),
	})

	got := resolveOK(t, a, parsedURL(models.ContentTypeArtist, "kavinsky"))
	if got.Title != "Kavinsky" {
		t.Fatalf("title: %q", got.Title)
	}
}

func TestResolveStripsAuthorSuffix(t *testing.T) {
	tests := []struct {
		name, title, author, want string
		wantArtists               int
	}{
		{"plain", "Nightcall by Kavinsky", "Kavinsky", "Nightcall", 1},
		{"case-insensitive", "Nightcall BY KAVINSKY", "Kavinsky", "Nightcall", 1},
		{"author in lower case", "Nightcall by kavinsky", "Kavinsky", "Nightcall", 1},
		{"other author is kept", "Nightcall by Someone Else", "Kavinsky", "Nightcall by Someone Else", 1},
		{"suffix in the middle is kept", "Nightcall by Kavinsky (Remix)", "Kavinsky", "Nightcall by Kavinsky (Remix)", 1},
		{"no author", "Nightcall by Kavinsky", "", "Nightcall by Kavinsky", 0},
		{"title is the author only", "Kavinsky", "Kavinsky", "Kavinsky", 1},
		{"no space before by", "Standby Kavinsky", "Kavinsky", "Standby Kavinsky", 1},
		{"trailing whitespace trimmed", "  Nightcall by Kavinsky  ", "Kavinsky", "Nightcall", 1},
		{"head is trimmed", "Night  call   by Kavinsky", "Kavinsky", "Night  call", 1},
		{"author only, no title", "", "Kavinsky", "", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := newFakeSoundCloud(t, nil, "", map[string]http.HandlerFunc{
				"GET /oembed": respond(oembedBody(tt.title, tt.author)),
			})
			got := resolveOK(t, a, parsedURL(models.ContentTypeTrack, "kavinsky/nightcall"))
			if got.Title != tt.want || len(got.Artists) != tt.wantArtists {
				t.Fatalf("title/artists = %q %v, want %q with %d artists", got.Title, got.Artists, tt.want, tt.wantArtists)
			}
		})
	}
}

func TestStripAuthorSuffixKeepsTitleWhenNothingRemains(t *testing.T) {
	for _, title := range []string{" by Kavinsky", "  BY kavinsky"} {
		if got := stripAuthorSuffix(title, "Kavinsky"); got != title {
			t.Fatalf("stripAuthorSuffix(%q) = %q, want the raw title", title, got)
		}
	}
}

func TestResolveNotFound(t *testing.T) {
	var logs bytes.Buffer
	a := newFakeSoundCloud(t, slog.New(slog.NewJSONHandler(&logs, nil)), "", map[string]http.HandlerFunc{
		"GET /oembed": status(http.StatusNotFound, "Not Found"),
	})

	got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeTrack, "kavinsky/gone"))
	if err != nil || got != nil {
		t.Fatalf("Resolve = %v, %v; want nil, nil", got, err)
	}
	if logs.Len() != 0 {
		t.Fatalf("404 must not log warnings, got:\n%s", logs.String())
	}
}

func TestResolveBothFieldsEmpty(t *testing.T) {
	for name, body := range map[string]string{
		"empty strings": oembedBody("", ""),
		"whitespace":    oembedBody("  ", " "),
		"null":          `{"title": null, "author_name": null}`,
		"missing":       `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			a := newFakeSoundCloud(t, nil, "", map[string]http.HandlerFunc{"GET /oembed": respond(body)})
			got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeTrack, "kavinsky/nightcall"))
			if err != nil || got != nil {
				t.Fatalf("Resolve = %v, %v; want nil, nil", got, err)
			}
		})
	}
}

func TestResolveWithoutThumbnail(t *testing.T) {
	a := newFakeSoundCloud(t, nil, "", map[string]http.HandlerFunc{
		"GET /oembed": respond(`{"title": "Nightcall", "author_name": "Kavinsky", "thumbnail_url": null}`),
	})
	if got := resolveOK(t, a, parsedURL(models.ContentTypeTrack, "kavinsky/nightcall")); got.Artwork != "" {
		t.Fatalf("artwork: %q", got.Artwork)
	}
}

func TestResolveServerErrorLogsBodyAndKeepsItOutOfTheMessage(t *testing.T) {
	var logs bytes.Buffer
	a := newFakeSoundCloud(t, slog.New(slog.NewJSONHandler(&logs, nil)), "", map[string]http.HandlerFunc{
		"GET /oembed": status(http.StatusInternalServerError, "upstream down"),
	})

	got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeTrack, "kavinsky/nightcall"))
	var ae *adapters.AdapterError
	if got != nil || !errors.As(err, &ae) {
		t.Fatalf("Resolve = %v, %v; want AdapterError", got, err)
	}
	if ae.Service != "soundcloud" || ae.Message != "oembed HTTP 500" {
		t.Fatalf("error: %+v", ae)
	}
	if strings.Contains(err.Error(), "upstream down") {
		t.Fatalf("body leaked into the error: %v", err)
	}
	for _, want := range []string{"upstream down", `"service":"soundcloud"`, `"status_code":500`, `"request":"GET /oembed"`} {
		if !strings.Contains(logs.String(), want) {
			t.Fatalf("log line lacks %s:\n%s", want, logs.String())
		}
	}
}

func TestFailureLogCutsLongBodies(t *testing.T) {
	var logs bytes.Buffer
	a := newFakeSoundCloud(t, slog.New(slog.NewJSONHandler(&logs, nil)), "", map[string]http.HandlerFunc{
		"GET /oembed": status(http.StatusBadGateway, strings.Repeat("x", 600)+"TAIL"),
	})

	a.Resolve(context.Background(), parsedURL(models.ContentTypeTrack, "kavinsky/nightcall"))
	if !strings.Contains(logs.String(), strings.Repeat("x", logBodyLimit)) || strings.Contains(logs.String(), strings.Repeat("x", logBodyLimit+1)) || strings.Contains(logs.String(), "TAIL") {
		t.Fatalf("body must be cut at %d bytes:\n%s", logBodyLimit, logs.String())
	}
}

func TestResolveNonJSON(t *testing.T) {
	a := newFakeSoundCloud(t, nil, "", map[string]http.HandlerFunc{
		"GET /oembed": respond("<html>nope</html>"),
	})

	got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeTrack, "kavinsky/nightcall"))
	var ae *adapters.AdapterError
	if got != nil || !errors.As(err, &ae) || ae.Message != "oembed returned non-JSON" {
		t.Fatalf("Resolve = %v, %v; want non-JSON AdapterError", got, err)
	}
}

func TestResolveTransportError(t *testing.T) {
	a := newFakeSoundCloud(t, nil, "", nil)
	a.oembedURL = "http://127.0.0.1:1/oembed"

	got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeTrack, "kavinsky/nightcall"))
	var ae *adapters.AdapterError
	if got != nil || !errors.As(err, &ae) || !strings.HasPrefix(ae.Message, "oembed failed: ") {
		t.Fatalf("Resolve = %v, %v; want oembed failed AdapterError", got, err)
	}
}

func searchMeta() models.ResolvedContent {
	return models.ResolvedContent{
		Service:     "soundcloud",
		ContentType: models.ContentTypeTrack,
		ID:          "kavinsky/nightcall",
		Title:       "Nightcall",
		Artists:     []string{"Kavinsky"},
	}
}

func TestSearchTrack(t *testing.T) {
	var gotQuery url.Values
	a := newFakeSoundCloud(t, nil, clientID, map[string]http.HandlerFunc{
		"GET /search/tracks": func(w http.ResponseWriter, r *http.Request) {
			gotQuery = r.URL.Query()
			w.Write([]byte(collection("https://soundcloud.com/kavinsky/nightcall")))
		},
	})

	hits, err := a.Search(context.Background(), searchMeta(), models.ContentTypeTrack)
	if err != nil || len(hits) != 1 {
		t.Fatalf("Search = %v, %v", hits, err)
	}
	h := hits[0]
	if h.Service != "soundcloud" || h.ID != "kavinsky/nightcall" || h.URL != "https://soundcloud.com/kavinsky/nightcall" {
		t.Fatalf("hit: %+v", h)
	}
	if h.Confidence != 0 || h.Match != models.MatchMetadata || h.PreviewURL != nil {
		t.Fatalf("confidence/match/preview: %v %q %v", h.Confidence, h.Match, h.PreviewURL)
	}
	if gotQuery.Get("q") != "Nightcall Kavinsky" || gotQuery.Get("client_id") != clientID || gotQuery.Get("limit") != "3" {
		t.Fatalf("query: %v", gotQuery)
	}
}

func TestSearchPathAndPermalinkByTarget(t *testing.T) {
	tests := []struct {
		target    models.ContentType
		path      string
		permalink string
		wantID    string
	}{
		{models.ContentTypeTrack, "/search/tracks", "https://soundcloud.com/kavinsky/nightcall", "kavinsky/nightcall"},
		{models.ContentTypeAlbum, "/search/playlists", "https://soundcloud.com/kavinsky/sets/outrun", "kavinsky/sets/outrun"},
		{models.ContentTypeArtist, "/search/users", "https://soundcloud.com/kavinsky", "kavinsky"},
	}
	for _, tt := range tests {
		t.Run(string(tt.target), func(t *testing.T) {
			a := newFakeSoundCloud(t, nil, clientID, map[string]http.HandlerFunc{
				"GET " + tt.path: respond(collection(tt.permalink)),
			})
			hits, err := a.Search(context.Background(), searchMeta(), tt.target)
			if err != nil || len(hits) != 1 || hits[0].ID != tt.wantID || hits[0].URL != tt.permalink {
				t.Fatalf("Search = %+v, %v", hits, err)
			}
		})
	}
}

func TestSearchArtistUsesTitleOnly(t *testing.T) {
	var gotQ string
	a := newFakeSoundCloud(t, nil, clientID, map[string]http.HandlerFunc{
		"GET /search/users": func(w http.ResponseWriter, r *http.Request) {
			gotQ = r.URL.Query().Get("q")
			w.Write([]byte(collection()))
		},
	})

	meta := searchMeta()
	meta.ContentType = models.ContentTypeArtist
	meta.Title = "Kavinsky"
	if _, err := a.Search(context.Background(), meta, models.ContentTypeArtist); err != nil {
		t.Fatal(err)
	}
	if gotQ != "Kavinsky" {
		t.Fatalf("q = %q, want title only", gotQ)
	}
}

func TestSearchArtistTargetIgnoresArtistsOfSource(t *testing.T) {
	var gotQ string
	a := newFakeSoundCloud(t, nil, clientID, map[string]http.HandlerFunc{
		"GET /search/users": func(w http.ResponseWriter, r *http.Request) {
			gotQ = r.URL.Query().Get("q")
			w.Write([]byte(collection()))
		},
	})

	if _, err := a.Search(context.Background(), searchMeta(), models.ContentTypeArtist); err != nil {
		t.Fatal(err)
	}
	if gotQ != "Nightcall" {
		t.Fatalf("q = %q, want title only even though the source has artists", gotQ)
	}
}

func TestSearchWithoutArtistsUsesTitleOnly(t *testing.T) {
	var gotQ string
	a := newFakeSoundCloud(t, nil, clientID, map[string]http.HandlerFunc{
		"GET /search/tracks": func(w http.ResponseWriter, r *http.Request) {
			gotQ = r.URL.Query().Get("q")
			w.Write([]byte(collection()))
		},
	})

	meta := searchMeta()
	meta.Artists = nil
	if _, err := a.Search(context.Background(), meta, models.ContentTypeTrack); err != nil {
		t.Fatal(err)
	}
	if gotQ != "Nightcall" {
		t.Fatalf("q = %q, want title only", gotQ)
	}
}

func TestSearchWithoutClientIDMakesNoRequest(t *testing.T) {
	var calls atomic.Int32
	counted := func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Write([]byte(collection("https://soundcloud.com/kavinsky/nightcall")))
	}
	a := newFakeSoundCloud(t, nil, "", map[string]http.HandlerFunc{"/": counted})

	for _, target := range []models.ContentType{models.ContentTypeTrack, models.ContentTypeAlbum, models.ContentTypeArtist} {
		hits, err := a.Search(context.Background(), searchMeta(), target)
		if err != nil || len(hits) != 0 {
			t.Fatalf("Search(%s) = %v, %v; want no hits", target, hits, err)
		}
	}
	if n := calls.Load(); n != 0 {
		t.Fatalf("%d requests made without a client ID", n)
	}
}

func TestSearchUnknownTargetMakesNoRequest(t *testing.T) {
	var calls atomic.Int32
	a := newFakeSoundCloud(t, nil, clientID, map[string]http.HandlerFunc{
		"/": func(w http.ResponseWriter, r *http.Request) { calls.Add(1) },
	})

	hits, err := a.Search(context.Background(), searchMeta(), models.ContentType("podcast"))
	if err != nil || len(hits) != 0 || calls.Load() != 0 {
		t.Fatalf("Search = %v, %v, %d requests", hits, err, calls.Load())
	}
}

func TestSearchFiltersCollection(t *testing.T) {
	body := `{"collection": [
		{"permalink_url": "https://soundcloud.com/kavinsky/sets/outrun"},
		{"permalink_url": "https://example.com/kavinsky/nightcall"},
		{"title": "no permalink"},
		{"permalink_url": 42},
		{"permalink_url": null},
		"not an object",
		null,
		{"permalink_url": "https://soundcloud.com/discover"},
		{"permalink_url": "https://soundcloud.com/kavinsky/nightcall"},
		{"permalink_url": "https://soundcloud.com/other/nightcall-edit"}
	]}`
	a := newFakeSoundCloud(t, nil, clientID, map[string]http.HandlerFunc{
		"GET /search/tracks": respond(body),
	})

	hits, err := a.Search(context.Background(), searchMeta(), models.ContentTypeTrack)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, h := range hits {
		ids = append(ids, h.ID)
	}
	if strings.Join(ids, ",") != "kavinsky/nightcall,other/nightcall-edit" {
		t.Fatalf("ids = %v", ids)
	}
}

func TestSearchTrackPermalinkInPlaylistSearchIsDropped(t *testing.T) {
	a := newFakeSoundCloud(t, nil, clientID, map[string]http.HandlerFunc{
		"GET /search/playlists": respond(collection("https://soundcloud.com/kavinsky/nightcall")),
	})

	hits, err := a.Search(context.Background(), searchMeta(), models.ContentTypeAlbum)
	if err != nil || len(hits) != 0 {
		t.Fatalf("Search = %v, %v; want no hits", hits, err)
	}
}

func TestSearchCapsAtThree(t *testing.T) {
	a := newFakeSoundCloud(t, nil, clientID, map[string]http.HandlerFunc{
		"GET /search/tracks": respond(collection(
			"https://soundcloud.com/a/one",
			"https://soundcloud.com/b/two",
			"https://soundcloud.com/c/three",
			"https://soundcloud.com/d/four",
			"https://soundcloud.com/e/five",
		)),
	})

	hits, err := a.Search(context.Background(), searchMeta(), models.ContentTypeTrack)
	if err != nil || len(hits) != 3 {
		t.Fatalf("Search = %+v, %v; want 3 hits", hits, err)
	}
	if hits[0].ID != "a/one" || hits[2].ID != "c/three" {
		t.Fatalf("hits out of order: %+v", hits)
	}
}

func TestSearchCapCountsOnlyAcceptedItems(t *testing.T) {
	a := newFakeSoundCloud(t, nil, clientID, map[string]http.HandlerFunc{
		"GET /search/tracks": respond(collection(
			"https://example.com/x",
			"https://soundcloud.com/a/one",
			"https://soundcloud.com/b/sets/skip",
			"https://soundcloud.com/b/two",
			"https://soundcloud.com/c/three",
			"https://soundcloud.com/d/four",
		)),
	})

	hits, err := a.Search(context.Background(), searchMeta(), models.ContentTypeTrack)
	if err != nil || len(hits) != 3 || hits[2].ID != "c/three" {
		t.Fatalf("Search = %+v, %v", hits, err)
	}
}

func TestSearchTolerantOfOddShapes(t *testing.T) {
	for name, body := range map[string]string{
		"no collection":       `{}`,
		"null collection":     `{"collection": null}`,
		"collection not list": `{"collection": "x"}`,
		"top-level array":     `[{"permalink_url": "https://soundcloud.com/kavinsky/nightcall"}]`,
		"empty collection":    `{"collection": []}`,
	} {
		t.Run(name, func(t *testing.T) {
			a := newFakeSoundCloud(t, nil, clientID, map[string]http.HandlerFunc{"GET /search/tracks": respond(body)})
			hits, err := a.Search(context.Background(), searchMeta(), models.ContentTypeTrack)
			if err != nil || len(hits) != 0 {
				t.Fatalf("Search = %v, %v; want no hits", hits, err)
			}
		})
	}
}

func TestSearchServerError(t *testing.T) {
	var logs bytes.Buffer
	a := newFakeSoundCloud(t, slog.New(slog.NewJSONHandler(&logs, nil)), clientID, map[string]http.HandlerFunc{
		"GET /search/tracks": status(http.StatusInternalServerError, "upstream down"),
	})

	hits, err := a.Search(context.Background(), searchMeta(), models.ContentTypeTrack)
	var ae *adapters.AdapterError
	if hits != nil || !errors.As(err, &ae) {
		t.Fatalf("Search = %v, %v; want AdapterError", hits, err)
	}
	if ae.Service != "soundcloud" || ae.Message != "search HTTP 500" {
		t.Fatalf("error: %+v", ae)
	}
	if strings.Contains(err.Error(), "upstream down") {
		t.Fatalf("body leaked into the error: %v", err)
	}
	for _, want := range []string{"upstream down", `"service":"soundcloud"`, `"status_code":500`, `"request":"GET /search/tracks"`} {
		if !strings.Contains(logs.String(), want) {
			t.Fatalf("log line lacks %s:\n%s", want, logs.String())
		}
	}
	if strings.Contains(err.Error(), clientID) || strings.Contains(logs.String(), clientID) {
		t.Fatalf("client ID leaked:\nerror: %v\nlogs: %s", err, logs.String())
	}
}

func TestSearchServerErrorBodyEchoingClientIDIsRedacted(t *testing.T) {
	var logs bytes.Buffer
	a := newFakeSoundCloud(t, slog.New(slog.NewJSONHandler(&logs, nil)), clientID, map[string]http.HandlerFunc{
		"GET /search/tracks": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error": "invalid client_id ` + r.URL.Query().Get("client_id") + `"}`))
		},
	})

	if _, err := a.Search(context.Background(), searchMeta(), models.ContentTypeTrack); err == nil {
		t.Fatal("want error")
	}
	if strings.Contains(logs.String(), clientID) || !strings.Contains(logs.String(), "invalid client_id") {
		t.Fatalf("log must keep the body but not the client ID:\n%s", logs.String())
	}
}

func TestSearchNonJSON(t *testing.T) {
	a := newFakeSoundCloud(t, nil, clientID, map[string]http.HandlerFunc{
		"GET /search/tracks": respond("<html>nope</html>"),
	})

	hits, err := a.Search(context.Background(), searchMeta(), models.ContentTypeTrack)
	var ae *adapters.AdapterError
	if hits != nil || !errors.As(err, &ae) || ae.Message != "search returned non-JSON" {
		t.Fatalf("Search = %v, %v; want non-JSON AdapterError", hits, err)
	}
}

func TestSearchTransportErrorKeepsClientIDOut(t *testing.T) {
	var logs bytes.Buffer
	a := newFakeSoundCloud(t, slog.New(slog.NewJSONHandler(&logs, nil)), clientID, nil)
	a.apiBase = "http://127.0.0.1:1"

	hits, err := a.Search(context.Background(), searchMeta(), models.ContentTypeTrack)
	var ae *adapters.AdapterError
	if hits != nil || !errors.As(err, &ae) || !strings.HasPrefix(ae.Message, "search failed: ") {
		t.Fatalf("Search = %v, %v; want search failed AdapterError", hits, err)
	}
	if strings.Contains(err.Error(), clientID) || strings.Contains(err.Error(), "client_id") || strings.Contains(logs.String(), clientID) {
		t.Fatalf("client ID leaked:\nerror: %v\nlogs: %s", err, logs.String())
	}
}

func TestSearchTransportErrorAfterConnectKeepsClientIDOut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj, _ := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		conn.Close()
	}))
	t.Cleanup(srv.Close)

	a := New(srv.Client(), clientID, slog.New(slog.DiscardHandler))
	a.apiBase = srv.URL

	_, err := a.Search(context.Background(), searchMeta(), models.ContentTypeTrack)
	if err == nil || strings.Contains(err.Error(), clientID) {
		t.Fatalf("err = %v; want a failure without the client ID", err)
	}
}

func TestServiceIDAndCapabilities(t *testing.T) {
	a := New(http.DefaultClient, "", slog.New(slog.DiscardHandler))
	if a.ServiceID() != "soundcloud" {
		t.Fatalf("ServiceID = %q", a.ServiceID())
	}
	c := a.Capabilities()
	if !c.Track || !c.Album || !c.Artist {
		t.Fatalf("Capabilities = %+v", c)
	}
}
