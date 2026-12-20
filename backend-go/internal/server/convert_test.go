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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const nightcallURL = "https://tidal.com/track/1"

func nightcall() *models.ResolvedContent {
	return &models.ResolvedContent{
		Service: "tidal", ContentType: models.ContentTypeTrack, ID: "1",
		URL: nightcallURL, Title: "Nightcall", Artists: []string{"Kavinsky"},
		Album: new("Outrun"), DurationMS: new(257000), ISRC: new("FR6V81200001"),
	}
}

func resolvingTo(c *models.ResolvedContent) func(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error) {
	return func(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error) { return c, nil }
}

func hitting(hits ...models.SearchHit) func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
	return func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
		return hits, nil
	}
}

var spotifyISRCHit = models.SearchHit{
	Service: "spotify", ID: "sp1", URL: "https://open.spotify.com/track/sp1", Confidence: 1, Match: models.MatchISRC,
}

// convertStubs mirrors the Python patched_app fixture: tidal resolves Nightcall, spotify finds it by ISRC, deezer finds nothing.
func convertStubs() (tidal, spotify, deezer *fakeAdapter) {
	tidal, spotify, deezer = newFakeAdapter("tidal"), newFakeAdapter("spotify"), newFakeAdapter("deezer")
	tidal.resolve = resolvingTo(nightcall())
	spotify.search = hitting(spotifyISRCHit)
	return tidal, spotify, deezer
}

func withAdapters(list ...adapters.ServiceAdapter) func(*Deps) {
	return func(d *Deps) {
		d.Adapters = adapters.NewRegistry(list...)
		d.Settings.RateAnonymousPerMinute = 1000
	}
}

func newConvertServer(t *testing.T, mutate ...func(*Deps)) *testEnv {
	t.Helper()
	tidal, spotify, deezer := convertStubs()
	return newTestServer(t, append([]func(*Deps){withAdapters(tidal, spotify, deezer)}, mutate...)...)
}

func convertPath(params ...string) string {
	q := url.Values{}
	for i := 0; i+1 < len(params); i += 2 {
		q.Set(params[i], params[i+1])
	}
	return "/api/v1/convert?" + q.Encode()
}

func streamPath(rawURL string) string {
	return "/api/v1/convert/stream?" + url.Values{"url": {rawURL}}.Encode()
}

func mustOK(t *testing.T, rec *httptest.ResponseRecorder) models.ConvertResponse {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	return decodeBody[models.ConvertResponse](t, rec)
}

func target(t *testing.T, resp models.ConvertResponse, id string) models.TargetResult {
	t.Helper()
	r, ok := resp.Targets.Get(id)
	if !ok {
		t.Fatalf("no target %q in %v", id, resp.Targets.Keys())
	}
	return r
}

func marshal(t *testing.T, v any) string {
	t.Helper()
	b, err := models.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func cacheKeys(env *testEnv) []string {
	var keys []string
	for _, k := range env.mr.Keys() {
		if strings.HasPrefix(k, "cache:") {
			keys = append(keys, k)
		}
	}
	return keys
}

func assertError(t *testing.T, rec *httptest.ResponseRecorder, status int, code, message string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, status, rec.Body)
	}
	body := decodeBody[models.ErrorResponse](t, rec)
	if body.Error.Code != code || (message != "" && body.Error.Message != message) {
		t.Errorf("error = %+v, want %s %q", body.Error, code, message)
	}
}

func TestConvertHappyPath(t *testing.T) {
	env := newConvertServer(t)
	resp := mustOK(t, env.get(convertPath("url", nightcallURL)))
	if resp.Source.Title != "Nightcall" {
		t.Errorf("source title = %q", resp.Source.Title)
	}
	if sp := target(t, resp, "spotify"); sp.Status != models.StatusOK || sp.Match == nil || *sp.Match != models.MatchISRC {
		t.Errorf("spotify = %s", marshal(t, sp))
	}
	if dz := target(t, resp, "deezer"); dz.Status != models.StatusNotFound {
		t.Errorf("deezer = %s", marshal(t, dz))
	}
	if resp.Cache.Hit {
		t.Error("cache hit on the first call")
	}
	if want := int(env.srv.Settings.CacheTTL / time.Second); resp.Cache.TTLSeconds != want {
		t.Errorf("ttl_seconds = %d, want %d", resp.Cache.TTLSeconds, want)
	}
	if resp.Share != nil || resp.Opens != nil {
		t.Errorf("share = %v, opens = %v, want both null", resp.Share, resp.Opens)
	}
}

func TestConvertReturnsCached(t *testing.T) {
	env := newConvertServer(t)
	first := mustOK(t, env.get(convertPath("url", nightcallURL)))
	second := mustOK(t, env.get(convertPath("url", nightcallURL)))
	if !second.Cache.Hit {
		t.Fatal("second call missed the cache")
	}
	if got, want := marshal(t, second.Source), marshal(t, first.Source); got != want {
		t.Errorf("cached source = %s, want %s", got, want)
	}
	if got, want := marshal(t, second.Targets), marshal(t, first.Targets); got != want {
		t.Errorf("cached targets = %s, want %s", got, want)
	}
	if got := env.mr.TTL("cache:deezer+spotify+tidal:tidal:track:1"); got != env.srv.Settings.CacheTTL {
		t.Errorf("stored TTL = %v, want %v", got, env.srv.Settings.CacheTTL)
	}
}

