package bandcamp

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

type routeTransport struct{ addr string }

func (rt routeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.URL.Scheme = "http"
	r.URL.Host = rt.addr
	return http.DefaultTransport.RoundTrip(r)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func newFakeBandcamp(t *testing.T, logger *slog.Logger, routes map[string]http.HandlerFunc) (*Adapter, *atomic.Int32) {
	t.Helper()
	var requests atomic.Int32
	mux := http.NewServeMux()
	for pattern, handler := range routes {
		mux.HandleFunc(pattern, handler)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	client := &http.Client{Transport: routeTransport{addr: srv.Listener.Addr().String()}}
	return New(client, logger), &requests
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

func page(ld string) string {
	return `<html><head><script type="application/ld+json">` + ld + `</script></head></html>`
}

const trackLD = `{
  "@type": "MusicRecording",
  "name": "Nightcall",
  "byArtist": {"name": "Kavinsky"},
  "inAlbum": {"name": "OutRun", "@id": "https://kavinsky.bandcamp.com/album/outrun"},
  "image": "https://f4.bcbits.com/img/a123.jpg",
  "duration": "PT4M18S"
}`

const albumLD = `{
  "@type": "MusicAlbum",
  "name": "OutRun",
  "byArtist": {"name": "Kavinsky"},
  "image": "https://f4.bcbits.com/img/a456.jpg"
}`

const artistLD = `{
  "@type": "MusicGroup",
  "name": "Kavinsky",
  "image": "https://f4.bcbits.com/img/0001.jpg"
}`

func parsedURL(kind models.ContentType, id string) adapters.ParsedURL {
	return adapters.ParsedURL{Service: "bandcamp", Type: kind, ID: id}
}

func strPtr(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func TestResolveTrack(t *testing.T) {
	a, _ := newFakeBandcamp(t, nil, map[string]http.HandlerFunc{
		"GET kavinsky.bandcamp.com/track/nightcall": respond(page(trackLD)),
	})

	got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeTrack, "kavinsky/track/nightcall"))
	if err != nil || got == nil {
		t.Fatalf("Resolve() = %v, %v", got, err)
	}
	if got.Service != "bandcamp" || got.ContentType != models.ContentTypeTrack {
		t.Errorf("service/type = %q/%q", got.Service, got.ContentType)
	}
	if got.ID != "kavinsky/track/nightcall" || got.URL != "https://kavinsky.bandcamp.com/track/nightcall" {
		t.Errorf("id/url = %q/%q", got.ID, got.URL)
	}
	if got.Title != "Nightcall" || !slices.Equal(got.Artists, []string{"Kavinsky"}) {
		t.Errorf("title/artists = %q/%v", got.Title, got.Artists)
	}
	if strPtr(got.Album) != "OutRun" || strPtr(got.AlbumURL) != "https://kavinsky.bandcamp.com/album/outrun" {
		t.Errorf("album/albumURL = %s/%s", strPtr(got.Album), strPtr(got.AlbumURL))
	}
	if got.DurationMS == nil || *got.DurationMS != 258_000 {
		t.Errorf("duration = %v, want 258000", got.DurationMS)
	}
	if got.Artwork != "https://f4.bcbits.com/img/a123.jpg" {
		t.Errorf("artwork = %q", got.Artwork)
	}
	if got.ISRC != nil || got.UPC != nil {
		t.Errorf("isrc/upc = %v/%v, want nil", got.ISRC, got.UPC)
	}
}

func TestResolveAlbum(t *testing.T) {
	a, _ := newFakeBandcamp(t, nil, map[string]http.HandlerFunc{
		"GET kavinsky.bandcamp.com/album/outrun": respond(page(albumLD)),
	})

	got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeAlbum, "kavinsky/album/outrun"))
	if err != nil || got == nil {
		t.Fatalf("Resolve() = %v, %v", got, err)
	}
	if got.ContentType != models.ContentTypeAlbum || got.Title != "OutRun" || !slices.Equal(got.Artists, []string{"Kavinsky"}) {
		t.Errorf("got %+v", got)
	}
	if got.URL != "https://kavinsky.bandcamp.com/album/outrun" || got.Artwork != "https://f4.bcbits.com/img/a456.jpg" {
		t.Errorf("url/artwork = %q/%q", got.URL, got.Artwork)
	}
	if got.Album != nil || got.AlbumURL != nil || got.DurationMS != nil {
		t.Errorf("album/albumURL/duration = %v/%v/%v, want nil", got.Album, got.AlbumURL, got.DurationMS)
	}
}

