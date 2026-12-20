package pipeline_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/apperr"
	"github.com/paul-wtf/linkhop/backend-go/internal/metrics"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
	"github.com/paul-wtf/linkhop/backend-go/internal/pipeline"
)

type fakeAdapter struct {
	id      string
	resolve func(ctx context.Context, parsed adapters.ParsedURL) (*models.ResolvedContent, error)
	search  func(ctx context.Context, meta models.ResolvedContent, target models.ContentType) ([]models.SearchHit, error)
}

func (f *fakeAdapter) ServiceID() string { return f.id }

func (f *fakeAdapter) Capabilities() adapters.Capabilities {
	return adapters.Capabilities{Track: true, Album: true, Artist: true}
}

func (f *fakeAdapter) Resolve(ctx context.Context, parsed adapters.ParsedURL) (*models.ResolvedContent, error) {
	if f.resolve == nil {
		return nil, nil
	}
	return f.resolve(ctx, parsed)
}

func (f *fakeAdapter) Search(ctx context.Context, meta models.ResolvedContent, target models.ContentType) ([]models.SearchHit, error) {
	if f.search == nil {
		return nil, nil
	}
	return f.search(ctx, meta, target)
}

func resolveValue(m *models.ResolvedContent) func(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error) {
	return func(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error) { return m, nil }
}

func resolveByID(byID map[string]models.ResolvedContent) func(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error) {
	return func(_ context.Context, p adapters.ParsedURL) (*models.ResolvedContent, error) {
		m, ok := byID[p.ID]
		if !ok {
			return nil, nil
		}
		return &m, nil
	}
}

func searchHits(hits ...models.SearchHit) func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
	return func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
		return hits, nil
	}
}

func searchErr(err error) func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
	return func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
		return nil, err
	}
}

func sourceMeta() models.ResolvedContent {
	return models.ResolvedContent{
		Service: "tidal", ContentType: models.ContentTypeTrack, ID: "1",
		URL: "https://tidal.com/track/1", Title: "Nightcall",
		Artists: []string{"Kavinsky"}, Album: new("Outrun"),
		DurationMS: new(257000), ISRC: new("FR6V81200001"),
	}
}

func targetMeta(service, title string, durationMS *int, artists ...string) models.ResolvedContent {
	if artists == nil {
		artists = []string{"Kavinsky"}
	}
	return models.ResolvedContent{
		Service: service, ContentType: models.ContentTypeTrack, ID: "x",
		URL: "https://" + service + "/x", Title: title,
		Artists: artists, DurationMS: durationMS,
	}
}

func isrcHit(service, id string) models.SearchHit {
	return models.SearchHit{
		Service: service, ID: id, URL: "https://" + service + "/track/" + id,
		Confidence: 1.0, Match: models.MatchISRC,
	}
}

func metaHit(service, id string) models.SearchHit {
	return models.SearchHit{
		Service: service, ID: id, URL: "https://" + service + "/track/" + id,
		Match: models.MatchMetadata,
	}
}

func tidalSource() *fakeAdapter {
	m := sourceMeta()
	return &fakeAdapter{id: "tidal", resolve: resolveValue(&m)}
}

func trackURL() adapters.ParsedURL {
	return adapters.ParsedURL{Service: "tidal", Type: models.ContentTypeTrack, ID: "1"}
}

func convert(t *testing.T, list ...adapters.ServiceAdapter) pipeline.Result {
	t.Helper()
	p := pipeline.New(adapters.NewRegistry(list...), nil)
	res, err := p.Convert(t.Context(), trackURL())
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	return res
}

func target(t *testing.T, res pipeline.Result, id string) pipeline.Outcome {
	t.Helper()
	for _, n := range res.Targets {
		if n.ID == id {
			return n.Outcome
		}
	}
	t.Fatalf("no target %q in %v", id, res.Targets)
	return pipeline.Outcome{}
}