func TestConvertCacheTTLIsNeverNegative(t *testing.T) {
	env := newConvertServer(t)
	mustOK(t, env.get(convertPath("url", nightcallURL)))
	key := "cache:deezer+spotify+tidal:tidal:track:1"
	stored, err := env.mr.Get(key)
	if err != nil {
		t.Fatal(err)
	}
	if err := env.mr.Set(key, stored); err != nil {
		t.Fatal(err)
	}
	resp := mustOK(t, env.get(convertPath("url", nightcallURL)))
	if !resp.Cache.Hit || resp.Cache.TTLSeconds != 0 {
		t.Errorf("cache = %+v, want a hit with ttl_seconds 0", resp.Cache)
	}
}

const cachedNightcallSource = `{"service": "tidal", "type": "track", "id": "1", "url": "https://tidal.com/track/1", "title": "Cached", "artists": []}`

func TestConvertTreatsACachedValueWithoutSourceOrTargetsAsMiss(t *testing.T) {
	for _, stored := range []string{
		"null", "{}", `{"targets": {}}`,
		`{"source": ` + cachedNightcallSource + `}`,
		`{"source": ` + cachedNightcallSource + `, "targets": null}`,
	} {
		env := newConvertServer(t)
		if err := env.mr.Set("cache:deezer+spotify+tidal:tidal:track:1", stored); err != nil {
			t.Fatal(err)
		}
		resp := mustOK(t, env.get(convertPath("url", nightcallURL)))
		if resp.Cache.Hit || resp.Source.Title != "Nightcall" {
			t.Errorf("%s: cache = %+v, source = %q, want a fresh conversion", stored, resp.Cache, resp.Source.Title)
		}
	}
}

func TestConvertServesACachedEntryWithNoTargets(t *testing.T) {
	env := newConvertServer(t)
	if err := env.mr.Set("cache:deezer+spotify+tidal:tidal:track:1", `{"source": `+cachedNightcallSource+`, "targets": {}}`); err != nil {
		t.Fatal(err)
	}
	resp := mustOK(t, env.get(convertPath("url", nightcallURL)))
	if !resp.Cache.Hit || resp.Source.Title != "Cached" || resp.Targets.Len() != 0 {
		t.Errorf("cache = %+v, source = %q, targets = %v, want the cached entry", resp.Cache, resp.Source.Title, resp.Targets.Keys())
	}
}

func TestConvertUnsupportedURL400(t *testing.T) {
	env := newConvertServer(t)
	assertError(t, env.get(convertPath("url", "https://example.com/foo")), http.StatusBadRequest,
		"unsupported_service", "no matching service for host: example.com")
}

func TestConvertRequiresURL(t *testing.T) {
	env := newConvertServer(t)
	assertError(t, env.get("/api/v1/convert"), http.StatusUnprocessableEntity, "invalid_request", "url: field required")
	assertError(t, env.get(convertPath("url", nightcallURL, "share", "maybe")), http.StatusUnprocessableEntity,
		"invalid_request", "share: input should be a valid boolean")
}

func TestConvertMissingSource404(t *testing.T) {
	tidal, spotify, deezer := convertStubs()
	tidal.resolve = resolvingTo(nil)
	env := newTestServer(t, withAdapters(tidal, spotify, deezer))
	assertError(t, env.get(convertPath("url", nightcallURL)), http.StatusNotFound,
		"source_unavailable", "source not found: tidal/track/1")
	if keys := cacheKeys(env); len(keys) != 0 {
		t.Errorf("cached %v after a failed conversion", keys)
	}
}

func TestConvertWithShareReturnsShortID(t *testing.T) {
	env := newConvertServer(t)
	resp := mustOK(t, env.get(convertPath("url", nightcallURL, "share", "true")))
	if resp.Share == nil {
		t.Fatal("share is null")
	}
	if len(resp.Share.ID) != 6 {
		t.Errorf("share id = %q, want 6 characters", resp.Share.ID)
	}
	if want := "http://example.com/c/" + resp.Share.ID; resp.Share.URL != want {
		t.Errorf("share url = %q, want %q", resp.Share.URL, want)
	}
	again := mustOK(t, env.get(convertPath("url", nightcallURL, "share", "1")))
	if again.Share == nil || again.Share.ID != resp.Share.ID {
		t.Errorf("second share = %+v, want id %s again", again.Share, resp.Share.ID)
	}
	row, err := env.srv.Shares.PeekConversion(context.Background(), resp.Share.ID)
	if err != nil {
		t.Fatal(err)
	}
	if row.SourceService != "tidal" || row.SourceType != "track" || row.SourceID != "1" || row.SourceURL != nightcallURL {
		t.Errorf("stored share = %+v", row)
	}
}

