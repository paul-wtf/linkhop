package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

func matchPath(params ...string) string {
	q := url.Values{}
	for i := 0; i+1 < len(params); i += 2 {
		q.Set(params[i], params[i+1])
	}
	return "/api/v1/match?" + q.Encode()
}

func deezerTrack(id, title, album string) *models.ResolvedContent {
	return &models.ResolvedContent{
		Service: "deezer", ContentType: models.ContentTypeTrack, ID: id,
		URL: "https://www.deezer.com/track/" + id, Title: title,
		Artists: []string{"Kavinsky"}, Album: &album, DurationMS: new(257000),
	}
}

func resolvingByID(items ...*models.ResolvedContent) func(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error) {
	return func(_ context.Context, p adapters.ParsedURL) (*models.ResolvedContent, error) {
		for _, c := range items {
			if c.ID == p.ID {
				return c, nil
			}
		}
		return nil, nil
	}
}

func metadataHit(service string, c *models.ResolvedContent) models.SearchHit {
	return models.SearchHit{Service: service, ID: c.ID, URL: c.URL, Match: models.MatchMetadata}
}

type matchFixture struct {
	deezer, spotify     *fakeAdapter
	deezerSearches      atomic.Int32
	spotifySearches     atomic.Int32
	deezerTrack, nightc *models.ResolvedContent
}

func newMatchFixture() *matchFixture {
	f := &matchFixture{deezer: newFakeAdapter("deezer"), spotify: newFakeAdapter("spotify")}
	f.deezerTrack = deezerTrack("3135556", "Nightcall", "OutRun")
	f.deezerTrack.ISRC = new("FR6V81200001")
	f.nightc = &models.ResolvedContent{
		Service: "spotify", ContentType: models.ContentTypeTrack, ID: "6habFhsOp2NvshLv26DqMb",
		URL: "https://open.spotify.com/track/6habFhsOp2NvshLv26DqMb", Title: "Nightcall",
		Artists: []string{"Kavinsky"}, Album: new("OutRun"), DurationMS: new(257000), ISRC: new("FR6V81200001"),
	}
	f.deezer.resolve = resolvingByID(f.deezerTrack)
	f.deezer.search = f.counting(&f.deezerSearches, hitting(metadataHit("deezer", f.deezerTrack)))
	f.spotify.resolve = resolvingByID(f.nightc)
	f.spotify.search = f.counting(&f.spotifySearches, hitting(models.SearchHit{
		Service: "spotify", ID: f.nightc.ID, URL: f.nightc.URL, Confidence: 1, Match: models.MatchISRC,
	}))
	return f
}

func (*matchFixture) counting(n *atomic.Int32, next func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error)) func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
	return func(ctx context.Context, meta models.ResolvedContent, target models.ContentType) ([]models.SearchHit, error) {
		n.Add(1)
		return next(ctx, meta, target)
	}
}

func (f *matchFixture) server(t *testing.T) *testEnv {
	t.Helper()
	return newTestServer(t, withAdapters(f.spotify, f.deezer))
}

func TestMatchTrackConvertsAndCaches(t *testing.T) {
	f := newMatchFixture()
	env := f.server(t)
	resp := mustOK(t, env.get(matchPath("type", "track", "artist", "Kavinsky", "title", "Nightcall", "share", "true")))
	if resp.Source.Service != "deezer" || resp.Source.Title != "Nightcall" {
		t.Errorf("source = %+v", resp.Source)
	}
	if sp := target(t, resp, "spotify"); sp.Status != models.StatusOK {
		t.Errorf("spotify = %s", marshal(t, sp))
	}
	if resp.Share == nil || !strings.HasSuffix(resp.Share.URL, "/c/"+resp.Share.ID) {
		t.Errorf("share = %+v", resp.Share)
	}

	const key = "match:deezer+spotify:track:kavinsky:nightcall:"
	stored, err := env.mr.Get(key)
	if err != nil || stored != `"https://www.deezer.com/track/3135556"` {
		t.Errorf("stored %s = %q, %v", key, stored, err)
	}
	if got := env.mr.TTL(key); got != time.Hour {
		t.Errorf("stored TTL = %v, want 1h", got)
	}

	before := f.deezerSearches.Load()
	again := mustOK(t, env.get(matchPath("type", "track", "artist", "  kavinsky ", "title", "NIGHTCALL")))
	if !again.Cache.Hit {
		t.Error("second call missed the conversion cache")
	}
	if got := f.deezerSearches.Load(); got != before {
		t.Errorf("deezer searched %d more times, want a cached match", got-before)
	}
}