func TestResolveArtist(t *testing.T) {
	a, _ := newFakeBandcamp(t, nil, map[string]http.HandlerFunc{
		"GET kavinsky.bandcamp.com/{$}": respond(page(artistLD)),
	})

	got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeArtist, "kavinsky"))
	if err != nil || got == nil {
		t.Fatalf("Resolve() = %v, %v", got, err)
	}
	if got.ContentType != models.ContentTypeArtist || got.ID != "kavinsky" || got.URL != "https://kavinsky.bandcamp.com" {
		t.Errorf("got %+v", got)
	}
	if got.Title != "Kavinsky" || !slices.Equal(got.Artists, []string{"Kavinsky"}) || got.Artwork != "https://f4.bcbits.com/img/0001.jpg" {
		t.Errorf("title/artists/artwork = %q/%v/%q", got.Title, got.Artists, got.Artwork)
	}
}

const artistPageWithoutLD = `<html><head>
<meta property="og:title" content="Merch from Kavinsky">
<meta property="og:image" content="https://f4.bcbits.com/img/0026466113_23.jpg" />
</head><body><div id="pagedata" data-band="{&quot;id&quot;:1795236007,&quot;name&quot;:&quot;Kavinsky &amp; Friends&quot;,&quot;subdomain&quot;:&quot;kavinsky&quot;}"></div></body></html>`

func TestResolveArtistFallsBackToBandData(t *testing.T) {
	a, _ := newFakeBandcamp(t, nil, map[string]http.HandlerFunc{
		"GET kavinsky.bandcamp.com/{$}": respond(artistPageWithoutLD),
	})

	got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeArtist, "kavinsky"))
	if err != nil || got == nil {
		t.Fatalf("Resolve() = %v, %v", got, err)
	}
	if got.ContentType != models.ContentTypeArtist || got.ID != "kavinsky" || got.URL != "https://kavinsky.bandcamp.com" {
		t.Errorf("got %+v", got)
	}
	if got.Title != "Kavinsky & Friends" || !slices.Equal(got.Artists, []string{"Kavinsky & Friends"}) {
		t.Errorf("title/artists = %q/%v", got.Title, got.Artists)
	}
	if got.Artwork != "https://f4.bcbits.com/img/0026466113_23.jpg" {
		t.Errorf("artwork = %q", got.Artwork)
	}
}

func TestResolveBandDataFallbackMisses(t *testing.T) {
	tests := map[string]struct {
		kind models.ContentType
		id   string
		path string
		body string
	}{
		"artist without band data":  {models.ContentTypeArtist, "kavinsky", "/{$}", `<html><meta property="og:image" content="https://f4.bcbits.com/img/1.jpg"></html>`},
		"artist with empty name":    {models.ContentTypeArtist, "kavinsky", "/{$}", `<div data-band="{&quot;name&quot;:&quot;  &quot;}"></div>`},
		"artist with broken data":   {models.ContentTypeArtist, "kavinsky", "/{$}", `<div data-band="{not json"></div>`},
		"track page with band data": {models.ContentTypeTrack, "kavinsky/track/nightcall", "/track/nightcall", artistPageWithoutLD},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			a, _ := newFakeBandcamp(t, nil, map[string]http.HandlerFunc{
				"GET kavinsky.bandcamp.com" + tc.path: respond(tc.body),
			})

			got, err := a.Resolve(context.Background(), parsedURL(tc.kind, tc.id))
			if got != nil || err != nil {
				t.Errorf("Resolve() = %+v, %v, want nil, nil", got, err)
			}
		})
	}
}