func TestConvertMetadataMatchReportsWhatWasMatched(t *testing.T) {
	tidal, spotify, deezer := convertStubs()
	deezer.resolve = resolvingTo(&models.ResolvedContent{
		Service: "deezer", ContentType: models.ContentTypeTrack, ID: "dz1",
		URL: "https://www.deezer.com/track/dz1", Title: "Nightcall (Live)",
		Artists: []string{"Kavinsky"}, DurationMS: new(257000),
	})
	deezer.search = hitting(models.SearchHit{Service: "deezer", ID: "dz1", URL: "https://www.deezer.com/track/dz1", Match: models.MatchMetadata})
	env := newTestServer(t, withAdapters(tidal, spotify, deezer))
	resp := mustOK(t, env.get(convertPath("url", nightcallURL)))
	dz := target(t, resp, "deezer")
	if dz.Title == nil || *dz.Title != "Nightcall (Live)" || !slices.Equal(dz.Artists, []string{"Kavinsky"}) {
		t.Errorf("deezer = %s", marshal(t, dz))
	}
	if sp := target(t, resp, "spotify"); sp.Title != nil {
		t.Errorf("spotify title = %q, want null", *sp.Title)
	}
}

func TestConvertReturnsThePreviewWithTheSource(t *testing.T) {
	tidal, spotify, deezer := convertStubs()
	src := nightcall()
	src.PreviewURL = new("https://preview/x.m4a")
	tidal.resolve = resolvingTo(src)
	env := newTestServer(t, withAdapters(tidal, spotify, deezer))
	resp := mustOK(t, env.get(convertPath("url", nightcallURL)))
	if resp.Source.PreviewURL == nil || *resp.Source.PreviewURL != "https://preview/x.m4a" {
		t.Errorf("preview_url = %v", resp.Source.PreviewURL)
	}
}

func TestConvertTakesThePreviewFromATarget(t *testing.T) {
	tidal, spotify, deezer := convertStubs()
	hit := spotifyISRCHit
	hit.PreviewURL = new("https://p.scdn.co/mp3-preview/x")
	spotify.search = hitting(hit)
	env := newTestServer(t, withAdapters(tidal, spotify, deezer))
	resp := mustOK(t, env.get(convertPath("url", nightcallURL)))
	if resp.Source.PreviewURL == nil || *resp.Source.PreviewURL != "https://p.scdn.co/mp3-preview/x" {
		t.Errorf("preview_url = %v", resp.Source.PreviewURL)
	}
}

func TestConvertReturnsTheAlbumLinkOfATrack(t *testing.T) {
	tidal, spotify, deezer := convertStubs()
	src := nightcall()
	src.AlbumURL = new("https://tidal.com/album/17927863")
	tidal.resolve = resolvingTo(src)
	env := newTestServer(t, withAdapters(tidal, spotify, deezer))
	resp := mustOK(t, env.get(convertPath("url", nightcallURL)))
	if resp.Source.AlbumURL == nil || *resp.Source.AlbumURL != "https://tidal.com/album/17927863" {
		t.Errorf("album_url = %v", resp.Source.AlbumURL)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestConvertExpandsAShortLinkFirst(t *testing.T) {
	var calls atomic.Int32
	var location atomic.Value
	location.Store("https://tidal.com/track/1")
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://link.deezer.com/s/30abc" {
			t.Errorf("unexpected request to %s", r.URL)
		}
		calls.Add(1)
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": {location.Load().(string)}},
			Body:       http.NoBody,
			Request:    r,
		}, nil
	})}
	tidal, spotify, deezer := convertStubs()
	deezer.resolve = resolvingTo(nightcall())
	env := newTestServer(t, withAdapters(tidal, spotify, deezer), func(d *Deps) { d.HTTP = client })

	short := "https://link.deezer.com/s/30abc"
	assertError(t, env.get(convertPath("url", short, "share", "true")), http.StatusBadRequest, "unsupported_service", "")

	location.Store("https://www.deezer.com/track/1")
	resp := mustOK(t, env.get(convertPath("url", short, "share", "true")))
	if resp.Source.Title != "Nightcall" {
		t.Errorf("source title = %q", resp.Source.Title)
	}
	row, err := env.srv.Shares.PeekConversion(context.Background(), resp.Share.ID)
	if err != nil {
		t.Fatal(err)
	}
	if row.SourceURL != "https://www.deezer.com/track/1" || row.SourceService != "deezer" {
		t.Errorf("share stores %+v, want the expanded deezer URL", row)
	}
	if got := env.mr.Exists("short:" + short); !got {
		t.Error("expansion not cached under short:<url>")
	}

	mustOK(t, env.get(convertPath("url", short)))
	if got := calls.Load(); got != 2 {
		t.Errorf("short link fetched %d times, want 2", got)
	}
}