func TestResolvesAndSearches(t *testing.T) {
	spotify := &fakeAdapter{id: "spotify", search: searchHits(isrcHit("spotify", "sp1"))}
	deezer := &fakeAdapter{id: "deezer", search: searchHits(isrcHit("deezer", "dz1"))}

	res := convert(t, tidalSource(), spotify, deezer)

	if res.Source.Title != "Nightcall" {
		t.Fatalf("source title = %q", res.Source.Title)
	}
	sp := target(t, res, "spotify")
	if sp.Status != models.StatusOK || sp.Match == nil || *sp.Match != models.MatchISRC {
		t.Fatalf("spotify = %+v", sp)
	}
	if sp.Confidence == nil || *sp.Confidence != 1.0 {
		t.Fatalf("spotify confidence = %v", sp.Confidence)
	}
	if sp.URL == nil || *sp.URL != "https://spotify/track/sp1" {
		t.Fatalf("spotify url = %v", sp.URL)
	}
	if target(t, res, "deezer").Status != models.StatusOK {
		t.Fatalf("deezer = %+v", target(t, res, "deezer"))
	}
}

func TestUPCHitIsAnIdentifierMatch(t *testing.T) {
	hit := isrcHit("spotify", "sp1")
	hit.Match = models.MatchUPC
	res := convert(t, tidalSource(), &fakeAdapter{id: "spotify", search: searchHits(hit)})

	sp := target(t, res, "spotify")
	if sp.Status != models.StatusOK || *sp.Match != models.MatchUPC || *sp.Confidence != 1.0 {
		t.Fatalf("spotify = %+v", sp)
	}
}

func TestIdentifierHitWinsOverMetadataHits(t *testing.T) {
	var resolved atomic.Int32
	spotify := &fakeAdapter{
		id:     "spotify",
		search: searchHits(metaHit("spotify", "m1"), isrcHit("spotify", "i1")),
		resolve: func(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error) {
			resolved.Add(1)
			return nil, nil
		},
	}
	res := convert(t, tidalSource(), spotify)

	sp := target(t, res, "spotify")
	if sp.URL == nil || *sp.URL != "https://spotify/track/i1" {
		t.Fatalf("url = %v", sp.URL)
	}
	if resolved.Load() != 0 {
		t.Fatalf("resolved %d candidates for an identifier match", resolved.Load())
	}
}

func TestSourceNotFound(t *testing.T) {
	tidal := &fakeAdapter{id: "tidal", resolve: resolveValue(nil)}
	p := pipeline.New(adapters.NewRegistry(tidal), nil)
	parsed := adapters.ParsedURL{Service: "tidal", Type: models.ContentTypeTrack, ID: "missing"}

	_, err := p.Convert(t.Context(), parsed)

	nf, ok := errors.AsType[*apperr.NotFoundError](err)
	if !ok {
		t.Fatalf("err = %v, want NotFoundError", err)
	}
	if nf.Message != "source not found: tidal/track/missing" {
		t.Fatalf("message = %q", nf.Message)
	}
}

func TestUnknownSourceService(t *testing.T) {
	p := pipeline.New(adapters.NewRegistry(&fakeAdapter{id: "spotify"}), nil)

	_, err := p.Convert(t.Context(), trackURL())

	nf, ok := errors.AsType[*apperr.NotFoundError](err)
	if !ok {
		t.Fatalf("err = %v, want NotFoundError", err)
	}
	if nf.Message != "no adapter for source service: tidal" {
		t.Fatalf("message = %q", nf.Message)
	}
}

func TestSourceAdapterErrorPropagates(t *testing.T) {
	boom := &adapters.AdapterError{Service: "tidal", Message: "down"}
	tidal := &fakeAdapter{
		id: "tidal",
		resolve: func(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error) {
			return nil, boom
		},
	}
	p := pipeline.New(adapters.NewRegistry(tidal), nil)

	_, err := p.Convert(t.Context(), trackURL())

	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
}

func TestPartialResultsOnAdapterError(t *testing.T) {
	good := &fakeAdapter{id: "spotify", search: searchHits(isrcHit("spotify", "sp1"))}
	bad := &fakeAdapter{id: "deezer", search: searchErr(&adapters.AdapterError{Service: "deezer", Message: "boom"})}

	res := convert(t, tidalSource(), good, bad)

	if target(t, res, "spotify").Status != models.StatusOK {
		t.Fatalf("spotify = %+v", target(t, res, "spotify"))
	}
	dz := target(t, res, "deezer")
	if dz.Status != models.StatusError || dz.Message == nil || *dz.Message != "boom" {
		t.Fatalf("deezer = %+v", dz)
	}
}

