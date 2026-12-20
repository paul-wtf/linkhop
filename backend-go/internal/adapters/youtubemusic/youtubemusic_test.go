package youtubemusic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const (
	browseID   = "MPREb_xYEfi0Jjf2p"
	playlistID = "OLAK5uy_kfP7kUsS6hmTXdnO5JlTVRSn-LLt1bqtM"
	channelID  = "UC3V5kzHK2r4rbbXlf4OpFmw"
)

type recorder struct {
	mu       sync.Mutex
	requests []recorded
}

type recorded struct {
	method, path, query string
	header              http.Header
	body                map[string]any
}

func (r *recorder) calls(path string) []recorded {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []recorded
	for _, req := range r.requests {
		if req.path == path {
			out = append(out, req)
		}
	}
	return out
}

func newFakeYTM(t *testing.T, logger *slog.Logger, routes map[string]http.HandlerFunc) (*Adapter, *recorder) {
	t.Helper()
	rec := &recorder{}
	mux := http.NewServeMux()
	for pattern, handler := range routes {
		mux.HandleFunc(pattern, handler)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Errorf("request body is not JSON: %v", err)
			}
		}
		rec.mu.Lock()
		rec.requests = append(rec.requests, recorded{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Clone(), body})
		rec.mu.Unlock()
		r.Body = io.NopCloser(bytes.NewReader(raw))
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	a := New(srv.Client(), logger)
	a.baseURL = srv.URL
	a.now = func() time.Time { return time.Date(2026, 12, 20, 18, 30, 0, 0, time.UTC) }
	return a, rec
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func respond(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }
}

func source(typ models.ContentType, title string, artists ...string) models.ResolvedContent {
	return models.ResolvedContent{Service: "spotify", ContentType: typ, ID: "x", Title: title, Artists: artists}
}

func TestResolveTrack(t *testing.T) {
	a, rec := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/player": respond(fixture(t, "player.json")),
	})

	got, err := a.Resolve(context.Background(), adapters.ParsedURL{Service: serviceID, Type: models.ContentTypeTrack, ID: "LfgNorryffc"})
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if got.Service != "youtube_music" || got.ContentType != models.ContentTypeTrack || got.ID != "LfgNorryffc" || got.Title != "Nightcall" {
		t.Fatalf("service/type/id/title: %q %q %q %q", got.Service, got.ContentType, got.ID, got.Title)
	}
	if len(got.Artists) != 1 || got.Artists[0] != "Kavinsky" {
		t.Fatalf("artists: %v", got.Artists)
	}
	if got.DurationMS == nil || *got.DurationMS != 257000 {
		t.Fatalf("duration: %v", got.DurationMS)
	}
	if got.URL != "https://music.youtube.com/watch?v=LfgNorryffc" {
		t.Fatalf("url: %q", got.URL)
	}
	if !strings.HasSuffix(got.Artwork, "=w544-h544-l90-rj") {
		t.Fatalf("widest thumbnail must win, got %q", got.Artwork)
	}
	if got.ISRC != nil || got.UPC != nil || got.Album != nil {
		t.Fatalf("isrc/upc/album must be nil: %+v", got)
	}
	calls := rec.calls("/youtubei/v1/player")
	if len(calls) != 1 || calls[0].body["videoId"] != "LfgNorryffc" {
		t.Fatalf("player calls: %+v", calls)
	}
}