func TestConvertTargetsInRegistryOrder(t *testing.T) {
	spotify, deezer, tidal, apple := newFakeAdapter("spotify"), newFakeAdapter("deezer"), newFakeAdapter("tidal"), newFakeAdapter("apple_music")
	src := nightcall()
	src.Service, src.ID, src.URL = "deezer", "1", "https://www.deezer.com/track/1"
	deezer.resolve = resolvingTo(src)
	release := make(chan struct{})
	slow := func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
		<-release
		return nil, nil
	}
	spotify.search = slow
	tidal.search = func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
		close(release)
		return nil, nil
	}
	apple.search = slow
	env := newTestServer(t, withAdapters(spotify, deezer, tidal, apple))

	rec := env.get(convertPath("url", "https://www.deezer.com/track/1"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	start := strings.Index(body, `"targets":{`)
	if start < 0 {
		t.Fatalf("no targets in %s", body)
	}
	positions := make([]int, 0, 3)
	for _, id := range []string{"spotify", "tidal", "apple_music"} {
		i := strings.Index(body[start:], `"`+id+`":`)
		if i < 0 {
			t.Fatalf("target %s missing in %s", id, body)
		}
		positions = append(positions, i)
	}
	if !slices.IsSorted(positions) {
		t.Errorf("targets out of registry order: %s", body[start:])
	}
	if strings.Contains(body[start:], `"deezer":`) {
		t.Errorf("source service listed as a target: %s", body[start:])
	}
}

const pythonCacheKey = "cache:apple_music+deezer+spotify+tidal+youtube_music:deezer:track:3135556"

// pythonCacheEntry is json.dumps of the dict routes/convert.py's _store writes: ensure_ascii escapes, ", " separators, 1.0 floats.
const pythonCacheEntry = `{"source": {"service": "deezer", "type": "track", "id": "3135556", "url": "https://www.deezer.com/track/3135556", "title": "Halo — Beyoncé", "artists": ["Beyoncé"], "album": "I Am... Sasha Fierce", "duration_ms": 261000, "isrc": "USSM10804556", "upc": null, "artwork": "https://e-cdns-images.dzcdn.net/images/cover/x.jpg", "preview_url": "https://cdnt-preview.dzcdn.net/x.mp3", "album_url": null}, "targets": {"tidal": {"status": "ok_low", "url": "https://tidal.com/browse/track/1", "confidence": 0.8333333333333334, "match": "metadata", "message": null, "title": "Halo", "artists": ["Beyoncé"], "alternatives": [{"status": "ok_low", "url": "https://tidal.com/browse/track/2", "confidence": 0.75, "match": "metadata", "message": null, "title": "Halo (Live)", "artists": ["Beyoncé"], "alternatives": null}]}, "spotify": {"status": "ok", "url": "https://open.spotify.com/track/4JehYebiI9JE8sR8MisGVb", "confidence": 1.0, "match": "isrc", "message": null, "title": null, "artists": null, "alternatives": null}, "apple_music": {"status": "error", "url": null, "confidence": null, "match": null, "message": "apple_music: HTTP 503", "title": null, "artists": null, "alternatives": null}, "youtube_music": {"status": "not_found", "url": null, "confidence": null, "match": null, "message": null, "title": null, "artists": null, "alternatives": null}}}`

func pythonCacheServer(t *testing.T) *testEnv {
	t.Helper()
	var list []adapters.ServiceAdapter
	for _, id := range []string{"spotify", "deezer", "tidal", "youtube_music", "apple_music"} {
		a := newFakeAdapter(id)
		a.resolve = func(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error) {
			t.Errorf("%s resolve called on a cache hit", id)
			return nil, nil
		}
		a.search = func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
			t.Errorf("%s search called on a cache hit", id)
			return nil, nil
		}
		list = append(list, a)
	}
	env := newTestServer(t, withAdapters(list...))
	if err := env.mr.Set(pythonCacheKey, pythonCacheEntry); err != nil {
		t.Fatal(err)
	}
	env.mr.SetTTL(pythonCacheKey, 3600*time.Second)
	return env
}