func TestResolveTrackWithoutOptionalFields(t *testing.T) {
	a, _ := newFakeBandcamp(t, nil, map[string]http.HandlerFunc{
		"GET kavinsky.bandcamp.com/track/nightcall": respond(page(`{"@type": "MusicRecording", "name": "  Nightcall  "}`)),
	})

	got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeTrack, "kavinsky/track/nightcall"))
	if err != nil || got == nil {
		t.Fatalf("Resolve() = %v, %v", got, err)
	}
	if got.Title != "Nightcall" {
		t.Errorf("title = %q, want trimmed", got.Title)
	}
	if len(got.Artists) != 0 || got.Album != nil || got.AlbumURL != nil || got.DurationMS != nil || got.Artwork != "" {
		t.Errorf("optional fields set: %+v", got)
	}
}

func TestResolveTrackLooseTypes(t *testing.T) {
	tests := map[string]string{
		"non-string image":      `{"@type": "MusicRecording", "name": "N", "image": ["https://f4.bcbits.com/img/a.jpg"]}`,
		"object image":          `{"@type": "MusicRecording", "name": "N", "image": {"url": "https://f4.bcbits.com/img/a.jpg"}}`,
		"string byArtist":       `{"@type": "MusicRecording", "name": "N", "byArtist": "Kavinsky"}`,
		"list inAlbum":          `{"@type": "MusicRecording", "name": "N", "inAlbum": [{"name": "OutRun"}]}`,
		"numeric duration":      `{"@type": "MusicRecording", "name": "N", "duration": 258}`,
		"non-string album name": `{"@type": "MusicRecording", "name": "N", "inAlbum": {"name": 7, "@id": 8}}`,
	}
	for name, ld := range tests {
		t.Run(name, func(t *testing.T) {
			a, _ := newFakeBandcamp(t, nil, map[string]http.HandlerFunc{
				"GET kavinsky.bandcamp.com/track/nightcall": respond(page(ld)),
			})

			got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeTrack, "kavinsky/track/nightcall"))
			if err != nil || got == nil {
				t.Fatalf("Resolve() = %v, %v", got, err)
			}
			if got.Title != "N" || got.Artwork != "" || len(got.Artists) != 0 || got.Album != nil || got.AlbumURL != nil || got.DurationMS != nil {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestResolveMalformedIDMakesNoRequest(t *testing.T) {
	tests := []adapters.ParsedURL{
		parsedURL(models.ContentTypeTrack, "kavinsky"),
		parsedURL(models.ContentTypeTrack, "kavinsky/track"),
		parsedURL(models.ContentTypeTrack, "kavinsky/album/nightcall"),
		parsedURL(models.ContentTypeAlbum, "kavinsky/track/nightcall"),
		parsedURL(models.ContentTypeTrack, "kavinsky/track/nightcall/extra"),
		parsedURL(models.ContentTypeArtist, "kavinsky/track/nightcall"),
		parsedURL(models.ContentTypeTrack, "kavinsky/track/"),
		parsedURL(models.ContentTypeTrack, "/track/nightcall"),
		parsedURL(models.ContentTypeArtist, ""),
		parsedURL(models.ContentType("playlist"), "kavinsky"),
	}
	for _, p := range tests {
		t.Run(string(p.Type)+"/"+p.ID, func(t *testing.T) {
			a, requests := newFakeBandcamp(t, nil, nil)

			got, err := a.Resolve(context.Background(), p)
			if got != nil || err != nil {
				t.Errorf("Resolve() = %v, %v, want nil, nil", got, err)
			}
			if n := requests.Load(); n != 0 {
				t.Errorf("%d requests, want 0", n)
			}
		})
	}
}

func TestResolveNotFound(t *testing.T) {
	a, _ := newFakeBandcamp(t, nil, map[string]http.HandlerFunc{
		"GET kavinsky.bandcamp.com/track/nightcall": status(404, "not here"),
	})

	got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeTrack, "kavinsky/track/nightcall"))
	if got != nil || err != nil {
		t.Errorf("Resolve() = %v, %v, want nil, nil", got, err)
	}
}

func TestResolveServerErrorLogsBody(t *testing.T) {
	var logs bytes.Buffer
	a, _ := newFakeBandcamp(t, slog.New(slog.NewTextHandler(&logs, nil)), map[string]http.HandlerFunc{
		"GET kavinsky.bandcamp.com/track/nightcall": status(500, "secret upstream detail"),
	})

	got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeTrack, "kavinsky/track/nightcall"))
	if got != nil {
		t.Errorf("got %v, want nil", got)
	}
	var ae *adapters.AdapterError
	if !errors.As(err, &ae) {
		t.Fatalf("err = %v, want *AdapterError", err)
	}
	if ae.Service != "bandcamp" || ae.Message != "GET https://kavinsky.bandcamp.com/track/nightcall: 500" {
		t.Errorf("AdapterError = %+v", ae)
	}
	if strings.Contains(err.Error(), "secret upstream detail") {
		t.Errorf("error leaks body: %v", err)
	}
	for _, want := range []string{"level=WARN", "service=bandcamp", "status_code=500", `body="secret upstream detail"`} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log missing %q:\n%s", want, logs.String())
		}
	}
}

