package server

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const drivePlaylistURL = "https://www.deezer.com/playlist/908622995"

type fakePlaylistAdapter struct {
	*fakeAdapter
	playlist func(ctx context.Context, id string, limit int) (*adapters.Playlist, error)
}

func (f *fakePlaylistAdapter) Playlist(ctx context.Context, id string, limit int) (*adapters.Playlist, error) {
	return f.playlist(ctx, id, limit)
}

// drivePlaylist is what the Deezer adapter makes of the playlist in Python's test_playlist_json_and_stream at limit 2.
func drivePlaylist() *adapters.Playlist {
	return &adapters.Playlist{
		Service: "deezer", ID: "908622995", URL: drivePlaylistURL, Title: "Drive Night",
		Owner: new("Paul"), Artwork: "https://img/pl.jpg", TotalTracks: 3,
		Tracks: []adapters.PlaylistTrack{
			{URL: "https://www.deezer.com/track/101", Title: "Nightcall", Artists: []string{"Kavinsky"},
				Album: new("Outrun"), DurationMS: new(257000), Artwork: "https://img/1.jpg"},
			{URL: "https://www.deezer.com/track/102", Title: "Pacific Coast Highway", Artists: []string{"Kavinsky"},
				Album: new("Outrun"), DurationMS: new(379000), Artwork: "https://img/2.jpg"},
		},
	}
}

func outrunTrack(id, title string, durationMS int) *models.ResolvedContent {
	return &models.ResolvedContent{
		Service: "deezer", ContentType: models.ContentTypeTrack, ID: id,
		URL: "https://www.deezer.com/track/" + id, Title: title, Artists: []string{"Kavinsky"},
		Album: new("Outrun"), DurationMS: new(durationMS),
	}
}

// playlistStubs mirrors the Python playlist_app fixture: deezer resolves both tracks, spotify finds each by ISRC.
func playlistStubs(pl *adapters.Playlist) (spotify *fakeAdapter, deezer *fakePlaylistAdapter, limits chan int) {
	spotify = newFakeAdapter("spotify")
	spotify.search = hitting(spotifyISRCHit)
	limits = make(chan int, 1)
	deezer = &fakePlaylistAdapter{fakeAdapter: newFakeAdapter("deezer")}
	deezer.resolve = func(_ context.Context, p adapters.ParsedURL) (*models.ResolvedContent, error) {
		switch p.ID {
		case "101":
			return outrunTrack("101", "Nightcall", 257000), nil
		case "102":
			return outrunTrack("102", "Pacific Coast Highway", 379000), nil
		}
		return nil, nil
	}
	deezer.playlist = func(_ context.Context, id string, limit int) (*adapters.Playlist, error) {
		select {
		case limits <- limit:
		default:
		}
		if id != "908622995" {
			return nil, nil
		}
		return pl, nil
	}
	return spotify, deezer, limits
}

func newPlaylistServer(t *testing.T, pl *adapters.Playlist, mutate ...func(*Deps)) *testEnv {
	t.Helper()
	spotify, deezer, _ := playlistStubs(pl)
	return newTestServer(t, append([]func(*Deps){withAdapters(spotify, deezer)}, mutate...)...)
}

func playlistPath(route string, params ...string) string {
	q := url.Values{}
	for i := 0; i+1 < len(params); i += 2 {
		q.Set(params[i], params[i+1])
	}
	return route + "?" + q.Encode()
}

func mustPlaylist(t *testing.T, rec *httptest.ResponseRecorder) models.PlaylistResponse {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	return decodeBody[models.PlaylistResponse](t, rec)
}