func TestConvertReadsPythonCacheEntry(t *testing.T) {
	env := pythonCacheServer(t)
	rec := env.get(convertPath("url", "https://www.deezer.com/track/3135556"))
	resp := mustOK(t, rec)
	if !resp.Cache.Hit || resp.Cache.TTLSeconds != 3600 {
		t.Errorf("cache = %+v, want a hit with 3600 s", resp.Cache)
	}
	wantSource := `{"service":"deezer","type":"track","id":"3135556","url":"https://www.deezer.com/track/3135556",` +
		`"title":"Halo — Beyoncé","artists":["Beyoncé"],"album":"I Am... Sasha Fierce","duration_ms":261000,` +
		`"isrc":"USSM10804556","upc":null,"artwork":"https://e-cdns-images.dzcdn.net/images/cover/x.jpg",` +
		`"preview_url":"https://cdnt-preview.dzcdn.net/x.mp3","album_url":null}`
	if got := marshal(t, resp.Source); got != wantSource {
		t.Errorf("source = %s\nwant     %s", got, wantSource)
	}
	if got := resp.Targets.Keys(); !slices.Equal(got, []string{"tidal", "spotify", "apple_music", "youtube_music"}) {
		t.Errorf("target order = %v", got)
	}
	tidal := target(t, resp, "tidal")
	if tidal.Status != models.StatusOKLow || *tidal.Confidence != 0.8333333333333334 || len(tidal.Alternatives) != 1 ||
		*tidal.Alternatives[0].Title != "Halo (Live)" || tidal.Alternatives[0].Alternatives != nil {
		t.Errorf("tidal = %s", marshal(t, tidal))
	}
	if sp := target(t, resp, "spotify"); *sp.Confidence != 1 || *sp.Match != models.MatchISRC || sp.Artists != nil {
		t.Errorf("spotify = %s", marshal(t, sp))
	}
	if am := target(t, resp, "apple_music"); am.Status != models.StatusError || *am.Message != "apple_music: HTTP 503" {
		t.Errorf("apple_music = %s", marshal(t, am))
	}
	if !strings.Contains(rec.Body.String(), `"spotify":{"status":"ok","url":"https://open.spotify.com/track/4JehYebiI9JE8sR8MisGVb","confidence":1,"match":"isrc","message":null,"title":null,"artists":null,"alternatives":null}`) {
		t.Errorf("spotify target lost its nulls: %s", rec.Body)
	}
}

func TestConvertFiltersTargetsWithoutTouchingTheCache(t *testing.T) {
	env := newConvertServer(t)
	resp := mustOK(t, env.get(convertPath("url", nightcallURL, "targets", " spotify , ,qobuz")))
	if got := resp.Targets.Keys(); !slices.Equal(got, []string{"spotify"}) {
		t.Errorf("filtered targets = %v", got)
	}
	resp = mustOK(t, env.get(convertPath("url", nightcallURL, "targets", " , ")))
	if resp.Targets.Len() != 0 || !strings.Contains(marshal(t, resp), `"targets":{}`) {
		t.Errorf("blank filter = %s, want no targets", marshal(t, resp.Targets))
	}
	resp = mustOK(t, env.get(convertPath("url", nightcallURL, "targets", "")))
	if got := resp.Targets.Keys(); !slices.Equal(got, []string{"spotify", "deezer"}) {
		t.Errorf("empty targets parameter filtered: %v", got)
	}
	cachedResp := mustOK(t, env.get(convertPath("url", nightcallURL)))
	if got := cachedResp.Targets.Keys(); !cachedResp.Cache.Hit || !slices.Equal(got, []string{"spotify", "deezer"}) {
		t.Errorf("cache after filtered calls: hit = %v, targets = %v", cachedResp.Cache.Hit, got)
	}
}

func TestConvertFiltersCachedTargets(t *testing.T) {
	env := pythonCacheServer(t)
	resp := mustOK(t, env.get(convertPath("url", "https://www.deezer.com/track/3135556", "targets", "youtube_music,tidal")))
	if got := resp.Targets.Keys(); !slices.Equal(got, []string{"tidal", "youtube_music"}) {
		t.Errorf("filtered cached targets = %v", got)
	}
}

func isrcProbe(t *testing.T, kind models.MatchType, value string) func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
	return func(_ context.Context, meta models.ResolvedContent, ct models.ContentType) ([]models.SearchHit, error) {
		t.Helper()
		switch kind {
		case models.MatchISRC:
			if ct != models.ContentTypeTrack || meta.ISRC == nil || *meta.ISRC != value || meta.UPC != nil {
				t.Errorf("probe = %+v, %s", meta, ct)
			}
		case models.MatchUPC:
			if ct != models.ContentTypeAlbum || meta.UPC == nil || *meta.UPC != value || meta.ISRC != nil {
				t.Errorf("probe = %+v, %s", meta, ct)
			}
		}
		return nil, nil
	}
}

