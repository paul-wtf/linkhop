package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/db"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

func tidalTrackURL(id int) string { return "https://tidal.com/track/" + strconv.Itoa(id) }

func tidalTrack(id string) *models.ResolvedContent {
	return &models.ResolvedContent{
		Service: "tidal", ContentType: models.ContentTypeTrack, ID: id,
		URL: "https://tidal.com/track/" + id, Title: "Track " + id,
		Artists: []string{"Kavinsky"}, Album: new("Outrun"), ISRC: new("FR6V8120" + id),
	}
}

func newBatchServer(t *testing.T, resolve func(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error), mutate ...func(*Deps)) *testEnv {
	t.Helper()
	tidal, spotify, deezer := newFakeAdapter("tidal"), newFakeAdapter("spotify"), newFakeAdapter("deezer")
	tidal.resolve = resolve
	spotify.search = hitting(spotifyISRCHit)
	return newTestServer(t, append([]func(*Deps){withAdapters(tidal, spotify, deezer)}, mutate...)...)
}

func resolveTracks(known ...string) func(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error) {
	return func(_ context.Context, p adapters.ParsedURL) (*models.ResolvedContent, error) {
		if slices.Contains(known, p.ID) {
			return tidalTrack(p.ID), nil
		}
		return nil, nil
	}
}

func postBatch(env *testEnv, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/convert/batch", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return env.do(req)
}

func mustBatch(t *testing.T, rec *httptest.ResponseRecorder) models.BatchConvertResponse {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	return decodeBody[models.BatchConvertResponse](t, rec)
}

func urlsBody(urls ...string) string {
	body, err := models.Marshal(models.BatchConvertRequest{URLs: urls})
	if err != nil {
		panic(err)
	}
	return string(body)
}

func trackURLs(n int) []string {
	urls := make([]string, n)
	for i := range urls {
		urls[i] = tidalTrackURL(i + 1)
	}
	return urls
}

func allIDs(n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = strconv.Itoa(i + 1)
	}
	return ids
}

func TestExtractMusicLinks(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "filters noise and deduplicates",
			text: "Check https://example.com/nope and https://tidal.com/track/1, " +
				"plus spotify:track:4cOdK2wGLETKBW3PvgPWqT! " +
				"Duplicate https://tidal.com/track/1 and ISRC USRC17607839.",
			want: []string{"https://tidal.com/track/1", "spotify:track:4cOdK2wGLETKBW3PvgPWqT", "USRC17607839"},
		},
		{
			name: "strips trailing punctuation before deduplicating",
			text: `(https://tidal.com/track/1). "https://tidal.com/track/1"; https://tidal.com/track/1>`,
			want: []string{"https://tidal.com/track/1"},
		},
		{
			name: "identifiers with prefixes, hyphens and any case",
			text: "isrc:us-rc1-76-07839 upc:012345678905 EAN:0123456789012 usrc17607839",
			want: []string{"isrc:us-rc1-76-07839", "upc:012345678905", "EAN:0123456789012", "usrc17607839"},
		},
		{
			name: "short links are kept",
			text: "https://spotify.link/AbCdEf123 and https://example.com/x",
			want: []string{"https://spotify.link/AbCdEf123"},
		},
		{
			name: "a non-breaking space ends a URL as it does in Python",
			text: "https://tidal.com/track/1\xc2\xa0and https://tidal.com/track/2\xe3\x80\x80https://tidal.com/track/3\x1d",
			want: []string{"https://tidal.com/track/1", "https://tidal.com/track/2", "https://tidal.com/track/3"},
		},
		{name: "digits that are not an identifier", text: "call 12345 or 1234567890123456", want: nil},
		{name: "a letter before a UPC", text: "caf\xc3\xa9123456789012", want: nil},
		{name: "a CJK character before a UPC", text: "\xe9\x9f\xb3\xe6\xa5\xbd123456789012", want: nil},
		{name: "a letter before an ISRC", text: "\xc3\xa9USRC17607839", want: nil},
		{name: "a letter after an ISRC", text: "USRC17607839\xc3\xa9", want: nil},
		{name: "an underscore beside an ISRC", text: "x_USRC17607839 USRC17607839_", want: nil},
		{name: "a rejected match does not hide a later one", text: "\xc3\xa9123456789012 123456789012", want: []string{"123456789012"}},
		{name: "punctuation next to an identifier is fine", text: "(USRC17607839) \xe2\x80\x9c123456789012\xe2\x80\x9d", want: []string{"USRC17607839", "123456789012"}},
		{name: "URLs are not word-bounded", text: "caf\xc3\xa9https://tidal.com/track/1", want: []string{"https://tidal.com/track/1"}},
		{name: "empty", text: "", want: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExtractMusicLinks(tc.text); !slices.Equal(got, tc.want) {
				t.Errorf("ExtractMusicLinks(%q) = %q, want %q", tc.text, got, tc.want)
			}
		})
	}
}