func TestPlaylistConvertsEveryTrack(t *testing.T) {
	env := newPlaylistServer(t, drivePlaylist())
	rec := env.get(playlistPath("/api/v1/playlist", "url", drivePlaylistURL, "limit", "2"))
	body := mustPlaylist(t, rec)
	if rec.Header().Get("X-Ratelimit-Limit") != "1000" {
		t.Errorf("rate limit headers = %v", rec.Header())
	}

	meta := body.Playlist
	if meta.Service != "deezer" || meta.ID != "908622995" || meta.URL != drivePlaylistURL || meta.Title != "Drive Night" ||
		meta.Owner == nil || *meta.Owner != "Paul" || meta.Artwork != "https://img/pl.jpg" || meta.TotalTracks != 3 ||
		meta.Limit != 2 || !meta.Truncated {
		t.Errorf("playlist = %s", marshal(t, meta))
	}
	if len(body.Tracks) != 2 {
		t.Fatalf("tracks = %s", marshal(t, body.Tracks))
	}
	first := body.Tracks[0]
	if first.Index != 0 || first.Status != models.ConversionStatusOK || first.Error != nil || first.Result == nil {
		t.Fatalf("first track = %s", marshal(t, first))
	}
	if got := target(t, *first.Result, "spotify"); got.URL == nil || *got.URL != "https://open.spotify.com/track/sp1" {
		t.Errorf("spotify target = %s", marshal(t, got))
	}
	if first.URL != "https://www.deezer.com/track/101" || first.Title != "Nightcall" || !slices.Equal(first.Artists, []string{"Kavinsky"}) ||
		first.Album == nil || *first.Album != "Outrun" || first.DurationMS == nil || *first.DurationMS != 257000 || first.Artwork != "https://img/1.jpg" {
		t.Errorf("first track = %s", marshal(t, first))
	}
	if second := body.Tracks[1]; second.Index != 1 || second.Title != "Pacific Coast Highway" || second.Status != models.ConversionStatusOK {
		t.Errorf("second track = %s", marshal(t, second))
	}
	if first.Result.Share != nil {
		t.Errorf("track result has a share: %s", marshal(t, first.Result.Share))
	}
}

func TestPlaylistPassesTheLimitToTheAdapter(t *testing.T) {
	spotify, deezer, limits := playlistStubs(drivePlaylist())
	env := newTestServer(t, withAdapters(spotify, deezer))
	mustPlaylist(t, env.get(playlistPath("/api/v1/playlist", "url", drivePlaylistURL)))
	if got := <-limits; got != 50 {
		t.Errorf("default limit = %d, want 50", got)
	}
	body := mustPlaylist(t, env.get(playlistPath("/api/v1/playlist", "url", drivePlaylistURL, "limit", "100")))
	if got := <-limits; got != 100 || body.Playlist.Limit != 100 {
		t.Errorf("limit = %d, meta limit = %d, want 100", got, body.Playlist.Limit)
	}
}

func TestPlaylistIsNotTruncatedWhenEveryTrackIsThere(t *testing.T) {
	pl := drivePlaylist()
	pl.TotalTracks = 2
	body := mustPlaylist(t, newPlaylistServer(t, pl).get(playlistPath("/api/v1/playlist", "url", drivePlaylistURL)))
	if body.Playlist.Truncated {
		t.Error("truncated with every track present")
	}
}

func TestPlaylistFallsBackToThePlaylistTrack(t *testing.T) {
	spotify, deezer, _ := playlistStubs(drivePlaylist())
	deezer.resolve = resolvingTo(&models.ResolvedContent{
		Service: "deezer", ContentType: models.ContentTypeTrack, ID: "101", URL: "https://www.deezer.com/track/101",
		Artists: []string{}, DurationMS: new(0),
	})
	env := newTestServer(t, withAdapters(spotify, deezer))
	body := mustPlaylist(t, env.get(playlistPath("/api/v1/playlist", "url", drivePlaylistURL)))
	got := body.Tracks[0]
	if got.Status != models.ConversionStatusOK || got.Title != "Nightcall" || !slices.Equal(got.Artists, []string{"Kavinsky"}) ||
		got.Album == nil || *got.Album != "Outrun" || got.DurationMS == nil || *got.DurationMS != 257000 || got.Artwork != "https://img/1.jpg" {
		t.Errorf("track = %s", marshal(t, got))
	}
}