func TestResolveCapsThePageSize(t *testing.T) {
	body := page(trackLD)
	atLimit := body + strings.Repeat(" ", maxPageBytes-len(body))
	a, _ := newFakeBandcamp(t, nil, map[string]http.HandlerFunc{
		"GET kavinsky.bandcamp.com/track/nightcall": respond(atLimit),
		"GET kavinsky.bandcamp.com/track/oversized": respond(atLimit + " "),
	})

	if got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeTrack, "kavinsky/track/nightcall")); err != nil || got == nil {
		t.Errorf("page at the limit: Resolve() = %v, %v", got, err)
	}

	got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeTrack, "kavinsky/track/oversized"))
	if got != nil {
		t.Errorf("got %v, want nil", got)
	}
	var ae *adapters.AdapterError
	if !errors.As(err, &ae) {
		t.Fatalf("err = %v, want *AdapterError", err)
	}
	if want := "GET https://kavinsky.bandcamp.com/track/oversized: page larger than 4194304 bytes"; ae.Message != want {
		t.Errorf("message = %q, want %q", ae.Message, want)
	}
}

func TestResolveTransportError(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("connection refused")
	})}
	a := New(client, slog.New(slog.DiscardHandler))

	got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeTrack, "kavinsky/track/nightcall"))
	if got != nil {
		t.Errorf("got %v, want nil", got)
	}
	var ae *adapters.AdapterError
	if !errors.As(err, &ae) {
		t.Fatalf("err = %v, want *AdapterError", err)
	}
	if !strings.HasPrefix(ae.Message, "GET https://kavinsky.bandcamp.com/track/nightcall: ") || !strings.Contains(ae.Message, "connection refused") {
		t.Errorf("message = %q", ae.Message)
	}
}

func TestResolveRedirectIsNotFollowed(t *testing.T) {
	a, requests := newFakeBandcamp(t, nil, map[string]http.HandlerFunc{
		"GET kavinsky.bandcamp.com/track/nightcall": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://music.kavinsky.example/track/nightcall", http.StatusMovedPermanently)
		},
		"GET music.kavinsky.example/track/nightcall": respond(page(trackLD)),
	})

	got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeTrack, "kavinsky/track/nightcall"))
	if got != nil || err != nil {
		t.Errorf("Resolve() = %v, %v, want nil, nil", got, err)
	}
	if n := requests.Load(); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
}