func TestBatchConvertsURLsAndIsolatesErrors(t *testing.T) {
	env := newBatchServer(t, resolveTracks("1", "2"))
	rec := postBatch(env, urlsBody("https://tidal.com/track/1", "https://example.com/bad", "https://tidal.com/track/2", "https://tidal.com/track/3"))
	body := mustBatch(t, rec)
	if body.Truncated || len(body.Items) != 4 {
		t.Fatalf("truncated = %v, items = %d", body.Truncated, len(body.Items))
	}
	if got := rec.Header().Get("X-RateLimit-Limit"); got == "" {
		t.Error("batch skipped the rate limiter")
	}
	for i, title := range map[int]string{0: "Track 1", 2: "Track 2"} {
		item := body.Items[i]
		if item.Status != models.ConversionStatusOK || item.Result == nil || item.Error != nil || item.Result.Source.Title != title {
			t.Errorf("item %d = %s", i, marshal(t, item))
		}
	}
	bad := body.Items[1]
	if bad.Status != models.ConversionStatusError || bad.Result != nil || bad.Error == nil ||
		bad.Error.Code != "unsupported_service" || bad.Error.Message != "no matching service for host: example.com" {
		t.Errorf("unsupported item = %s", marshal(t, bad))
	}
	missing := body.Items[3]
	if missing.Status != models.ConversionStatusError || missing.Error == nil || missing.Error.Code != "source_unavailable" {
		t.Errorf("missing item = %s", marshal(t, missing))
	}
}

func TestBatchExtractsFromATextBlock(t *testing.T) {
	env := newBatchServer(t, resolveTracks("1", "2"))
	body := mustBatch(t, postBatch(env, `{"text":"hey listen to https://tidal.com/track/1 and https://tidal.com/track/2 please"}`))
	var titles []string
	for _, item := range body.Items {
		titles = append(titles, item.Result.Source.Title)
	}
	if !slices.Equal(titles, []string{"Track 1", "Track 2"}) {
		t.Errorf("titles = %q", titles)
	}
}

func TestBatchRejectsEmptyAndOversizedBatches(t *testing.T) {
	env := newBatchServer(t, resolveTracks(allIDs(25)...))
	emptyMessage := "provide at least one supported music URL or identifier"
	for name, body := range map[string]string{
		"text without links":      `{"text":"no links here"}`,
		"no fields":               `{}`,
		"null fields":             `{"urls":null,"text":null}`,
		"blank urls":              `{"urls":["", "   ", "\t"]}`,
		"empty urls beat text":    `{"urls":[],"text":"https://tidal.com/track/1"}`,
		"blank urls beat text":    `{"urls":[" "],"text":"https://tidal.com/track/1"}`,
		"unsupported text only":   `{"text":"https://example.com/a https://example.com/b"}`,
		"empty text":              `{"text":""}`,
		"targets only":            `{"targets":["spotify"]}`,
		"unknown members ignored": `{"colour":"blue"}`,
	} {
		t.Run(name, func(t *testing.T) {
			assertError(t, postBatch(env, body), http.StatusBadRequest, "empty_batch", emptyMessage)
		})
	}
	assertError(t, postBatch(env, urlsBody(trackURLs(21)...)), http.StatusBadRequest,
		"batch_too_large", "batch supports at most 20 URLs")
	if got := mustBatch(t, postBatch(env, urlsBody(trackURLs(20)...))); len(got.Items) != 20 || got.Truncated {
		t.Errorf("20 urls: items = %d, truncated = %v", len(got.Items), got.Truncated)
	}
}