func TestPlaylistReportsFailedTracksAsItems(t *testing.T) {
	pl := drivePlaylist()
	pl.Tracks = []adapters.PlaylistTrack{
		{URL: "https://example.com/x", Title: "Elsewhere", Artists: []string{"Nobody"}, Artwork: "https://img/x.jpg"},
		{URL: "https://www.deezer.com/track/404", Title: "Gone"},
		{URL: "https://www.deezer.com/track/500", Title: "Broken", DurationMS: new(1000)},
		{URL: "https://link.deezer.com/s/30abc", Title: "Short"},
		{URL: "https://www.deezer.com/track/101", Title: "Nightcall"},
	}
	spotify, deezer, _ := playlistStubs(pl)
	resolveOK := deezer.resolve
	deezer.resolve = func(ctx context.Context, p adapters.ParsedURL) (*models.ResolvedContent, error) {
		if p.ID == "500" {
			return nil, errors.New("deezer exploded")
		}
		return resolveOK(ctx, p)
	}
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		panic("transport exploded")
	})}
	env := newTestServer(t, withAdapters(spotify, deezer), func(d *Deps) { d.HTTP = client })

	body := mustPlaylist(t, env.get(playlistPath("/api/v1/playlist", "url", drivePlaylistURL)))
	if len(body.Tracks) != 5 {
		t.Fatalf("tracks = %s", marshal(t, body.Tracks))
	}
	want := []struct {
		code, message string
	}{
		{"unsupported_service", "no matching service for host: example.com"},
		{"source_unavailable", "source not found: deezer/track/404"},
		{"server_error", "deezer exploded"},
		{"server_error", "unexpected: transport exploded"},
	}
	for i, w := range want {
		item := body.Tracks[i]
		if item.Index != i || item.Status != models.ConversionStatusError || item.Result != nil || item.Error == nil ||
			item.Error.Code != w.code || !strings.Contains(item.Error.Message, w.message) {
			t.Errorf("track %d = %s, want %s %q", i, marshal(t, item), w.code, w.message)
		}
	}
	if first := body.Tracks[0]; first.Title != "Elsewhere" || !slices.Equal(first.Artists, []string{"Nobody"}) || first.Artwork != "https://img/x.jpg" {
		t.Errorf("error item does not carry the playlist track: %s", marshal(t, first))
	}
	if third := body.Tracks[2]; third.DurationMS == nil || *third.DurationMS != 1000 || third.Album != nil {
		t.Errorf("error item = %s", marshal(t, third))
	}
	if last := body.Tracks[4]; last.Status != models.ConversionStatusOK {
		t.Errorf("last track = %s", marshal(t, last))
	}
	if !strings.Contains(env.logs.String(), "transport exploded") {
		t.Errorf("the panic was not logged:\n%s", env.logs.String())
	}
}

func TestPlaylistAppliesTargets(t *testing.T) {
	env := newPlaylistServer(t, drivePlaylist())
	body := mustPlaylist(t, env.get(playlistPath("/api/v1/playlist", "url", drivePlaylistURL, "targets", "tidal")))
	if keys := body.Tracks[0].Result.Targets.Keys(); len(keys) != 0 {
		t.Errorf("targets = %v, want none", keys)
	}
	body = mustPlaylist(t, env.get(playlistPath("/api/v1/playlist", "url", drivePlaylistURL, "targets", "")))
	if keys := body.Tracks[0].Result.Targets.Keys(); !slices.Equal(keys, []string{"spotify"}) {
		t.Errorf("targets = %v, want every target", keys)
	}
}

func TestPlaylistValidatesParameters(t *testing.T) {
	env := newPlaylistServer(t, drivePlaylist())
	for _, route := range []string{"/api/v1/playlist", "/api/v1/playlist/stream"} {
		tests := []struct {
			params  []string
			message string
		}{
			{nil, "url: field required"},
			{[]string{"url", drivePlaylistURL, "limit", "0"}, "limit: input should be greater than or equal to 1"},
			{[]string{"url", drivePlaylistURL, "limit", "101"}, "limit: input should be less than or equal to 100"},
			{[]string{"url", drivePlaylistURL, "limit", "ten"}, "limit: input should be a valid integer"},
		}
		for _, tt := range tests {
			assertError(t, env.get(playlistPath(route, tt.params...)), http.StatusUnprocessableEntity, "invalid_request", tt.message)
		}
	}
}