func TestConvertResolvesAnISRCInLookupOrder(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	ask := func(id string, meta models.ResolvedContent) bool {
		if meta.Service != "" {
			return false
		}
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, id)
		return true
	}
	record := func(id string, hits ...models.SearchHit) func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
		probe := isrcProbe(t, models.MatchISRC, "FR6V81200001")
		return func(ctx context.Context, meta models.ResolvedContent, ct models.ContentType) ([]models.SearchHit, error) {
			if !ask(id, meta) {
				return nil, nil
			}
			_, _ = probe(ctx, meta, ct)
			return hits, nil
		}
	}
	spotify, bandcamp, qobuz, tidal, deezer := newFakeAdapter("spotify"), newFakeAdapter("bandcamp"), newFakeAdapter("qobuz"), newFakeAdapter("tidal"), newFakeAdapter("deezer")
	deezer.search = record("deezer", models.SearchHit{Service: "deezer", URL: "https://www.deezer.com/track/9", Match: models.MatchMetadata})
	spotify.search = record("spotify")
	tidal.search = func(_ context.Context, meta models.ResolvedContent, _ models.ContentType) ([]models.SearchHit, error) {
		ask("tidal", meta)
		return nil, &adapters.AdapterError{Service: "tidal", Message: "HTTP 500"}
	}
	qobuz.search = record("qobuz", models.SearchHit{Service: "qobuz", URL: "", Match: models.MatchISRC})
	bandcamp.search = record("bandcamp", models.SearchHit{Service: "bandcamp", URL: nightcallURL, Match: models.MatchISRC})
	tidal.resolve = resolvingTo(nightcall())
	env := newTestServer(t, withAdapters(spotify, bandcamp, qobuz, tidal, deezer))

	resp := mustOK(t, env.get(convertPath("url", "isrc:fr6v8-1200001", "share", "true")))
	if resp.Source.Title != "Nightcall" {
		t.Errorf("source = %q", resp.Source.Title)
	}
	if want := []string{"deezer", "spotify", "tidal", "qobuz", "bandcamp"}; !slices.Equal(asked, want) {
		t.Errorf("asked %v, want %v", asked, want)
	}
	if got, err := env.mr.Get("id:isrc:FR6V81200001"); err != nil || got != `"`+nightcallURL+`"` {
		t.Errorf("id cache = %q, %v", got, err)
	}
	row, err := env.srv.Shares.PeekConversion(context.Background(), resp.Share.ID)
	if err != nil || row.SourceURL != nightcallURL {
		t.Errorf("share row = %+v, %v; want the resolved URL", row, err)
	}

	asked = nil
	mustOK(t, env.get(convertPath("url", "FR6V81200001")))
	if len(asked) != 0 {
		t.Errorf("cached identifier searched again: %v", asked)
	}
}

func TestConvertSkipsAdaptersThatCannotLookUpTheIdentifier(t *testing.T) {
	deezer, spotify, tidal := newFakeAdapter("deezer"), newFakeAdapter("spotify"), newFakeAdapter("tidal")
	deezer.caps.Album = false
	deezer.search = func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
		t.Error("deezer asked for an album")
		return nil, nil
	}
	spotify.search = func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
		return nil, errors.New("connection reset")
	}
	tidal.search = isrcProbe(t, models.MatchUPC, "602537518357")
	env := newTestServer(t, withAdapters(deezer, spotify, tidal))
	assertError(t, env.get(convertPath("url", "upc:602537518357")), http.StatusNotFound,
		"source_unavailable", "no match found for upc: 602537518357")
}

func TestConvertIgnoresANonStringIdentifierCacheEntry(t *testing.T) {
	tidal, spotify, deezer := convertStubs()
	deezer.search = hitting(models.SearchHit{Service: "deezer", URL: nightcallURL, Match: models.MatchISRC})
	env := newTestServer(t, withAdapters(tidal, spotify, deezer))
	if err := env.mr.Set("id:isrc:FR6V81200001", `{"url": "https://example.com"}`); err != nil {
		t.Fatal(err)
	}
	resp := mustOK(t, env.get(convertPath("url", "FR6V81200001")))
	if resp.Source.Title != "Nightcall" {
		t.Errorf("source = %q", resp.Source.Title)
	}
	if got, _ := env.mr.Get("id:isrc:FR6V81200001"); got != `"`+nightcallURL+`"` {
		t.Errorf("id cache = %q", got)
	}
}

type sseEvent struct {
	name string
	data string
}

func parseEvents(t *testing.T, body string) []sseEvent {
	t.Helper()
	var out []sseEvent
	for block := range strings.SplitSeq(strings.TrimSpace(body), "\n\n") {
		var ev sseEvent
		for line := range strings.SplitSeq(block, "\n") {
			name, value, ok := strings.Cut(line, ": ")
			switch {
			case !ok:
				t.Fatalf("malformed line %q in %q", line, body)
			case name == "event":
				ev.name = value
			case name == "data":
				ev.data = value
			}
		}
		out = append(out, ev)
	}
	return out
}

func eventNames(events []sseEvent) []string {
	names := make([]string, len(events))
	for i, ev := range events {
		names[i] = ev.name
	}
	return names
}

type sourcePayload struct {
	Source  models.SourceContent `json:"source"`
	Pending []string             `json:"pending"`
}

type targetPayload struct {
	Service string              `json:"service"`
	Result  models.TargetResult `json:"result"`
}

func decodeEvent[T any](t *testing.T, ev sseEvent) T {
	t.Helper()
	var v T
	if err := models.Unmarshal([]byte(ev.data), &v); err != nil {
		t.Fatalf("decode %s %q: %v", ev.name, ev.data, err)
	}
	return v
}