func TestPlainErrorBecomesUnexpected(t *testing.T) {
	bad := &fakeAdapter{id: "deezer", search: searchErr(errors.New("socket closed"))}

	res := convert(t, tidalSource(), bad)

	dz := target(t, res, "deezer")
	if dz.Status != models.StatusError || dz.Message == nil || *dz.Message != "unexpected: socket closed" {
		t.Fatalf("deezer = %+v", dz)
	}
}

func TestSkipsSourceServiceInTargets(t *testing.T) {
	res := convert(t, tidalSource())

	if len(res.Targets) != 0 {
		t.Fatalf("targets = %v", res.Targets)
	}
}

func TestMetadataHitIsScoredAndMarkedOK(t *testing.T) {
	spotify := &fakeAdapter{
		id:      "spotify",
		search:  searchHits(metaHit("spotify", "sp1")),
		resolve: resolveByID(map[string]models.ResolvedContent{"sp1": targetMeta("spotify", "Nightcall", new(257000))}),
	}

	res := convert(t, tidalSource(), spotify)

	sp := target(t, res, "spotify")
	if sp.Status != models.StatusOK || *sp.Match != models.MatchMetadata {
		t.Fatalf("spotify = %+v", sp)
	}
	if sp.Confidence == nil || *sp.Confidence < 0.95 {
		t.Fatalf("confidence = %v", sp.Confidence)
	}
}

func TestLowConfidenceIsMarkedOKLow(t *testing.T) {
	spotify := &fakeAdapter{
		id:      "spotify",
		search:  searchHits(metaHit("spotify", "sp1")),
		resolve: resolveByID(map[string]models.ResolvedContent{"sp1": targetMeta("spotify", "Daybreak", new(250000))}),
	}

	res := convert(t, tidalSource(), spotify)

	sp := target(t, res, "spotify")
	if sp.Status != models.StatusOKLow || *sp.Match != models.MatchMetadata {
		t.Fatalf("spotify = %+v", sp)
	}
}

func TestMetadataHitBelowThresholdIsNotFound(t *testing.T) {
	spotify := &fakeAdapter{
		id:     "spotify",
		search: searchHits(metaHit("spotify", "sp1")),
		resolve: resolveByID(map[string]models.ResolvedContent{
			"sp1": targetMeta("spotify", "Completely Different", new(120000), "Someone Else"),
		}),
	}

	res := convert(t, tidalSource(), spotify)

	if got := target(t, res, "spotify"); got.Status != models.StatusNotFound {
		t.Fatalf("spotify = %+v", got)
	}
}

func TestEmptyHitsIsNotFound(t *testing.T) {
	res := convert(t, tidalSource(), &fakeAdapter{id: "spotify"})

	if got := target(t, res, "spotify"); got.Status != models.StatusNotFound {
		t.Fatalf("spotify = %+v", got)
	}
}

func TestResolveErrorOfACandidateDropsOnlyThatCandidate(t *testing.T) {
	spotify := &fakeAdapter{
		id:     "spotify",
		search: searchHits(metaHit("spotify", "sp1")),
		resolve: func(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error) {
			return nil, &adapters.AdapterError{Service: "spotify", Message: "resolve boom"}
		},
	}
	deezer := &fakeAdapter{id: "deezer", search: searchHits(isrcHit("deezer", "dz1"))}

	res := convert(t, tidalSource(), spotify, deezer)

	if got := target(t, res, "spotify"); got.Status != models.StatusNotFound {
		t.Fatalf("spotify = %+v", got)
	}
	if got := target(t, res, "deezer"); got.Status != models.StatusOK {
		t.Fatalf("deezer = %+v", got)
	}
}

func TestMetadataMatchCarriesTheMatchedTitleAndArtists(t *testing.T) {
	spotify := &fakeAdapter{
		id:     "spotify",
		search: searchHits(metaHit("spotify", "sp1")),
		resolve: resolveByID(map[string]models.ResolvedContent{
			"sp1": targetMeta("spotify", "Nightcall (Live)", new(257000), "Kavinsky", "Lovefoxxx"),
		}),
	}

	res := convert(t, tidalSource(), spotify)

	sp := target(t, res, "spotify")
	if sp.Title == nil || *sp.Title != "Nightcall (Live)" {
		t.Fatalf("title = %v", sp.Title)
	}
	if !slices.Equal(sp.Artists, []string{"Kavinsky", "Lovefoxxx"}) {
		t.Fatalf("artists = %v", sp.Artists)
	}
}