func TestPlaylistRejectsBeforeConverting(t *testing.T) {
	spotify, deezer, _ := playlistStubs(drivePlaylist())
	env := newTestServer(t, withAdapters(spotify, deezer))
	for _, route := range []string{"/api/v1/playlist", "/api/v1/playlist/stream"} {
		tests := []struct {
			url, code, message string
			status             int
		}{
			{"https://example.com/playlist/1", "unsupported_service", "not a supported public playlist URL: example.com", http.StatusBadRequest},
			{"https://music.youtube.com/playlist?list=OLAK5uy_album123", "unsupported_service", "not a supported public playlist URL: music.youtube.com", http.StatusBadRequest},
			{"https://tidal.com/playlist/" + "1234abcd-5678-90ef-1234-567890abcdef", "source_unavailable", "tidal adapter is not configured", http.StatusNotFound},
			{"https://open.spotify.com/playlist/abc", "source_unavailable", "spotify adapter is not configured", http.StatusNotFound},
			{"https://www.deezer.com/playlist/1", "source_unavailable", "playlist not found: deezer/1", http.StatusNotFound},
		}
		for _, tt := range tests {
			rec := env.get(playlistPath(route, "url", tt.url))
			assertError(t, rec, tt.status, tt.code, tt.message)
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("%s %s Content-Type = %q", route, tt.url, ct)
			}
		}
	}
}

func TestSpecPlaylistOperations(t *testing.T) {
	spec := decodeSpec(t)
	for path, want := range map[string][2]string{
		"/api/v1/playlist":        {"playlist_api_v1_playlist_get", "Playlist"},
		"/api/v1/playlist/stream": {"playlist_stream_api_v1_playlist_stream_get", "Playlist Stream"},
	} {
		op := dig(t, spec, "paths", path, "get").(jsonObject)
		if op["operationId"] != want[0] || op["summary"] != want[1] || !slices.Equal(stringsOf(op["tags"]), []string{"playlist"}) {
			t.Errorf("%s = %v", path, op)
		}
		if _, ok := op["description"]; ok {
			t.Errorf("%s has a description", path)
		}
		params := queryParams(t, op)
		if p := params["url"]; p == nil || p["in"] != "query" || p["required"] != true || p["description"] != "Public playlist URL" {
			t.Errorf("%s url parameter = %v", path, p)
		}
		if p := params["limit"]; p == nil || p["required"] == true || dig(t, p, "schema", "type") != "integer" ||
			dig(t, p, "schema", "default") != float64(50) || dig(t, p, "schema", "minimum") != float64(1) || dig(t, p, "schema", "maximum") != float64(100) {
			t.Errorf("%s limit parameter = %v", path, p)
		}
		if p := params["targets"]; p == nil || p["required"] == true || p["description"] != "Comma-separated target service ids" ||
			!slices.Contains(stringsOf(dig(t, p, "schema", "type")), "null") {
			t.Errorf("%s targets parameter = %v", path, p)
		}
		if p := params["X-API-Key"]; p == nil || p["in"] != "header" {
			t.Errorf("%s X-API-Key parameter = %v", path, p)
		}
		if got := dig(t, op, "responses", "422", "content", "application/json", "schema", "$ref"); got != "#/components/schemas/ErrorResponse" {
			t.Errorf("%s 422 = %v", path, got)
		}
	}
	if got := dig(t, spec, "paths", "/api/v1/playlist", "get", "responses", "200", "content", "application/json", "schema", "$ref"); got != "#/components/schemas/PlaylistResponse" {
		t.Errorf("playlist response = %v", got)
	}
	if stream := dig(t, spec, "paths", "/api/v1/playlist/stream", "get", "responses", "200").(jsonObject); stream["content"] != nil {
		t.Errorf("stream 200 = %v, want no content", stream)
	}
}

type trackPayload struct {
	Index int                        `json:"index"`
	Total int                        `json:"total"`
	Item  models.PlaylistTrackResult `json:"item"`
}