func TestResolveWithoutMatchingLinkedData(t *testing.T) {
	tests := map[string]string{
		"no script":            `<html><body>hello</body></html>`,
		"other type":           page(`{"@type": "WebSite", "name": "Bandcamp"}`),
		"list type":            page(`{"@type": ["MusicAlbum", "Product"], "name": "OutRun"}`),
		"missing type":         page(`{"name": "Nightcall"}`),
		"array document":       page(`[{"@type": "MusicRecording", "name": "Nightcall"}]`),
		"not json":             page(`not json at all`),
		"other script type":    `<script type="application/json">{"@type": "MusicRecording", "name": "Nightcall"}</script>`,
		"empty name":           page(`{"@type": "MusicRecording", "name": ""}`),
		"whitespace name":      page(`{"@type": "MusicRecording", "name": "   "}`),
		"missing name":         page(`{"@type": "MusicRecording"}`),
		"non-string name":      page(`{"@type": "MusicRecording", "name": 1984}`),
		"empty body":           ``,
		"unterminated script":  `<script type="application/ld+json">{"@type": "MusicRecording", "name": "Nightcall"}`,
		"script without block": `<script type="application/ld+json"></script>`,
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			a, _ := newFakeBandcamp(t, nil, map[string]http.HandlerFunc{
				"GET kavinsky.bandcamp.com/track/nightcall": respond(body),
			})

			got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeTrack, "kavinsky/track/nightcall"))
			if got != nil || err != nil {
				t.Errorf("Resolve() = %v, %v, want nil, nil", got, err)
			}
		})
	}
}

func TestResolveSkipsBrokenBlocks(t *testing.T) {
	body := `<html><head>
<script type="application/ld+json">{broken</script>
<script type="application/ld+json">{"@type": "WebSite", "name": "Bandcamp"}</script>
<SCRIPT data-x="1" TYPE='application/ld+json' id="ld">` + trackLD + `</SCRIPT>
<script type="application/ld+json">{"@type": "MusicRecording", "name": "Later"}</script>
</head></html>`
	a, _ := newFakeBandcamp(t, nil, map[string]http.HandlerFunc{
		"GET kavinsky.bandcamp.com/track/nightcall": respond(body),
	})

	got, err := a.Resolve(context.Background(), parsedURL(models.ContentTypeTrack, "kavinsky/track/nightcall"))
	if err != nil || got == nil {
		t.Fatalf("Resolve() = %v, %v", got, err)
	}
	if got.Title != "Nightcall" {
		t.Errorf("title = %q, want the first matching block", got.Title)
	}
}

func TestParseDurationMS(t *testing.T) {
	tests := []struct {
		in   string
		want int
	}{
		{"PT4M18S", 258_000},
		{"P00H03M45S", 225_000},
		{"PT4M", 240_000},
		{"P1H", 3_600_000},
		{"PT1H2M3S", 3_723_000},
		{"  PT10S  ", 10_000},
		{"P00H00M00S", 0},
		{"PT0S", 0},
		{"P", 0},
		{"PT", 0},
		{"", 0},
		{"garbage", 0},
		{"4:18", 0},
		{"P1D", 0},
		{"PT4.5S", 0},
		{"pt4m", 0},
		{"PT-4M", 0},
		{"PT99999999999999999999S", 0},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got := parseDurationMS(tt.in)
			if tt.want == 0 {
				if got != nil {
					t.Errorf("parseDurationMS(%q) = %d, want nil", tt.in, *got)
				}
				return
			}
			if got == nil || *got != tt.want {
				t.Errorf("parseDurationMS(%q) = %v, want %d", tt.in, got, tt.want)
			}
		})
	}
}

func searchRoute(handler http.HandlerFunc) map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{"GET bandcamp.com/api/fuzzysearch/2/app_autocomplete": handler}
}

func trackMeta() models.ResolvedContent {
	return models.ResolvedContent{
		Service:     "bandcamp",
		ContentType: models.ContentTypeTrack,
		ID:          "kavinsky/track/nightcall",
		Title:       "Nightcall",
		Artists:     []string{"Kavinsky"},
	}
}