func TestMatchDefaultsToTrackAndPassesTargetsAndShare(t *testing.T) {
	env := newMatchFixture().server(t)
	resp := mustOK(t, env.get(matchPath("title", "Nightcall", "targets", "spotify")))
	if got := resp.Targets.Keys(); !slices.Equal(got, []string{"spotify"}) {
		t.Errorf("targets = %v", got)
	}
	if resp.Source.ContentType != models.ContentTypeTrack || resp.Share != nil {
		t.Errorf("source type = %q, share = %v", resp.Source.ContentType, resp.Share)
	}
	if rec := env.get(matchPath("title", "Nightcall")); rec.Header().Get("X-RateLimit-Limit") == "" {
		t.Error("match skipped the rate limiter")
	}
}

func TestMatchAlbumHintBreaksATieBetweenTracks(t *testing.T) {
	f := newMatchFixture()
	single, albumCut := deezerTrack("111", "Nightcall", "Nightcall EP"), deezerTrack("222", "Nightcall", "OutRun")
	f.deezer.resolve = resolvingByID(single, albumCut)
	f.deezer.search = hitting(metadataHit("deezer", single), metadataHit("deezer", albumCut))
	resp := mustOK(t, f.server(t).get(matchPath("artist", "Kavinsky", "title", "Nightcall", "album", "OutRun")))
	if resp.Source.ID != "222" {
		t.Errorf("source id = %q, want the OutRun cut", resp.Source.ID)
	}
}

func TestMatchWithoutAnAlbumHintKeepsTheFirstOfEqualCandidates(t *testing.T) {
	f := newMatchFixture()
	single, albumCut := deezerTrack("111", "Nightcall", "Nightcall EP"), deezerTrack("222", "Nightcall", "OutRun")
	f.deezer.resolve = resolvingByID(single, albumCut)
	f.deezer.search = hitting(metadataHit("deezer", single), metadataHit("deezer", albumCut))
	resp := mustOK(t, f.server(t).get(matchPath("artist", "Kavinsky", "title", "Nightcall")))
	if resp.Source.ID != "111" {
		t.Errorf("source id = %q, want the first candidate", resp.Source.ID)
	}
}

func TestMatchFallsBackToTheNextAdapterWhenTheFirstFails(t *testing.T) {
	failures := map[string]func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error){
		"error": func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
			return nil, &adapters.AdapterError{Service: "deezer", Message: "boom"}
		},
		"panic": func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
			panic("boom")
		},
	}
	for name, search := range failures {
		t.Run(name, func(t *testing.T) {
			f := newMatchFixture()
			f.deezer.search = search
			resp := mustOK(t, f.server(t).get(matchPath("artist", "Kavinsky", "title", "Nightcall")))
			if resp.Source.Service != "spotify" {
				t.Errorf("source service = %q, want spotify", resp.Source.Service)
			}
		})
	}
}

func TestMatchSkipsCandidatesThatFailToResolve(t *testing.T) {
	f := newMatchFixture()
	broken, good := deezerTrack("111", "Nightcall", "OutRun"), deezerTrack("222", "Nightcall", "OutRun")
	f.deezer.search = hitting(metadataHit("deezer", broken), metadataHit("deezer", good), metadataHit("deezer", deezerTrack("333", "Nightcall", "OutRun")))
	f.deezer.resolve = func(_ context.Context, p adapters.ParsedURL) (*models.ResolvedContent, error) {
		switch p.ID {
		case "111":
			panic("boom")
		case "333":
			return nil, errors.New("gone")
		}
		return good, nil
	}
	resp := mustOK(t, f.server(t).get(matchPath("artist", "Kavinsky", "title", "Nightcall")))
	if resp.Source.ID != "222" {
		t.Errorf("source id = %q", resp.Source.ID)
	}
}