func TestPlayerRequestShape(t *testing.T) {
	a, rec := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/player": respond(fixture(t, "player.json")),
	})
	if _, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeTrack, ID: "LfgNorryffc"}); err != nil {
		t.Fatal(err)
	}

	req := rec.calls("/youtubei/v1/player")[0]
	if req.query != "alt=json&prettyPrint=false" {
		t.Fatalf("query: %q", req.query)
	}
	if req.header.Get("Origin") != "https://music.youtube.com" || req.header.Get("Cookie") != "SOCS=CAI" ||
		req.header.Get("Content-Type") != "application/json" || !strings.HasPrefix(req.header.Get("User-Agent"), "Mozilla/5.0") {
		t.Fatalf("headers: %v", req.header)
	}
	client := nav(req.body, "context", "client")
	if navString(client, "clientName") != "WEB_REMIX" || navString(client, "clientVersion") != "1.20261220.01.00" || navString(client, "hl") != "en" {
		t.Fatalf("client context: %v", client)
	}
	if ts := nav(req.body, "playbackContext", "contentPlaybackContext", "signatureTimestamp"); ts != float64(20806) {
		t.Fatalf("signatureTimestamp: %v", ts)
	}
}

func TestResolveTrackUnplayableReturnsNil(t *testing.T) {
	a, _ := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/player": respond(`{
			"playabilityStatus": {"status": "ERROR", "reason": "Video unavailable"},
			"videoDetails": {"videoId": "gone4w9WgXcQ", "title": "Gone", "lengthSeconds": "1"}
		}`),
	})

	got, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeTrack, ID: "gone4w9WgXcQ"})
	if got != nil || err != nil {
		t.Fatalf("unplayable must be (nil, nil), got (%v, %v)", got, err)
	}
}

func TestResolveAlbumFromPlaylistID(t *testing.T) {
	a, rec := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"GET /playlist":            respond(fixture(t, "playlist.html")),
		"POST /youtubei/v1/browse": respond(fixture(t, "album.json")),
	})

	got, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeAlbum, ID: playlistID})
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if got.ContentType != models.ContentTypeAlbum || got.ID != browseID || got.Title != "OutRun" {
		t.Fatalf("type/id/title: %q %q %q", got.ContentType, got.ID, got.Title)
	}
	if len(got.Artists) != 1 || got.Artists[0] != "Kavinsky" {
		t.Fatalf("artists: %v", got.Artists)
	}
	if got.URL != "https://music.youtube.com/playlist?list="+playlistID {
		t.Fatalf("url: %q", got.URL)
	}
	if !strings.HasSuffix(got.Artwork, "=w544-h544-l90-rj") {
		t.Fatalf("artwork: %q", got.Artwork)
	}
	if got.UPC != nil || got.DurationMS != nil {
		t.Fatalf("upc/duration must be nil: %+v", got)
	}

	pages := rec.calls("/playlist")
	if len(pages) != 1 || pages[0].query != "list="+playlistID || pages[0].header.Get("Cookie") != "SOCS=CAI" {
		t.Fatalf("playlist page requests: %+v", pages)
	}
	browses := rec.calls("/youtubei/v1/browse")
	if len(browses) != 1 || browses[0].body["browseId"] != browseID {
		t.Fatalf("browse requests: %+v", browses)
	}
}

func TestResolveAlbumFromBrowseID(t *testing.T) {
	a, rec := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/browse": respond(fixture(t, "album.json")),
	})

	got, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeAlbum, ID: browseID})
	if err != nil || got == nil || got.ID != browseID {
		t.Fatalf("Resolve = %+v, %v", got, err)
	}
	if n := len(rec.calls("/playlist")); n != 0 {
		t.Fatalf("browse IDs must not hit the playlist page, got %d requests", n)
	}
}

func TestResolveAlbumPlaylistLookupMissReturnsNil(t *testing.T) {
	a, rec := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"GET /playlist": respond(fixture(t, "playlist_unknown.html")),
	})

	got, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeAlbum, ID: "OLAK5uy_unknown0"})
	if got != nil || err != nil {
		t.Fatalf("missing MPRE id must be (nil, nil), got (%v, %v)", got, err)
	}
	if n := len(rec.calls("/youtubei/v1/browse")); n != 0 {
		t.Fatalf("browse must not be called, got %d requests", n)
	}
}

func TestResolveAlbumWithoutAudioPlaylistFallsBackToBrowseURL(t *testing.T) {
	var album map[string]any
	if err := json.Unmarshal([]byte(fixture(t, "album.json")), &album); err != nil {
		t.Fatal(err)
	}
	header := nav(album, "contents", "twoColumnBrowseResultsRenderer", "tabs", 0, "tabRenderer", "content",
		"sectionListRenderer", "contents", 0, "musicResponsiveHeaderRenderer").(map[string]any)
	delete(header, "buttons")
	stripped, _ := json.Marshal(album)

	a, _ := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/browse": respond(string(stripped)),
	})

	got, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeAlbum, ID: browseID})
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if got.URL != "https://music.youtube.com/browse/"+browseID {
		t.Fatalf("url: %q", got.URL)
	}
}

func TestResolveUnknownBrowseIDsReturnNil(t *testing.T) {
	empty := `{"responseContext": {}, "trackingParams": "x", "microformat": {"microformatDataRenderer": {"noindex": true}}}`
	a, _ := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/browse": respond(empty),
	})

	for _, p := range []adapters.ParsedURL{
		{Type: models.ContentTypeAlbum, ID: "MPREb_K0OB6WlC9bF"},
		{Type: models.ContentTypeArtist, ID: "UC0FvDIzS3wnvBJN1DyGZv6g"},
	} {
		got, err := a.Resolve(context.Background(), p)
		if got != nil || err != nil {
			t.Errorf("%s %s: empty browse must be (nil, nil), got (%v, %v)", p.Type, p.ID, got, err)
		}
	}
}

func TestResolveArtist(t *testing.T) {
	a, rec := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/browse": respond(fixture(t, "artist.json")),
	})

	got, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeArtist, ID: channelID})
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if got.ContentType != models.ContentTypeArtist || got.Title != "Kavinsky" || len(got.Artists) != 1 || got.Artists[0] != "Kavinsky" {
		t.Fatalf("type/title/artists: %q %q %v", got.ContentType, got.Title, got.Artists)
	}
	if got.ID != "UCxUUCtu0L6t6NHLKnbYyURw" || got.URL != "https://music.youtube.com/channel/UCxUUCtu0L6t6NHLKnbYyURw" {
		t.Fatalf("the response's channelId must win: %q %q", got.ID, got.URL)
	}
	if !strings.HasSuffix(got.Artwork, "=w1080-h450-p-l90-rj") {
		t.Fatalf("artwork: %q", got.Artwork)
	}
	if calls := rec.calls("/youtubei/v1/browse"); len(calls) != 1 || calls[0].body["browseId"] != channelID {
		t.Fatalf("browse requests: %+v", calls)
	}
}

func TestResolveArtistFallsBackToRequestedChannelAndStripsMPLA(t *testing.T) {
	a, rec := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/browse": respond(`{"header": {"musicImmersiveHeaderRenderer": {"title": {"runs": [{"text": "Kavinsky"}]}}}}`),
	})

	got, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeArtist, ID: "MPLA" + channelID})
	if err != nil || got == nil {
		t.Fatalf("Resolve = %v, %v", got, err)
	}
	if got.ID != channelID || got.URL != "https://music.youtube.com/channel/"+channelID || got.Artwork != "" {
		t.Fatalf("id/url/artwork: %q %q %q", got.ID, got.URL, got.Artwork)
	}
	if calls := rec.calls("/youtubei/v1/browse"); calls[0].body["browseId"] != channelID {
		t.Fatalf("browseId: %v", calls[0].body["browseId"])
	}
}

func TestResolveServerErrorReturnsAdapterErrorAndLogsBody(t *testing.T) {
	var logs bytes.Buffer
	a, _ := newFakeYTM(t, slog.New(slog.NewJSONHandler(&logs, nil)), map[string]http.HandlerFunc{
		"POST /youtubei/v1/player": func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "YouTube changed something", http.StatusInternalServerError)
		},
	})

	_, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeTrack, ID: "LfgNorryffc"})
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) || adapterErr.Service != "youtube_music" || adapterErr.Message != "POST /youtubei/v1/player: 500" {
		t.Fatalf("got %v, want AdapterError for 500", err)
	}
	if strings.Contains(adapterErr.Message, "YouTube changed something") {
		t.Fatal("response body must stay out of AdapterError")
	}
	if !strings.Contains(logs.String(), "YouTube changed something") || !strings.Contains(logs.String(), `"service":"youtube_music"`) {
		t.Fatalf("log line must carry the body and service:\n%s", logs.String())
	}
}

func TestPlaylistPageErrorReturnsAdapterError(t *testing.T) {
	a, _ := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"GET /playlist": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTooManyRequests) },
	})

	_, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeAlbum, ID: playlistID})
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) || adapterErr.Message != "GET /playlist: 429" {
		t.Fatalf("got %v, want AdapterError for 429", err)
	}
}

func TestNonJSONResponseReturnsAdapterError(t *testing.T) {
	var logs bytes.Buffer
	a, _ := newFakeYTM(t, slog.New(slog.NewJSONHandler(&logs, nil)), map[string]http.HandlerFunc{
		"POST /youtubei/v1/browse": respond("<html>sorry</html>"),
	})

	_, err := a.Resolve(context.Background(), adapters.ParsedURL{Type: models.ContentTypeArtist, ID: channelID})
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) || adapterErr.Service != "youtube_music" || adapterErr.Message != "POST /youtubei/v1/browse: invalid JSON" {
		t.Fatalf("got %v, want AdapterError for non-JSON", err)
	}
	if !strings.Contains(logs.String(), "sorry") {
		t.Fatalf("log line must carry the body:\n%s", logs.String())
	}
}

func TestSearchTrack(t *testing.T) {
	a, rec := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/search": respond(fixture(t, "search_songs.json")),
	})

	hits, err := a.Search(context.Background(), source(models.ContentTypeTrack, "Nightcall", "Kavinsky"), models.ContentTypeTrack)
	if err != nil {
		t.Fatal(err)
	}
	// Four items, the third without a videoId: it is skipped and the fourth moves up.
	if len(hits) != 3 {
		t.Fatalf("want 3 hits, got %+v", hits)
	}
	if hits[0].ID != "LfgNorryffc" || hits[0].URL != "https://music.youtube.com/watch?v=LfgNorryffc" {
		t.Fatalf("first hit: %+v", hits[0])
	}
	if hits[1].ID != "ANjhFDQqa9A" || hits[2].ID != "clNq6cXS36M" {
		t.Fatalf("ids: %q %q", hits[1].ID, hits[2].ID)
	}
	for _, h := range hits {
		if h.Service != "youtube_music" || h.Match != models.MatchMetadata || h.Confidence != 0 {
			t.Fatalf("hit metadata: %+v", h)
		}
	}
	calls := rec.calls("/youtubei/v1/search")
	if len(calls) != 1 || calls[0].body["query"] != "Kavinsky Nightcall" || calls[0].body["params"] != searchParams[models.ContentTypeTrack] {
		t.Fatalf("search requests: %+v", calls)
	}
}

func TestSearchSkipsBrokenItemsBeforeCapping(t *testing.T) {
	item := func(id string) string {
		return `{"musicResponsiveListItemRenderer": {"overlay": {"musicItemThumbnailOverlayRenderer": {"content": {"musicPlayButtonRenderer": {"playNavigationEndpoint": {"watchEndpoint": {"videoId": "` + id + `"}}}}}}}}`
	}
	broken := `{"musicResponsiveListItemRenderer": {"flexColumns": []}}`
	body := `{"contents": {"tabbedSearchResultsRenderer": {"tabs": [{"tabRenderer": {"content": {"sectionListRenderer": {"contents": [
		{"musicShelfRenderer": {"contents": [` + broken + `,` + item("aaaaaaaaaaa") + `,` + broken + `,` + item("bbbbbbbbbbb") + `,` + item("ccccccccccc") + `,` + item("ddddddddddd") + `]}}
	]}}}}]}}}`
	a, _ := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/search": respond(body),
	})

	hits, err := a.Search(context.Background(), source(models.ContentTypeTrack, "Nightcall", "Kavinsky"), models.ContentTypeTrack)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 3 || hits[0].ID != "aaaaaaaaaaa" || hits[1].ID != "bbbbbbbbbbb" || hits[2].ID != "ccccccccccc" {
		t.Fatalf("want the first three valid items, got %+v", hits)
	}
}

func TestSearchAlbum(t *testing.T) {
	a, rec := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/search": respond(fixture(t, "search_albums.json")),
	})

	hits, err := a.Search(context.Background(), source(models.ContentTypeAlbum, "OutRun", "Kavinsky"), models.ContentTypeAlbum)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 {
		t.Fatalf("want 2 hits, got %+v", hits)
	}
	if hits[0].ID != browseID || hits[0].URL != "https://music.youtube.com/browse/"+browseID {
		t.Fatalf("first hit: %+v", hits[0])
	}
	calls := rec.calls("/youtubei/v1/search")
	if len(calls) != 1 || calls[0].body["query"] != "Kavinsky OutRun" || calls[0].body["params"] != searchParams[models.ContentTypeAlbum] {
		t.Fatalf("search requests: %+v", calls)
	}
}

func TestSearchArtistUsesPlainNameQuery(t *testing.T) {
	a, rec := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/search": respond(fixture(t, "search_artists.json")),
	})

	hits, err := a.Search(context.Background(), source(models.ContentTypeArtist, "Kavinsky", "Kavinsky"), models.ContentTypeArtist)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != channelID || hits[0].URL != "https://music.youtube.com/channel/"+channelID {
		t.Fatalf("hits: %+v", hits)
	}
	calls := rec.calls("/youtubei/v1/search")
	if len(calls) != 1 || calls[0].body["query"] != "Kavinsky" || calls[0].body["params"] != searchParams[models.ContentTypeArtist] {
		t.Fatalf("search requests: %+v", calls)
	}
}

func TestSearchWithoutArtistsUsesTitleOnly(t *testing.T) {
	a, rec := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/search": respond(fixture(t, "search_songs.json")),
	})

	if _, err := a.Search(context.Background(), source(models.ContentTypeTrack, "Nightcall"), models.ContentTypeTrack); err != nil {
		t.Fatal(err)
	}
	if calls := rec.calls("/youtubei/v1/search"); len(calls) != 1 || calls[0].body["query"] != "Nightcall" {
		t.Fatalf("search requests: %+v", calls)
	}
}

func TestSearchEmptyReturnsEmpty(t *testing.T) {
	for name, body := range map[string]string{
		"no contents":  `{"responseContext": {}}`,
		"message only": `{"contents": {"tabbedSearchResultsRenderer": {"tabs": [{"tabRenderer": {"content": {"sectionListRenderer": {"contents": [{"itemSectionRenderer": {"contents": [{"messageRenderer": {}}]}}]}}}}]}}}`,
	} {
		a, _ := newFakeYTM(t, nil, map[string]http.HandlerFunc{
			"POST /youtubei/v1/search": respond(body),
		})
		hits, err := a.Search(context.Background(), source(models.ContentTypeTrack, "Nightcall", "Kavinsky"), models.ContentTypeTrack)
		if err != nil || len(hits) != 0 {
			t.Errorf("%s: got %+v, %v", name, hits, err)
		}
	}
}

func TestSearchServerErrorReturnsAdapterError(t *testing.T) {
	a, _ := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/search": func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "quota? block? who knows", http.StatusForbidden)
		},
	})

	_, err := a.Search(context.Background(), source(models.ContentTypeTrack, "Nightcall", "Kavinsky"), models.ContentTypeTrack)
	var adapterErr *adapters.AdapterError
	if !errors.As(err, &adapterErr) || adapterErr.Service != "youtube_music" || adapterErr.Message != "POST /youtubei/v1/search: 403" {
		t.Fatalf("got %v, want AdapterError for 403", err)
	}
}