func TestMetadataMatchWithoutArtistsKeepsAnEmptyList(t *testing.T) {
	spotify := &fakeAdapter{
		id:     "spotify",
		search: searchHits(metaHit("spotify", "sp1")),
		resolve: resolveByID(map[string]models.ResolvedContent{
			"sp1": {Service: "spotify", ContentType: models.ContentTypeTrack, ID: "sp1", URL: "https://spotify/x", Title: "Nightcall", DurationMS: new(257000)},
		}),
	}

	res := convert(t, tidalSource(), spotify)

	sp := target(t, res, "spotify")
	if sp.Status == models.StatusNotFound {
		t.Fatalf("spotify = %+v", sp)
	}
	if sp.Artists == nil {
		t.Fatal("artists is nil, Python encodes () as []")
	}
	raw, err := json.Marshal(sp.ToModel())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"artists":[]`) {
		t.Fatalf("json = %s", raw)
	}
}

func TestIdentifierMatchCarriesNoTitle(t *testing.T) {
	res := convert(t, tidalSource(), &fakeAdapter{id: "spotify", search: searchHits(isrcHit("spotify", "sp1"))})

	sp := target(t, res, "spotify")
	if sp.Title != nil || sp.Artists != nil {
		t.Fatalf("spotify = %+v", sp)
	}
}

func appleHit(preview *string) models.SearchHit {
	h := metaHit("apple_music", "am1")
	h.PreviewURL = preview
	return h
}

func TestPreviewComesFromAConfidentMatch(t *testing.T) {
	apple := &fakeAdapter{
		id:      "apple_music",
		search:  searchHits(appleHit(new("https://preview/x.m4a"))),
		resolve: resolveByID(map[string]models.ResolvedContent{"am1": targetMeta("apple_music", "Nightcall", new(257000))}),
	}

	res := convert(t, tidalSource(), apple)

	if res.PreviewURL == nil || *res.PreviewURL != "https://preview/x.m4a" {
		t.Fatalf("preview = %v", res.PreviewURL)
	}
}

func TestPreviewOfAnUncertainMatchIsIgnored(t *testing.T) {
	apple := &fakeAdapter{
		id:     "apple_music",
		search: searchHits(appleHit(new("https://preview/x.m4a"))),
		resolve: resolveByID(map[string]models.ResolvedContent{
			"am1": targetMeta("apple_music", "Nightcall (Dustin N'Guyen Remix)", new(264000)),
		}),
	}

	res := convert(t, tidalSource(), apple)

	if got := target(t, res, "apple_music"); got.Status != models.StatusOKLow {
		t.Fatalf("apple_music = %+v", got)
	}
	if res.PreviewURL != nil {
		t.Fatalf("preview = %v", *res.PreviewURL)
	}
}

func TestPreviewPrefersTheSource(t *testing.T) {
	m := models.ResolvedContent{
		Service: "apple_music", ContentType: models.ContentTypeTrack, ID: "1",
		URL: "https://music.apple.com/de/song/1", Title: "Nightcall",
		Artists: []string{"Kavinsky"}, PreviewURL: new("https://preview/source.m4a"),
	}
	apple := &fakeAdapter{id: "apple_music", resolve: resolveValue(&m)}
	p := pipeline.New(adapters.NewRegistry(apple), nil)

	res, err := p.Convert(t.Context(), adapters.ParsedURL{Service: "apple_music", Type: models.ContentTypeTrack, ID: "1"})
	if err != nil {
		t.Fatal(err)
	}

	if res.PreviewURL == nil || *res.PreviewURL != "https://preview/source.m4a" {
		t.Fatalf("preview = %v", res.PreviewURL)
	}
}

func TestPreviewURLTreatsEmptyStringsAsAbsent(t *testing.T) {
	source := sourceMeta()
	source.PreviewURL = new("")
	targets := []pipeline.Outcome{
		{Status: models.StatusOKLow, PreviewURL: new("https://preview/low")},
		{Status: models.StatusOK, PreviewURL: new("")},
		{Status: models.StatusOK, PreviewURL: new("https://preview/ok")},
	}

	got := pipeline.PreviewURL(source, targets)

	if got == nil || *got != "https://preview/ok" {
		t.Fatalf("preview = %v", got)
	}
	if got := pipeline.PreviewURL(source, nil); got != nil {
		t.Fatalf("preview = %q, want nil", *got)
	}
}

func TestSearchTargetsDeliversEachServiceAsItAnswers(t *testing.T) {
	slow := &fakeAdapter{
		id: "spotify",
		search: func(ctx context.Context, _ models.ResolvedContent, _ models.ContentType) ([]models.SearchHit, error) {
			select {
			case <-time.After(50 * time.Millisecond):
			case <-ctx.Done():
			}
			return []models.SearchHit{isrcHit("spotify", "sp1")}, nil
		},
	}
	fast := &fakeAdapter{id: "deezer"}
	p := pipeline.New(adapters.NewRegistry(tidalSource(), slow, fast), nil)
	parsed := trackURL()

	if got := p.TargetIDs(parsed); !slices.Equal(got, []string{"spotify", "deezer"}) {
		t.Fatalf("TargetIDs = %v", got)
	}
	source, err := p.ResolveSource(t.Context(), parsed)
	if err != nil {
		t.Fatal(err)
	}
	var arrived []string
	for n := range p.SearchTargets(t.Context(), source, parsed) {
		arrived = append(arrived, fmt.Sprintf("%s:%s", n.ID, n.Outcome.Status))
	}

	if !slices.Equal(arrived, []string{"deezer:not_found", "spotify:ok"}) {
		t.Fatalf("arrived = %v", arrived)
	}
}

func TestConvertKeepsTheRegistrationOrder(t *testing.T) {
	slow := &fakeAdapter{
		id: "spotify",
		search: func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
			time.Sleep(50 * time.Millisecond)
			return nil, nil
		},
	}
	fast := &fakeAdapter{id: "deezer"}

	res := convert(t, tidalSource(), slow, fast)

	var ids []string
	for _, n := range res.Targets {
		ids = append(ids, n.ID)
	}
	if !slices.Equal(ids, []string{"spotify", "deezer"}) {
		t.Fatalf("ids = %v", ids)
	}
}

func TestCandidatesAreResolvedConcurrently(t *testing.T) {
	var arrived atomic.Int32
	allIn := make(chan struct{})
	spotify := &fakeAdapter{
		id:     "spotify",
		search: searchHits(metaHit("spotify", "sp1"), metaHit("spotify", "sp2"), metaHit("spotify", "sp3")),
		resolve: func(ctx context.Context, p adapters.ParsedURL) (*models.ResolvedContent, error) {
			if arrived.Add(1) == 3 {
				close(allIn)
			}
			select {
			case <-allIn:
			case <-time.After(2 * time.Second):
				return nil, errors.New("candidates were resolved one after another")
			}
			title := map[string]string{"sp1": "Nightcall (Live)", "sp2": "Nightcall", "sp3": "Nightcall (Acoustic)"}[p.ID]
			m := targetMeta("spotify", title, new(257000))
			return &m, nil
		},
	}

	res := convert(t, tidalSource(), spotify)

	sp := target(t, res, "spotify")
	if sp.Status != models.StatusOK || sp.URL == nil || *sp.URL != "https://spotify/track/sp2" {
		t.Fatalf("spotify = %+v", sp)
	}
}

func altPipeline(hits []models.SearchHit, metas map[string]models.ResolvedContent) pipeline.Result {
	source := models.ResolvedContent{
		Service: "spotify", ContentType: models.ContentTypeTrack, ID: "s1",
		URL: "https://open.spotify.com/track/s1", Title: "Nightcall",
		Artists: []string{"Kavinsky"}, Album: new("OutRun"), DurationMS: new(258000),
	}
	spotify := &fakeAdapter{id: "spotify", resolve: resolveValue(&source)}
	deezer := &fakeAdapter{id: "deezer", search: searchHits(hits...), resolve: resolveByID(metas)}
	p := pipeline.New(adapters.NewRegistry(spotify, deezer), nil)
	res, err := p.Convert(context.Background(), adapters.ParsedURL{Service: "spotify", Type: models.ContentTypeTrack, ID: "s1"})
	if err != nil {
		panic(err)
	}
	return res
}

func altMeta(id, title string, durationMS int) models.ResolvedContent {
	return models.ResolvedContent{
		Service: "deezer", ContentType: models.ContentTypeTrack, ID: id,
		URL: "https://www.deezer.com/track/" + id, Title: title,
		Artists: []string{"Kavinsky"}, DurationMS: &durationMS,
	}
}

func TestExposesAlternatives(t *testing.T) {
	d1, d2 := altMeta("d1", "Nightcall (Live)", 260000), altMeta("d2", "Nightcall (Acoustic)", 255000)
	hits := []models.SearchHit{
		{Service: "deezer", ID: "d1", URL: d1.URL, Match: models.MatchMetadata},
		{Service: "deezer", ID: "d2", URL: d2.URL, Match: models.MatchMetadata},
	}

	res := altPipeline(hits, map[string]models.ResolvedContent{"d1": d1, "d2": d2})

	tgt := target(t, res, "deezer")
	if tgt.Status != models.StatusOK && tgt.Status != models.StatusOKLow {
		t.Fatalf("status = %s", tgt.Status)
	}
	if len(tgt.Alternatives) != 1 {
		t.Fatalf("alternatives = %+v", tgt.Alternatives)
	}
	alt := tgt.Alternatives[0]
	if alt.URL == nil || *alt.URL == *tgt.URL {
		t.Fatalf("alternative url = %v, best = %v", alt.URL, tgt.URL)
	}
	if alt.Match == nil || *alt.Match != models.MatchMetadata || alt.Title == nil || alt.Confidence == nil {
		t.Fatalf("alternative = %+v", alt)
	}
}

func TestAlternativesAreCappedAtTwoAndDeduplicatedByURL(t *testing.T) {
	metas := map[string]models.ResolvedContent{
		"d1": altMeta("d1", "Nightcall", 258000),
		"d2": altMeta("d2", "Nightcall (Live)", 258000),
		"d3": altMeta("d3", "Nightcall (Live)", 258000),
		"d4": altMeta("d4", "Nightcall (Acoustic)", 258000),
		"d5": altMeta("d5", "Nightcall (Remix)", 258000),
	}
	hits := []models.SearchHit{
		{Service: "deezer", ID: "d1", URL: metas["d1"].URL, Match: models.MatchMetadata},
		{Service: "deezer", ID: "d2", URL: metas["d2"].URL, Match: models.MatchMetadata},
		{Service: "deezer", ID: "d3", URL: metas["d2"].URL, Match: models.MatchMetadata},
		{Service: "deezer", ID: "d4", URL: metas["d4"].URL, Match: models.MatchMetadata},
		{Service: "deezer", ID: "d5", URL: metas["d5"].URL, Match: models.MatchMetadata},
	}

	res := altPipeline(hits, metas)

	tgt := target(t, res, "deezer")
	if *tgt.URL != metas["d1"].URL {
		t.Fatalf("best = %s", *tgt.URL)
	}
	if len(tgt.Alternatives) != 2 {
		t.Fatalf("alternatives = %+v", tgt.Alternatives)
	}
	seen := map[string]bool{*tgt.URL: true}
	for _, a := range tgt.Alternatives {
		if seen[*a.URL] {
			t.Fatalf("duplicate url %s", *a.URL)
		}
		seen[*a.URL] = true
	}
}

func TestToModelLeavesAlternativesNilWhenAbsent(t *testing.T) {
	o := pipeline.Outcome{Status: models.StatusNotFound}

	m := o.ToModel()

	if m.Alternatives != nil || m.Artists != nil {
		t.Fatalf("model = %+v", m)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"status":"not_found","url":null,"confidence":null,"match":null,"message":null,"title":null,"artists":null,"alternatives":null}`
	if string(raw) != want {
		t.Fatalf("json = %s", raw)
	}
}