func TestSearchTrack(t *testing.T) {
	var query url.Values
	a, _ := newFakeBandcamp(t, nil, searchRoute(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		w.Write([]byte(`{"results": [{"type": "t", "url": "https://kavinsky.bandcamp.com/track/nightcall"}]}`))
	}))

	hits, err := a.Search(context.Background(), trackMeta(), models.ContentTypeTrack)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(hits) != 1 {
		t.Fatalf("hits = %+v, want 1", hits)
	}
	want := models.SearchHit{
		Service:    "bandcamp",
		ID:         "kavinsky/track/nightcall",
		URL:        "https://kavinsky.bandcamp.com/track/nightcall",
		Confidence: 0,
		Match:      models.MatchMetadata,
	}
	if hits[0] != want {
		t.Errorf("hit = %+v, want %+v", hits[0], want)
	}
	if query.Get("q") != "Nightcall Kavinsky" || query.Get("param_with_locations") != "true" {
		t.Errorf("query = %v", query)
	}
}

func TestSearchQueryText(t *testing.T) {
	tests := []struct {
		name    string
		meta    models.ResolvedContent
		target  models.ContentType
		wantQ   string
		results string
	}{
		{"album uses title and artist", models.ResolvedContent{Title: "OutRun", Artists: []string{"Kavinsky", "Other"}}, models.ContentTypeAlbum, "OutRun Kavinsky", `[]`},
		{"artist uses title only", models.ResolvedContent{Title: "Kavinsky", Artists: []string{"Kavinsky"}}, models.ContentTypeArtist, "Kavinsky", `[]`},
		{"no artists uses title only", models.ResolvedContent{Title: "OutRun"}, models.ContentTypeAlbum, "OutRun", `[]`},
		{"title with quotes is sent as is", models.ResolvedContent{Title: `"Heroes" & more`, Artists: []string{"Bowie"}}, models.ContentTypeTrack, `"Heroes" & more Bowie`, `[]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var q string
			a, _ := newFakeBandcamp(t, nil, searchRoute(func(w http.ResponseWriter, r *http.Request) {
				q = r.URL.Query().Get("q")
				w.Write([]byte(`{"results": ` + tt.results + `}`))
			}))

			hits, err := a.Search(context.Background(), tt.meta, tt.target)
			if err != nil || len(hits) != 0 {
				t.Fatalf("Search() = %v, %v", hits, err)
			}
			if q != tt.wantQ {
				t.Errorf("q = %q, want %q", q, tt.wantQ)
			}
		})
	}
}

func TestSearchAlbumAndArtistHits(t *testing.T) {
	a, _ := newFakeBandcamp(t, nil, searchRoute(respond(`{"results": [
		{"type": "b", "url": "https://kavinsky.bandcamp.com"},
		{"type": "a", "url": "https://kavinsky.bandcamp.com/album/outrun"},
		{"type": "t", "url": "https://kavinsky.bandcamp.com/track/nightcall"}
	]}`)))

	tests := []struct {
		target models.ContentType
		wantID string
		wantU  string
	}{
		{models.ContentTypeArtist, "kavinsky", "https://kavinsky.bandcamp.com"},
		{models.ContentTypeAlbum, "kavinsky/album/outrun", "https://kavinsky.bandcamp.com/album/outrun"},
		{models.ContentTypeTrack, "kavinsky/track/nightcall", "https://kavinsky.bandcamp.com/track/nightcall"},
	}
	for _, tt := range tests {
		t.Run(string(tt.target), func(t *testing.T) {
			hits, err := a.Search(context.Background(), trackMeta(), tt.target)
			if err != nil || len(hits) != 1 {
				t.Fatalf("Search() = %v, %v, want 1 hit", hits, err)
			}
			if hits[0].ID != tt.wantID || hits[0].URL != tt.wantU {
				t.Errorf("hit = %+v", hits[0])
			}
		})
	}
}

func TestSearchRepairsDoubledHost(t *testing.T) {
	a, _ := newFakeBandcamp(t, nil, searchRoute(respond(`{"results": [
		{"type": "a", "url": "https://carpenterbrut.bandcamp.comhttps://carpenterbrut.bandcamp.com/album/trilogy"},
		{"type": "t", "url": "https://carpenterbrut.bandcamp.comhttps://carpenterbrut.bandcamp.com/track/turbo-killer"},
		{"type": "a", "url": "https://furi.bandcamp.comhttps://furi.bandcamp.com/album/furi-original-soundtrack"}
	]}`)))

	hits, err := a.Search(context.Background(), models.ResolvedContent{Title: "Trilogy", Artists: []string{"Carpenter Brut"}}, models.ContentTypeAlbum)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	want := []models.SearchHit{
		{Service: "bandcamp", ID: "carpenterbrut/album/trilogy", URL: "https://carpenterbrut.bandcamp.com/album/trilogy", Match: models.MatchMetadata},
		{Service: "bandcamp", ID: "furi/album/furi-original-soundtrack", URL: "https://furi.bandcamp.com/album/furi-original-soundtrack", Match: models.MatchMetadata},
	}
	if !slices.Equal(hits, want) {
		t.Errorf("hits = %+v, want %+v", hits, want)
	}
}

func TestSearchFiltersResults(t *testing.T) {
	a, _ := newFakeBandcamp(t, nil, searchRoute(respond(`{"results": [
		"not an object",
		null,
		{"url": "https://wrongtype.bandcamp.com/track/no-type"},
		{"type": "a", "url": "https://wrongtype.bandcamp.com/album/is-album"},
		{"type": "t", "url": 42},
		{"type": "t"},
		{"type": "t", "url": "https://example.com/track/other-host"},
		{"type": "t", "url": "https://evil.bandcamp.com.attacker.net/track/lookalike"},
		{"type": "t", "url": "https://bandcamp.com/track/no-subdomain"},
		{"type": "t", "url": "https://www.bandcamp.com/track/reserved"},
		{"type": "t", "url": "https://noitem.bandcamp.com/track/"},
		{"type": "t", "url": "https://noitem.bandcamp.com/merch/shirt"},
		{"type": "t", "url": "https://%zz.bandcamp.com/track/bad-escape"},
		{"type": "t", "url": "https://noitem.bandcamp.com/album/wrong-parsed-type"},
		{"type": "t", "url": "HTTPS://Kavinsky.Bandcamp.COM/track/nightcall"}
	]}`)))

	hits, err := a.Search(context.Background(), trackMeta(), models.ContentTypeTrack)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(hits) != 1 {
		t.Fatalf("hits = %+v, want only the last item", hits)
	}
	if hits[0].ID != "kavinsky/track/nightcall" || hits[0].URL != "HTTPS://Kavinsky.Bandcamp.COM/track/nightcall" {
		t.Errorf("hit = %+v", hits[0])
	}
}

func TestSearchCapsAtThreeInOrder(t *testing.T) {
	a, _ := newFakeBandcamp(t, nil, searchRoute(respond(`{"results": [
		{"type": "t", "url": "https://a.bandcamp.com/track/one"},
		{"type": "t", "url": "https://b.bandcamp.com/track/two"},
		{"type": "t", "url": "https://c.bandcamp.com/track/three"},
		{"type": "t", "url": "https://d.bandcamp.com/track/four"},
		{"type": "t", "url": "https://e.bandcamp.com/track/five"}
	]}`)))

	hits, err := a.Search(context.Background(), trackMeta(), models.ContentTypeTrack)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	var ids []string
	for _, h := range hits {
		ids = append(ids, h.ID)
	}
	want := []string{"a/track/one", "b/track/two", "c/track/three"}
	if !slices.Equal(ids, want) {
		t.Errorf("ids = %v, want %v", ids, want)
	}
}

func TestSearchWithoutResults(t *testing.T) {
	for name, body := range map[string]string{
		"empty list":       `{"results": []}`,
		"missing results":  `{}`,
		"null results":     `{"results": null}`,
		"results not list": `{"results": "none"}`,
		"top-level list":   `[{"type": "t", "url": "https://a.bandcamp.com/track/one"}]`,
		"top-level null":   `null`,
	} {
		t.Run(name, func(t *testing.T) {
			a, _ := newFakeBandcamp(t, nil, searchRoute(respond(body)))

			hits, err := a.Search(context.Background(), trackMeta(), models.ContentTypeTrack)
			if err != nil || len(hits) != 0 {
				t.Errorf("Search() = %v, %v, want no hits", hits, err)
			}
		})
	}
}

func TestSearchNonJSON(t *testing.T) {
	a, _ := newFakeBandcamp(t, nil, searchRoute(respond(`<html>maintenance</html>`)))

	hits, err := a.Search(context.Background(), trackMeta(), models.ContentTypeTrack)
	if hits != nil {
		t.Errorf("hits = %v, want nil", hits)
	}
	var ae *adapters.AdapterError
	if !errors.As(err, &ae) || ae.Message != "search returned non-JSON" {
		t.Errorf("err = %v, want AdapterError \"search returned non-JSON\"", err)
	}
}

func TestSearchServerErrorLogsBody(t *testing.T) {
	var logs bytes.Buffer
	a, _ := newFakeBandcamp(t, slog.New(slog.NewTextHandler(&logs, nil)), searchRoute(status(503, "overloaded backend")))

	hits, err := a.Search(context.Background(), trackMeta(), models.ContentTypeTrack)
	if hits != nil {
		t.Errorf("hits = %v, want nil", hits)
	}
	var ae *adapters.AdapterError
	if !errors.As(err, &ae) || ae.Service != "bandcamp" || ae.Message != "search HTTP 503" {
		t.Fatalf("err = %v, want AdapterError \"search HTTP 503\"", err)
	}
	if strings.Contains(err.Error(), "overloaded backend") {
		t.Errorf("error leaks body: %v", err)
	}
	for _, want := range []string{"level=WARN", "status_code=503", `body="overloaded backend"`} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log missing %q:\n%s", want, logs.String())
		}
	}
}

func TestSearchTransportError(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("connection refused")
	})}
	a := New(client, slog.New(slog.DiscardHandler))

	_, err := a.Search(context.Background(), trackMeta(), models.ContentTypeTrack)
	var ae *adapters.AdapterError
	if !errors.As(err, &ae) || !strings.HasPrefix(ae.Message, "search failed: ") || !strings.Contains(ae.Message, "connection refused") {
		t.Errorf("err = %v, want AdapterError \"search failed: …\"", err)
	}
}

func TestSearchUnsupportedTarget(t *testing.T) {
	a, requests := newFakeBandcamp(t, nil, nil)

	hits, err := a.Search(context.Background(), trackMeta(), models.ContentType("playlist"))
	if hits != nil || err != nil {
		t.Errorf("Search() = %v, %v, want nil, nil", hits, err)
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("%d requests, want 0", n)
	}
}

func TestServiceMetadata(t *testing.T) {
	a := New(http.DefaultClient, slog.New(slog.DiscardHandler))
	if a.ServiceID() != "bandcamp" {
		t.Errorf("ServiceID() = %q", a.ServiceID())
	}
	caps := a.Capabilities()
	for _, ct := range []models.ContentType{models.ContentTypeTrack, models.ContentTypeAlbum, models.ContentTypeArtist} {
		if !caps.Supports(ct) {
			t.Errorf("Capabilities().Supports(%s) = false", ct)
		}
	}
}

func TestNewDoesNotChangeSharedClientRedirectPolicy(t *testing.T) {
	client := &http.Client{}
	New(client, slog.New(slog.DiscardHandler))
	if client.CheckRedirect != nil {
		t.Error("New modified the caller's client")
	}
}