func TestStreamSendsSourceThenEachTargetThenTheWholeResult(t *testing.T) {
	env := newConvertServer(t)
	rec := env.get(streamPath(nightcallURL))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	for name, want := range map[string]string{
		"Content-Type":          "text/event-stream; charset=utf-8",
		"Cache-Control":         "no-cache",
		"X-Accel-Buffering":     "no",
		"X-Ratelimit-Limit":     "1000",
		"X-Ratelimit-Remaining": "999",
	} {
		if got := rec.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if !rec.Flushed {
		t.Error("stream never flushed")
	}
	events := parseEvents(t, rec.Body.String())
	if got := eventNames(events); !slices.Equal(got, []string{"source", "target", "target", "done"}) {
		t.Fatalf("events = %v", got)
	}
	src := decodeEvent[sourcePayload](t, events[0])
	if src.Source.Title != "Nightcall" || !slices.Equal(src.Pending, []string{"spotify", "deezer"}) {
		t.Errorf("source event = %s", events[0].data)
	}
	statuses := map[string]models.Status{}
	for _, ev := range events[1:3] {
		p := decodeEvent[targetPayload](t, ev)
		statuses[p.Service] = p.Result.Status
	}
	if statuses["spotify"] != models.StatusOK || statuses["deezer"] != models.StatusNotFound || len(statuses) != 2 {
		t.Errorf("target statuses = %v", statuses)
	}
	done := decodeEvent[models.ConvertResponse](t, events[3])
	if done.Cache.Hit || done.Cache.TTLSeconds != int(env.srv.Settings.CacheTTL/time.Second) {
		t.Errorf("done cache = %+v", done.Cache)
	}
	if got := done.Targets.Keys(); !slices.Equal(got, []string{"spotify", "deezer"}) {
		t.Errorf("done targets = %v", got)
	}

	plain := mustOK(t, env.get(convertPath("url", nightcallURL)))
	if !plain.Cache.Hit {
		t.Error("stream did not fill the cache")
	}
	if got, want := marshal(t, plain.Targets), marshal(t, done.Targets); got != want {
		t.Errorf("cached targets = %s, want %s", got, want)
	}
}

func TestStreamSendsTheTargetPreviewInDone(t *testing.T) {
	tidal, spotify, deezer := convertStubs()
	hit := spotifyISRCHit
	hit.PreviewURL = new("https://p.scdn.co/mp3-preview/x")
	spotify.search = hitting(hit)
	env := newTestServer(t, withAdapters(tidal, spotify, deezer))
	events := parseEvents(t, env.get(streamPath(nightcallURL)).Body.String())
	if src := decodeEvent[sourcePayload](t, events[0]); src.Source.PreviewURL != nil {
		t.Errorf("source event preview = %v, want null before the targets answer", *src.Source.PreviewURL)
	}
	done := decodeEvent[models.ConvertResponse](t, events[len(events)-1])
	if done.Source.PreviewURL == nil || *done.Source.PreviewURL != "https://p.scdn.co/mp3-preview/x" {
		t.Errorf("done preview = %v", done.Source.PreviewURL)
	}
}

func TestStreamOfACachedConversionReplaysIt(t *testing.T) {
	env := newConvertServer(t)
	first := mustOK(t, env.get(convertPath("url", nightcallURL)))
	events := parseEvents(t, env.get(streamPath(nightcallURL)).Body.String())
	if got := eventNames(events); !slices.Equal(got, []string{"source", "target", "target", "done"}) {
		t.Fatalf("events = %v", got)
	}
	src := decodeEvent[sourcePayload](t, events[0])
	if !slices.Equal(src.Pending, []string{"spotify", "deezer"}) || marshal(t, src.Source) != marshal(t, first.Source) {
		t.Errorf("source event = %s", events[0].data)
	}
	if p := decodeEvent[targetPayload](t, events[1]); p.Service != "spotify" || marshal(t, p.Result) != marshal(t, target(t, first, "spotify")) {
		t.Errorf("first target event = %s", events[1].data)
	}
	done := decodeEvent[models.ConvertResponse](t, events[3])
	if !done.Cache.Hit || done.Share != nil || done.Opens != nil {
		t.Errorf("done = %s", events[3].data)
	}
}

func TestStreamReplaysAPythonCacheEntryInItsOrder(t *testing.T) {
	env := pythonCacheServer(t)
	events := parseEvents(t, env.get(streamPath("https://www.deezer.com/track/3135556")).Body.String())
	want := []string{"tidal", "spotify", "apple_music", "youtube_music"}
	if src := decodeEvent[sourcePayload](t, events[0]); !slices.Equal(src.Pending, want) {
		t.Errorf("pending = %v", src.Pending)
	}
	var services []string
	for _, ev := range events[1 : len(events)-1] {
		services = append(services, decodeEvent[targetPayload](t, ev).Service)
	}
	if !slices.Equal(services, want) {
		t.Errorf("target events = %v", services)
	}
}

func TestStreamReportsAFailingServiceAsItsTarget(t *testing.T) {
	tidal, spotify, deezer := convertStubs()
	deezer.search = func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
		return nil, &adapters.AdapterError{Service: "deezer", Message: "boom"}
	}
	env := newTestServer(t, withAdapters(tidal, spotify, deezer))
	for _, ev := range parseEvents(t, env.get(streamPath(nightcallURL)).Body.String()) {
		if ev.name != "target" {
			continue
		}
		if p := decodeEvent[targetPayload](t, ev); p.Service == "deezer" {
			if p.Result.Status != models.StatusError || *p.Result.Message != "boom" {
				t.Errorf("deezer = %s", ev.data)
			}
			return
		}
	}
	t.Error("no deezer target event")
}