func TestBatchCountsURLsAfterDroppingDuplicatesAndBlanks(t *testing.T) {
	env := newBatchServer(t, resolveTracks(allIDs(25)...))
	urls := append(trackURLs(20), "", " "+tidalTrackURL(1)+"\xc2\xa0", tidalTrackURL(20)+"\x1f")
	got := mustBatch(t, postBatch(env, urlsBody(urls...)))
	if len(got.Items) != 20 || got.Items[0].URL != tidalTrackURL(1) || got.Items[19].URL != tidalTrackURL(20) {
		t.Errorf("items = %d, first = %q, last = %q", len(got.Items), got.Items[0].URL, got.Items[len(got.Items)-1].URL)
	}
}

func TestBatchTruncatesLinksFoundInText(t *testing.T) {
	env := newBatchServer(t, resolveTracks(allIDs(25)...))
	text := strings.Join(trackURLs(25), " ")
	got := mustBatch(t, postBatch(env, `{"text":"`+text+`"}`))
	if !got.Truncated || len(got.Items) != 20 || got.Items[19].URL != tidalTrackURL(20) {
		t.Errorf("truncated = %v, items = %d", got.Truncated, len(got.Items))
	}
}

func TestBatchPrefersURLsOverText(t *testing.T) {
	env := newBatchServer(t, resolveTracks("1", "2"))
	got := mustBatch(t, postBatch(env, `{"urls":["https://tidal.com/track/2"],"text":"https://tidal.com/track/1"}`))
	if len(got.Items) != 1 || got.Items[0].URL != tidalTrackURL(2) {
		t.Errorf("items = %s", marshal(t, got.Items))
	}
}

func TestBatchAppliesTargetsAndShare(t *testing.T) {
	env := newBatchServer(t, resolveTracks("1", "2"))
	got := mustBatch(t, postBatch(env, `{"urls":["https://tidal.com/track/1","https://tidal.com/track/2"],"targets":["spotify"],"share":true}`))
	ids := map[string]bool{}
	for i, item := range got.Items {
		if keys := item.Result.Targets.Keys(); !slices.Equal(keys, []string{"spotify"}) {
			t.Errorf("item %d targets = %v", i, keys)
		}
		if item.Result.Share == nil {
			t.Fatalf("item %d has no share", i)
		}
		ids[item.Result.Share.ID] = true
	}
	if len(ids) != 2 {
		t.Errorf("share ids = %v, want one per track", ids)
	}

	all := mustBatch(t, postBatch(env, `{"urls":["https://tidal.com/track/1"],"targets":[]}`))
	if keys := all.Items[0].Result.Targets.Keys(); !slices.Equal(keys, []string{"spotify", "deezer"}) {
		t.Errorf("an empty targets list filtered to %v, want every target", keys)
	}
	if all.Items[0].Result.Share != nil {
		t.Errorf("share = %v, want none by default", all.Items[0].Result.Share)
	}
}