func TestPlaylistStreamSendsMetaThenTracksThenDone(t *testing.T) {
	env := newPlaylistServer(t, drivePlaylist())
	rec := env.get(playlistPath("/api/v1/playlist/stream", "url", drivePlaylistURL, "limit", "2"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	for name, want := range map[string]string{
		"Content-Type":      "text/event-stream; charset=utf-8",
		"Cache-Control":     "no-cache",
		"X-Accel-Buffering": "no",
		"X-Ratelimit-Limit": "1000",
	} {
		if got := rec.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	events := parseEvents(t, rec.Body.String())
	if got := eventNames(events); !slices.Equal(got, []string{"meta", "track", "track", "done"}) {
		t.Fatalf("events = %v", got)
	}
	meta := decodeEvent[models.PlaylistMeta](t, events[0])
	if meta.Title != "Drive Night" || meta.Limit != 2 || !meta.Truncated || meta.TotalTracks != 3 {
		t.Errorf("meta = %s", events[0].data)
	}
	seen := map[int]bool{}
	for _, ev := range events[1:3] {
		p := decodeEvent[trackPayload](t, ev)
		if p.Total != 2 || p.Item.Index != p.Index || p.Item.Status != models.ConversionStatusOK {
			t.Errorf("track event = %s", ev.data)
		}
		seen[p.Index] = true
	}
	if !seen[0] || !seen[1] {
		t.Errorf("track events cover %v", seen)
	}
	done := decodeEvent[models.PlaylistResponse](t, events[3])
	if len(done.Tracks) != 2 || done.Tracks[0].Index != 0 || done.Tracks[1].Index != 1 || done.Playlist.Title != "Drive Night" {
		t.Errorf("done = %s", events[3].data)
	}
}

// The frontend reads each event with /^data: (.*)$/m, and "." does not match U+2028 or U+2029.
func TestPlaylistStreamEscapesJavaScriptLineSeparators(t *testing.T) {
	lineSep, paraSep := string(rune(0x2028)), string(rune(0x2029))
	pl := drivePlaylist()
	pl.Title = "Drive" + lineSep + "Night" + paraSep
	body := newPlaylistServer(t, pl).get(playlistPath("/api/v1/playlist/stream", "url", drivePlaylistURL)).Body.String()
	if strings.ContainsAny(body, lineSep+paraSep) {
		t.Errorf("stream carries a raw line separator: %q", body)
	}
	events := parseEvents(t, body)
	escaped := `"title":"Drive` + `\` + `u2028Night` + `\` + `u2029"`
	if events[0].name != "meta" || !strings.Contains(events[0].data, escaped) {
		t.Errorf("meta = %s", events[0].data)
	}
	if meta := decodeEvent[models.PlaylistMeta](t, events[0]); meta.Title != pl.Title {
		t.Errorf("decoded title = %q", meta.Title)
	}
}

func TestPlaylistStreamOfAnEmptyPlaylist(t *testing.T) {
	pl := drivePlaylist()
	pl.Tracks, pl.TotalTracks = nil, 0
	events := parseEvents(t, newPlaylistServer(t, pl).get(playlistPath("/api/v1/playlist/stream", "url", drivePlaylistURL)).Body.String())
	if got := eventNames(events); !slices.Equal(got, []string{"meta", "done"}) {
		t.Fatalf("events = %v", got)
	}
	if !strings.Contains(events[1].data, `"tracks":[]`) {
		t.Errorf("done = %s", events[1].data)
	}
}

func manyTracks(n int) *adapters.Playlist {
	pl := drivePlaylist()
	pl.Tracks = nil
	for i := range n {
		pl.Tracks = append(pl.Tracks, adapters.PlaylistTrack{URL: tidalTrackURL(i + 1), Title: "t"})
	}
	pl.TotalTracks = n
	return pl
}

func TestPlaylistConvertsFourAtATime(t *testing.T) {
	var started atomic.Int32
	release := make(chan struct{})
	tidal := newFakeAdapter("tidal")
	tidal.resolve = func(ctx context.Context, p adapters.ParsedURL) (*models.ResolvedContent, error) {
		started.Add(1)
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return tidalTrack(p.ID), nil
	}
	_, deezer, _ := playlistStubs(manyTracks(12))
	env := newTestServer(t, withAdapters(tidal, deezer))
	rec := make(chan *httptest.ResponseRecorder, 1)
	go func() { rec <- env.get(playlistPath("/api/v1/playlist", "url", drivePlaylistURL)) }()

	waitFor(t, "four conversions in flight", func() bool { return started.Load() >= 4 })
	time.Sleep(100 * time.Millisecond)
	if got := started.Load(); got != 4 {
		t.Fatalf("%d conversions in flight while none had finished, want 4", got)
	}
	close(release)
	body := mustPlaylist(t, <-rec)
	if len(body.Tracks) != 12 || started.Load() != 12 {
		t.Errorf("tracks = %d, conversions started = %d, want 12 each", len(body.Tracks), started.Load())
	}
	for i, item := range body.Tracks {
		if item.Index != i || item.URL != tidalTrackURL(i+1) || item.Status != models.ConversionStatusOK {
			t.Errorf("track %d = %s", i, marshal(t, item))
		}
	}
}

func TestPlaylistStopsConvertingOnceTheRequestIsCancelled(t *testing.T) {
	var started atomic.Int32
	tidal := newFakeAdapter("tidal")
	tidal.resolve = func(ctx context.Context, p adapters.ParsedURL) (*models.ResolvedContent, error) {
		started.Add(1)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	_, deezer, _ := playlistStubs(manyTracks(20))
	env := newTestServer(t, withAdapters(tidal, deezer))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, playlistPath("/api/v1/playlist", "url", drivePlaylistURL), nil).WithContext(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		env.do(req)
	}()

	waitFor(t, "four conversions in flight", func() bool { return started.Load() >= 4 })
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the handler did not return after the request was cancelled")
	}
	if got := started.Load(); got != 4 {
		t.Errorf("conversions started = %d, want the 4 that were running", got)
	}
	if logs := env.logs.String(); strings.Contains(logs, `"level":"ERROR"`) {
		t.Errorf("cancelled request logged as an error:\n%s", logs)
	}
}

func TestPlaylistStreamStopsWhenClientLeaves(t *testing.T) {
	cancelled := make(chan string, 4)
	release := make(chan struct{})
	var blocked atomic.Int32
	tidal := newFakeAdapter("tidal")
	tidal.resolve = func(ctx context.Context, p adapters.ParsedURL) (*models.ResolvedContent, error) {
		if p.ID == "1" {
			return tidalTrack(p.ID), nil
		}
		blocked.Add(1)
		select {
		case <-ctx.Done():
			cancelled <- p.ID
			return nil, ctx.Err()
		case <-release:
			return nil, nil
		}
	}
	_, deezer, _ := playlistStubs(manyTracks(5))
	env := newTestServer(t, withAdapters(tidal, deezer))
	returned := make(chan struct{})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(returned)
		env.srv.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	t.Cleanup(func() { close(release) })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+playlistPath("/api/v1/playlist/stream", "url", drivePlaylistURL), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, body = %s", resp.StatusCode, body)
	}
	reader := bufio.NewReader(resp.Body)
	var lines []string
	for len(lines) < 6 {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("after %q: %v", lines, err)
		}
		lines = append(lines, line)
	}
	if lines[0] != "event: meta\n" || lines[3] != "event: track\n" {
		t.Fatalf("stream starts with %q", lines)
	}
	waitFor(t, "the other four conversions to block", func() bool { return blocked.Load() == 4 })
	cancel()

	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("handler still running 1 s after the client left")
	}
	seen := map[string]bool{}
	for range 4 {
		select {
		case id := <-cancelled:
			seen[id] = true
		case <-time.After(time.Second):
			t.Fatalf("conversions that saw cancellation: %v", seen)
		}
	}
	if logs := env.logs.String(); strings.Contains(logs, `"level":"ERROR"`) {
		t.Errorf("client leaving logged as an error:\n%s", logs)
	}
}