func TestStreamRejectsAnUnsupportedLinkBeforeItStarts(t *testing.T) {
	env := newConvertServer(t)
	rec := env.get(streamPath("https://example.com/x"))
	assertError(t, rec, http.StatusBadRequest, "unsupported_service", "")
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
}

func TestStreamReportsAMissingSourceBeforeItStarts(t *testing.T) {
	tidal, spotify, deezer := convertStubs()
	tidal.resolve = resolvingTo(nil)
	env := newTestServer(t, withAdapters(tidal, spotify, deezer))
	assertError(t, env.get(streamPath(nightcallURL)), http.StatusNotFound, "source_unavailable", "")
}

func TestConvertStreamStopsWhenClientLeaves(t *testing.T) {
	tidal := newFakeAdapter("tidal")
	tidal.resolve = resolvingTo(nightcall())
	cancelled := make(chan string, 2)
	release := make(chan struct{})
	blocking := func(id string) *fakeAdapter {
		a := newFakeAdapter(id)
		a.search = func(ctx context.Context, _ models.ResolvedContent, _ models.ContentType) ([]models.SearchHit, error) {
			select {
			case <-ctx.Done():
				cancelled <- id
				return nil, ctx.Err()
			case <-release:
				return nil, nil
			}
		}
		return a
	}
	env := newTestServer(t, withAdapters(tidal, blocking("spotify"), blocking("deezer")))
	returned := make(chan struct{})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(returned)
		env.srv.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	t.Cleanup(func() { close(release) })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+streamPath(nightcallURL), nil)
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
	line, err := bufio.NewReader(resp.Body).ReadString('\n')
	if err != nil || line != "event: source\n" {
		t.Fatalf("first line = %q, %v", line, err)
	}
	cancel()

	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("handler still running 1 s after the client left")
	}
	seen := map[string]bool{}
	for range 2 {
		select {
		case id := <-cancelled:
			seen[id] = true
		case <-time.After(time.Second):
			t.Fatalf("adapters that saw cancellation: %v", seen)
		}
	}
	if keys := cacheKeys(env); len(keys) != 0 {
		t.Errorf("cached %v after the client left", keys)
	}
	if logs := env.logs.String(); strings.Contains(logs, `"level":"ERROR"`) {
		t.Errorf("client leaving logged as an error:\n%s", logs)
	}
}

type brokenPipeWriter struct {
	http.ResponseWriter
	writes, limit int
}

func (b *brokenPipeWriter) Write(p []byte) (int, error) {
	if b.writes >= b.limit {
		return 0, errors.New("write: broken pipe")
	}
	b.writes++
	return b.ResponseWriter.Write(p)
}

func (b *brokenPipeWriter) Unwrap() http.ResponseWriter { return b.ResponseWriter }

func TestStreamTreatsAFailedWriteAsTheClientLeaving(t *testing.T) {
	env := newConvertServer(t)
	rec := httptest.NewRecorder()
	env.srv.ServeHTTP(&brokenPipeWriter{ResponseWriter: rec, limit: 1}, httptest.NewRequest(http.MethodGet, streamPath(nightcallURL), nil))

	if events := parseEvents(t, rec.Body.String()); len(events) != 1 || events[0].name != "source" {
		t.Errorf("events = %v, want only source", eventNames(events))
	}
	logs := env.logs.String()
	if strings.Contains(logs, `"level":"ERROR"`) {
		t.Errorf("client leaving logged as an error:\n%s", logs)
	}
	if !strings.Contains(logs, `"msg":"request aborted"`) || !strings.Contains(logs, "broken pipe") {
		t.Errorf("no request aborted line with the write error:\n%s", logs)
	}
	if keys := cacheKeys(env); len(keys) != 0 {
		t.Errorf("cached %v after the client left", keys)
	}
}

func TestConvertRecoversFromPanickingIdentifierSearch(t *testing.T) {
	deezer, tidal := newFakeAdapter("deezer"), newFakeAdapter("tidal")
	deezer.search = func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
		panic(errors.New("nil pointer in deezer"))
	}
	tidal.search = hitting(models.SearchHit{Service: "tidal", URL: nightcallURL, Match: models.MatchISRC})
	tidal.resolve = resolvingTo(nightcall())
	env := newTestServer(t, withAdapters(deezer, tidal))
	resp := mustOK(t, env.get(convertPath("url", "FR6V81200001")))
	if resp.Source.Title != "Nightcall" {
		t.Errorf("source = %q", resp.Source.Title)
	}
}