func TestMatchKeepsLookingAfterAWeakCandidate(t *testing.T) {
	f := newMatchFixture()
	weak := deezerTrack("9", "Nightcall", "OutRun")
	weak.Artists = []string{"Someone Else"}
	weak.DurationMS = nil
	f.deezer.resolve = resolvingByID(weak)
	f.deezer.search = hitting(metadataHit("deezer", weak))
	resp := mustOK(t, f.server(t).get(matchPath("artist", "Kavinsky", "title", "Nightcall")))
	if resp.Source.Service != "spotify" {
		t.Errorf("source service = %q, want spotify's better candidate", resp.Source.Service)
	}
}

func TestMatchReturnsALowConfidenceCandidateWhenNothingBetterExists(t *testing.T) {
	f := newMatchFixture()
	weak := deezerTrack("9", "Nightcall", "OutRun")
	weak.Artists = []string{"Someone Else"}
	weak.DurationMS = nil
	f.deezer.resolve = resolvingByID(weak)
	f.deezer.search = hitting(metadataHit("deezer", weak))
	f.spotify.search = hitting()
	env := f.server(t)
	resp := mustOK(t, env.get(matchPath("artist", "Kavinsky", "title", "Nightcall")))
	if resp.Source.ID != "9" {
		t.Errorf("source id = %q", resp.Source.ID)
	}
	if !env.mr.Exists("match:deezer+spotify:track:kavinsky:nightcall:") {
		t.Error("the low-confidence match was not cached")
	}
}

func TestMatchArtistAcceptsTheArtistParamWithoutATitle(t *testing.T) {
	f := newMatchFixture()
	artist := &models.ResolvedContent{
		Service: "deezer", ContentType: models.ContentTypeArtist, ID: "27",
		URL: "https://www.deezer.com/artist/27", Title: "Kavinsky", Artists: []string{"Kavinsky"},
	}
	f.deezer.resolve = resolvingByID(artist)
	f.deezer.search = hitting(metadataHit("deezer", artist))
	env := f.server(t)
	resp := mustOK(t, env.get(matchPath("type", "artist", "artist", "Kavinsky")))
	if resp.Source.ContentType != models.ContentTypeArtist || resp.Source.Title != "Kavinsky" {
		t.Errorf("source = %+v", resp.Source)
	}
	if !env.mr.Exists("match:deezer+spotify:artist:kavinsky:kavinsky:") {
		t.Errorf("keys = %v", env.mr.Keys())
	}
}

func TestMatchRequiresATitle(t *testing.T) {
	env := newMatchFixture().server(t)
	assertError(t, env.get(matchPath("type", "track", "artist", "Kavinsky")), http.StatusBadRequest,
		"invalid_query", "title is required for track and album matches")
	assertError(t, env.get(matchPath("type", "album", "title", "  ")), http.StatusBadRequest,
		"invalid_query", "title is required for track and album matches")
	assertError(t, env.get(matchPath("type", "artist")), http.StatusBadRequest,
		"invalid_query", "artist or title is required for artist matches")
}

func TestMatchReturns404WhenNoCandidateMeetsTheThreshold(t *testing.T) {
	f := newMatchFixture()
	unrelated := deezerTrack("999", "Something Else Entirely", "")
	unrelated.Artists = []string{"Unknown Band"}
	unrelated.Album = nil
	unrelated.DurationMS = new(180000)
	f.deezer.resolve = resolvingByID(unrelated)
	f.deezer.search = hitting(metadataHit("deezer", unrelated))
	f.spotify.search = hitting()
	env := f.server(t)
	assertError(t, env.get(matchPath("type", "track", "artist", "Kavinsky", "title", "Nightcall")),
		http.StatusNotFound, "source_unavailable", "no matching content found")
	for _, k := range env.mr.Keys() {
		if strings.HasPrefix(k, "match:") {
			t.Errorf("a failed match was cached under %s", k)
		}
	}
}

func TestMatchSkipsServicesThatCannotSearchTheType(t *testing.T) {
	f := newMatchFixture()
	f.deezer.caps = adapters.Capabilities{Album: true}
	var queried atomic.Bool
	f.deezer.search = func(_ context.Context, meta models.ResolvedContent, _ models.ContentType) ([]models.SearchHit, error) {
		if meta.Service == "" {
			queried.Store(true)
		}
		return nil, nil
	}
	resp := mustOK(t, f.server(t).get(matchPath("artist", "Kavinsky", "title", "Nightcall")))
	if queried.Load() || resp.Source.Service != "spotify" {
		t.Errorf("deezer was asked to match = %v, source service = %q", queried.Load(), resp.Source.Service)
	}
}