func TestToModelConvertsAlternatives(t *testing.T) {
	o := pipeline.Outcome{
		Status: models.StatusOK, URL: new("https://a"), Confidence: new(0.9), Match: new(models.MatchMetadata),
		Title: new("T"), Artists: []string{"A"},
		Alternatives: []pipeline.Outcome{{Status: models.StatusOKLow, URL: new("https://b"), Artists: []string{"B"}}},
	}

	m := o.ToModel()

	if len(m.Alternatives) != 1 || *m.Alternatives[0].URL != "https://b" || m.Alternatives[0].Status != models.StatusOKLow {
		t.Fatalf("model = %+v", m)
	}
	if m.Alternatives[0].Alternatives != nil {
		t.Fatalf("nested alternatives = %v", m.Alternatives[0].Alternatives)
	}
}

func TestSearchTargetsStopsOnCancel(t *testing.T) {
	var sawCancel [2]atomic.Bool
	blocking := func(i int, id string) *fakeAdapter {
		return &fakeAdapter{
			id: id,
			search: func(ctx context.Context, _ models.ResolvedContent, _ models.ContentType) ([]models.SearchHit, error) {
				<-ctx.Done()
				sawCancel[i].Store(ctx.Err() != nil)
				return nil, ctx.Err()
			},
		}
	}
	p := pipeline.New(adapters.NewRegistry(tidalSource(), blocking(0, "spotify"), blocking(1, "deezer")), nil)
	parsed := trackURL()
	source, err := p.ResolveSource(t.Context(), parsed)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	ch := p.SearchTargets(ctx, source, parsed)

	cancel()
	closed := make(chan struct{})
	go func() {
		for range ch {
		}
		close(closed)
	}()

	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("channel not closed within 1s of cancel")
	}
	for i := range sawCancel {
		if !sawCancel[i].Load() {
			t.Fatalf("adapter %d did not see a cancelled context", i)
		}
	}
}