func TestBatchItemsKeepInputOrder(t *testing.T) {
	var mu sync.Mutex
	var finished []string
	delays := map[string]time.Duration{"1": 160 * time.Millisecond, "2": 120 * time.Millisecond, "3": 80 * time.Millisecond, "4": 40 * time.Millisecond}
	env := newBatchServer(t, func(ctx context.Context, p adapters.ParsedURL) (*models.ResolvedContent, error) {
		select {
		case <-time.After(delays[p.ID]):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		mu.Lock()
		finished = append(finished, p.ID)
		mu.Unlock()
		return tidalTrack(p.ID), nil
	})
	got := mustBatch(t, postBatch(env, urlsBody(trackURLs(8)...)))
	for i, item := range got.Items {
		if item.URL != tidalTrackURL(i+1) || item.Result == nil || item.Result.Source.ID != strconv.Itoa(i+1) {
			t.Errorf("item %d = %s", i, marshal(t, item))
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(finished) < 4 || slices.Equal(finished[:4], []string{"1", "2", "3", "4"}) {
		t.Errorf("finish order = %v, want the first items to finish last", finished)
	}
}

func TestBatchConvertsFourAtATime(t *testing.T) {
	var started atomic.Int32
	release := make(chan struct{})
	env := newBatchServer(t, func(ctx context.Context, p adapters.ParsedURL) (*models.ResolvedContent, error) {
		started.Add(1)
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return tidalTrack(p.ID), nil
	})
	rec := make(chan *httptest.ResponseRecorder, 1)
	go func() { rec <- postBatch(env, urlsBody(trackURLs(12)...)) }()

	waitFor(t, "four conversions in flight", func() bool { return started.Load() >= 4 })
	time.Sleep(100 * time.Millisecond)
	if got := started.Load(); got != 4 {
		t.Fatalf("%d conversions in flight while none had finished, want 4", got)
	}
	close(release)
	if got := mustBatch(t, <-rec); len(got.Items) != 12 || started.Load() != 12 {
		t.Errorf("items = %d, conversions started = %d, want 12 each", len(got.Items), started.Load())
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

type panickingShares struct{ ShareStore }

func (panickingShares) GetOrCreateShortID(context.Context, db.ConversionSource) (string, error) {
	panic("share store exploded")
}

func TestBatchTurnsAWorkerPanicIntoAnErrorItem(t *testing.T) {
	env := newBatchServer(t, resolveTracks("1", "2"), func(d *Deps) { d.Shares = panickingShares{d.Shares} })
	got := mustBatch(t, postBatch(env, `{"urls":["https://tidal.com/track/1","https://example.com/x","https://tidal.com/track/2"],"share":true}`))
	if len(got.Items) != 3 {
		t.Fatalf("items = %s", marshal(t, got.Items))
	}
	for _, i := range []int{0, 2} {
		item := got.Items[i]
		if item.Status != models.ConversionStatusError || item.Error == nil || item.Error.Code != "server_error" ||
			!strings.Contains(item.Error.Message, "share store exploded") {
			t.Errorf("item %d = %s", i, marshal(t, item))
		}
	}
	if got.Items[1].Error == nil || got.Items[1].Error.Code != "unsupported_service" {
		t.Errorf("item 1 = %s", marshal(t, got.Items[1]))
	}
	if !strings.Contains(env.logs.String(), "share store exploded") {
		t.Errorf("the panic was not logged:\n%s", env.logs.String())
	}
}

func TestBatchKeepsClassifiedErrorMessagesOnItems(t *testing.T) {
	env := newBatchServer(t, func(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error) {
		return nil, fmt.Errorf("tidal exploded")
	})
	got := mustBatch(t, postBatch(env, urlsBody(tidalTrackURL(1))))
	item := got.Items[0]
	if item.Error == nil || item.Error.Code != "server_error" || !strings.Contains(item.Error.Message, "tidal exploded") {
		t.Errorf("item = %s", marshal(t, item))
	}
}

func TestBatchStopsStartingConversionsOnceTheRequestIsCancelled(t *testing.T) {
	var started atomic.Int32
	env := newBatchServer(t, func(ctx context.Context, p adapters.ParsedURL) (*models.ResolvedContent, error) {
		started.Add(1)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/convert/batch", strings.NewReader(urlsBody(trackURLs(20)...))).WithContext(ctx)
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
}

func TestBatchRejectsMalformedBodies(t *testing.T) {
	env := newBatchServer(t, resolveTracks("1"))
	const invalid = "body: input should be a valid JSON object"
	tests := []struct {
		name    string
		body    string
		message string
	}{
		{"empty", ``, "body: field required"},
		{"not json", `{`, invalid},
		{"array", `[]`, invalid},
		{"urls as string", `{"urls":"https://tidal.com/track/1"}`, invalid},
		{"url that is not a string", `{"urls":[1]}`, invalid},
		{"share as string", `{"share":"yes please"}`, invalid},
		{"trailing data", `{"urls":["https://tidal.com/track/1"]} x`, invalid},
		{"too large", `{"text":"` + strings.Repeat("a", 1<<20) + `"}`, "body: request body too large"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertError(t, postBatch(env, tc.body), http.StatusUnprocessableEntity, "invalid_request", tc.message)
		})
	}
}

func TestBatchAcceptsABodyJustUnderTheLimit(t *testing.T) {
	env := newBatchServer(t, resolveTracks("1"))
	pad := strings.Repeat("a", 1<<20-len(`{"text":"https://tidal.com/track/1 "}`))
	got := mustBatch(t, postBatch(env, `{"text":"https://tidal.com/track/1 `+pad+`"}`))
	if len(got.Items) != 1 {
		t.Errorf("items = %d", len(got.Items))
	}
}