func TestMatchUsesACachedURLOnlyWhenItIsAString(t *testing.T) {
	f := newMatchFixture()
	env := f.server(t)
	const key = "match:deezer+spotify:track:kavinsky:nightcall:"
	if err := env.mr.Set(key, `{"url": 1}`); err != nil {
		t.Fatal(err)
	}
	mustOK(t, env.get(matchPath("artist", "Kavinsky", "title", "Nightcall")))
	if f.deezerSearches.Load() != 1 {
		t.Errorf("deezer searches = %d, want the object treated as a miss", f.deezerSearches.Load())
	}

	f = newMatchFixture()
	env = f.server(t)
	if err := env.mr.Set(key, `"https://www.deezer.com/track/3135556"`); err != nil {
		t.Fatal(err)
	}
	mustOK(t, env.get(matchPath("artist", "Kavinsky", "title", "Nightcall")))
	if f.deezerSearches.Load() != 0 {
		t.Errorf("deezer searches = %d, want a cached match", f.deezerSearches.Load())
	}
}

func TestMatchKeyLowercasesLikePython(t *testing.T) {
	for _, tc := range []struct {
		params []string
		key    string
	}{
		{[]string{"title", "ΕΛΛΑΣ", "artist", "ΟΔΥΣΣΕΥΣ", "album", "Σ"}, "match:deezer+spotify:track:οδυσσευς:ελλας:σ"},
		{[]string{"title", "İstanbul"}, "match:deezer+spotify:track::i\xcc\x87stanbul:"},
	} {
		f := newMatchFixture()
		env := f.server(t)
		if err := env.mr.Set(tc.key, `"https://www.deezer.com/track/3135556"`); err != nil {
			t.Fatal(err)
		}
		mustOK(t, env.get(matchPath(tc.params...)))
		if f.deezerSearches.Load() != 0 {
			t.Errorf("%v: deezer was searched, want the entry under %q", tc.params, tc.key)
		}
	}
}

func TestMatchCollapsesWhitespaceInTheQuery(t *testing.T) {
	f := newMatchFixture()
	var seen models.ResolvedContent
	f.deezer.search = func(_ context.Context, meta models.ResolvedContent, _ models.ContentType) ([]models.SearchHit, error) {
		seen = meta
		return nil, nil
	}
	f.spotify.search = hitting()
	f.server(t).get(matchPath("artist", "  Kav\tinsky ", "title", " Night   call ", "album", "  "))
	if seen.Title != "Night call" || !slices.Equal(seen.Artists, []string{"Kav insky"}) || seen.Album != nil {
		t.Errorf("query = %+v", seen)
	}
}

func TestMatchValidatesItsParameters(t *testing.T) {
	env := newMatchFixture().server(t)
	tests := []struct {
		name    string
		params  []string
		message string
	}{
		{"unknown type", []string{"type", "song", "title", "x"}, "type: input should be 'track', 'album' or 'artist'"},
		{"empty title", []string{"title", ""}, "title: string should have at least 1 character"},
		{"long title", []string{"title", strings.Repeat("x", 201)}, "title: string should have at most 200 characters"},
		{"empty artist", []string{"title", "x", "artist", ""}, "artist: string should have at least 1 character"},
		{"long album", []string{"title", "x", "album", strings.Repeat("x", 201)}, "album: string should have at most 200 characters"},
		{"bad share", []string{"title", "x", "share", "maybe"}, "share: input should be a valid boolean"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertError(t, env.get(matchPath(tc.params...)), http.StatusUnprocessableEntity, "invalid_request", tc.message)
		})
	}
	for _, params := range [][]string{
		{"title", strings.Repeat("ü", 200)},
		{"title", "Nightcall", "album", ""},
	} {
		if rec := env.get(matchPath(params...)); rec.Code == http.StatusUnprocessableEntity {
			t.Errorf("%.40v: rejected: %s", params, rec.Body)
		}
	}
}