func TestSearchTargetsDoesNotLeakGoroutinesWhenNobodyReads(t *testing.T) {
	fast := func(id string) *fakeAdapter {
		return &fakeAdapter{id: id, search: searchHits(isrcHit(id, "x"))}
	}
	p := pipeline.New(adapters.NewRegistry(tidalSource(), fast("spotify"), fast("deezer"), fast("qobuz")), nil)
	parsed := trackURL()
	source, err := p.ResolveSource(t.Context(), parsed)
	if err != nil {
		t.Fatal(err)
	}
	before := runtime.NumGoroutine()
	ctx, cancel := context.WithCancel(t.Context())
	p.SearchTargets(ctx, source, parsed)

	cancel()

	deadline := time.Now().Add(time.Second)
	for runtime.NumGoroutine() > before {
		if time.Now().After(deadline) {
			t.Fatalf("%d goroutines still running after cancel, %d before", runtime.NumGoroutine(), before)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestAdapterPanicIsAnErrorOutcome(t *testing.T) {
	panicky := &fakeAdapter{
		id: "deezer",
		search: func(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
			panic("kaboom")
		},
	}
	good := &fakeAdapter{id: "spotify", search: searchHits(isrcHit("spotify", "sp1"))}

	res := convert(t, tidalSource(), panicky, good)

	dz := target(t, res, "deezer")
	if dz.Status != models.StatusError || dz.Message == nil || *dz.Message != "unexpected: kaboom" {
		t.Fatalf("deezer = %+v", dz)
	}
	if target(t, res, "spotify").Status != models.StatusOK {
		t.Fatalf("spotify = %+v", target(t, res, "spotify"))
	}
}

func TestPanicWhileResolvingACandidateDropsThatCandidate(t *testing.T) {
	spotify := &fakeAdapter{
		id:     "spotify",
		search: searchHits(metaHit("spotify", "bad"), metaHit("spotify", "good")),
		resolve: func(_ context.Context, p adapters.ParsedURL) (*models.ResolvedContent, error) {
			if p.ID == "bad" {
				panic("kaboom")
			}
			m := targetMeta("spotify", "Nightcall", new(257000))
			return &m, nil
		},
	}

	res := convert(t, tidalSource(), spotify)

	sp := target(t, res, "spotify")
	if sp.Status != models.StatusOK || *sp.URL != "https://spotify/track/good" {
		t.Fatalf("spotify = %+v", sp)
	}
	if len(sp.Alternatives) != 0 {
		t.Fatalf("alternatives = %+v", sp.Alternatives)
	}
}

func TestConvertReturnsTheContextErrorWhenCancelled(t *testing.T) {
	spotify := &fakeAdapter{
		id: "spotify",
		search: func(ctx context.Context, _ models.ResolvedContent, _ models.ContentType) ([]models.SearchHit, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}
	p := pipeline.New(adapters.NewRegistry(tidalSource(), spotify), nil)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()

	_, err := p.Convert(ctx, trackURL())

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

func metricLines(m *metrics.Registry) string {
	var keep []string
	for line := range strings.SplitSeq(m.Render(), "\n") {
		if strings.HasPrefix(line, "linkhop_matches_total") || strings.HasPrefix(line, "linkhop_adapter_requests_total") {
			keep = append(keep, line)
		}
	}
	return strings.Join(keep, "\n")
}

func TestMetricsObserved(t *testing.T) {
	m := metrics.New()
	spotify := &fakeAdapter{id: "spotify", search: searchHits(isrcHit("spotify", "sp1"))}
	deezer := &fakeAdapter{id: "deezer"}
	qobuz := &fakeAdapter{id: "qobuz", search: searchErr(&adapters.AdapterError{Service: "qobuz", Message: "boom"})}
	tidal := &fakeAdapter{id: "tidal", resolve: resolveValue(new(sourceMeta()))}
	p := pipeline.New(adapters.NewRegistry(tidal, spotify, deezer, qobuz), m)

	if _, err := p.Convert(t.Context(), trackURL()); err != nil {
		t.Fatal(err)
	}

	got := metricLines(m)
	for _, want := range []string{
		`linkhop_matches_total{service="spotify",outcome="isrc"} 1`,
		`linkhop_matches_total{service="deezer",outcome="not_found"} 1`,
		`linkhop_matches_total{service="qobuz",outcome="error"} 1`,
		`linkhop_adapter_requests_total{adapter="tidal",operation="resolve",status="ok"} 1`,
		`linkhop_adapter_requests_total{adapter="spotify",operation="search",status="ok"} 1`,
		`linkhop_adapter_requests_total{adapter="qobuz",operation="search",status="error"} 1`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestMetricsLabelMetadataMatchesAndFailedResolves(t *testing.T) {
	m := metrics.New()
	spotify := &fakeAdapter{
		id:      "spotify",
		search:  searchHits(metaHit("spotify", "sp1")),
		resolve: resolveByID(map[string]models.ResolvedContent{"sp1": targetMeta("spotify", "Nightcall", new(257000))}),
	}
	deezer := &fakeAdapter{
		id:     "deezer",
		search: searchHits(metaHit("deezer", "dz1")),
		resolve: func(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error) {
			return nil, errors.New("nope")
		},
	}
	p := pipeline.New(adapters.NewRegistry(tidalSource(), spotify, deezer), m)

	if _, err := p.Convert(t.Context(), trackURL()); err != nil {
		t.Fatal(err)
	}

	got := metricLines(m)
	for _, want := range []string{
		`linkhop_matches_total{service="spotify",outcome="metadata"} 1`,
		`linkhop_matches_total{service="deezer",outcome="not_found"} 1`,
		`linkhop_adapter_requests_total{adapter="spotify",operation="resolve",status="ok"} 1`,
		`linkhop_adapter_requests_total{adapter="deezer",operation="resolve",status="error"} 1`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestSourceResolvePanicIsAnError(t *testing.T) {
	m := metrics.New()
	tidal := &fakeAdapter{
		id: "tidal",
		resolve: func(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error) {
			panic("kaboom")
		},
	}
	p := pipeline.New(adapters.NewRegistry(tidal), m)

	_, err := p.ResolveSource(t.Context(), trackURL())

	if err == nil || err.Error() != "resolve tidal: unexpected: kaboom" {
		t.Fatalf("err = %v", err)
	}
	if _, ok := errors.AsType[*apperr.NotFoundError](err); ok {
		t.Fatal("a panic must not look like a missing source")
	}
	want := `linkhop_adapter_requests_total{adapter="tidal",operation="resolve",status="error"} 1`
	if got := metricLines(m); !strings.Contains(got, want) {
		t.Fatalf("missing %q in\n%s", want, got)
	}
}

func TestMetricsRecordAFailedSourceResolve(t *testing.T) {
	m := metrics.New()
	tidal := &fakeAdapter{
		id: "tidal",
		resolve: func(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error) {
			return nil, errors.New("down")
		},
	}
	p := pipeline.New(adapters.NewRegistry(tidal), m)

	if _, err := p.ResolveSource(t.Context(), trackURL()); err == nil {
		t.Fatal("expected an error")
	}

	want := `linkhop_adapter_requests_total{adapter="tidal",operation="resolve",status="error"} 1`
	if got := metricLines(m); !strings.Contains(got, want) {
		t.Fatalf("missing %q in\n%s", want, got)
	}
}
