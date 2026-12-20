package server

import (
	"context"
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

func TestHealth(t *testing.T) {
	tests := []struct {
		name      string
		pingDB    error
		redisDown bool
		status    int
		want      models.HealthResponse
	}{
		{"all up", nil, false, 200, models.HealthResponse{Status: "ok", Redis: true, Postgres: true}},
		{"postgres down", errors.New("dial tcp: refused"), false, 503, models.HealthResponse{Status: "degraded", Redis: true, Postgres: false}},
		{"redis down", nil, true, 503, models.HealthResponse{Status: "degraded", Redis: false, Postgres: true}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestServer(t, func(d *Deps) {
				d.PingDB = func(context.Context) error { return tc.pingDB }
			})
			if tc.redisDown {
				env.mr.Close()
			}
			rec := env.get("/api/v1/health")
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d", rec.Code, tc.status)
			}
			if got := decodeBody[models.HealthResponse](t, rec); got != tc.want {
				t.Errorf("body = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestServicesListsRegistryInOrder(t *testing.T) {
	ytm := newFakeAdapter("youtube_music")
	bandcamp := newFakeAdapter("bandcamp")
	bandcamp.caps = adapters.Capabilities{Track: true, Album: true}
	env := newTestServer(t, func(d *Deps) {
		d.Adapters = adapters.NewRegistry(newFakeAdapter("spotify"), ytm, bandcamp, newFakeAdapter("apple_music"))
	})

	rec := env.get("/api/v1/services")
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	got := decodeBody[models.ServicesResponse](t, rec).Services
	want := []models.ServiceInfo{
		{ID: "spotify", Name: "Spotify", Capabilities: []models.ContentType{"track", "album", "artist"}},
		{ID: "youtube_music", Name: "YouTube Music", Capabilities: []models.ContentType{"track", "album", "artist"}},
		{ID: "bandcamp", Name: "Bandcamp", Capabilities: []models.ContentType{"track", "album"}},
		{ID: "apple_music", Name: "Apple Music", Capabilities: []models.ContentType{"track", "album", "artist"}},
	}
	if !slices.EqualFunc(got, want, func(a, b models.ServiceInfo) bool {
		return a.ID == b.ID && a.Name == b.Name && slices.Equal(a.Capabilities, b.Capabilities)
	}) {
		t.Errorf("services = %+v", got)
	}
}

func TestServicesEmptyCapabilitiesIsEmptyList(t *testing.T) {
	none := newFakeAdapter("qobuz")
	none.caps = adapters.Capabilities{}
	env := newTestServer(t, func(d *Deps) { d.Adapters = adapters.NewRegistry(none) })
	if body := env.get("/api/v1/services").Body.String(); !strings.Contains(body, `"capabilities":[]`) {
		t.Errorf("body = %s", body)
	}
}

func TestServiceNames(t *testing.T) {
	want := map[string]string{
		"spotify": "Spotify", "deezer": "Deezer", "tidal": "Tidal", "youtube_music": "YouTube Music",
		"apple_music": "Apple Music", "bandcamp": "Bandcamp", "soundcloud": "SoundCloud", "qobuz": "Qobuz",
	}
	for id, name := range want {
		if got := ServiceName(id); got != name {
			t.Errorf("ServiceName(%q) = %q, want %q", id, got, name)
		}
		if !KnownServices[id] {
			t.Errorf("%s not in KnownServices", id)
		}
	}
	if len(KnownServices) != len(want) {
		t.Errorf("KnownServices = %v", KnownServices)
	}
	if got := ServiceName("napster"); got != "napster" {
		t.Errorf("unknown id = %q", got)
	}
}

func TestMetricsEndpoint(t *testing.T) {
	env := newTestServer(t)
	env.srv.Metrics.ObserveCache(false)
	env.srv.Metrics.ObserveCache(true)
	env.srv.Metrics.ObserveMatch("spotify", "isrc")
	env.srv.Metrics.ObserveAdapter("tidal", "resolve", 20*time.Millisecond, true)

	rec := env.get("/api/v1/metrics")
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/plain; version=0.0.4; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	for _, want := range []string{
		`linkhop_cache_total{result="miss"} 1`,
		`linkhop_cache_total{result="hit"} 1`,
		`linkhop_matches_total{service="spotify",outcome="isrc"} 1`,
		`linkhop_adapter_requests_total{adapter="tidal",operation="resolve",status="ok"} 1`,
	} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("metrics lack %s", want)
		}
	}
}

func TestOpenSearchDescriptionPointsAtRequestingHost(t *testing.T) {
	type openSearch struct {
		XMLName   xml.Name `xml:"http://a9.com/-/spec/opensearch/1.1/ OpenSearchDescription"`
		ShortName string   `xml:"ShortName"`
		URL       struct {
			Type     string `xml:"type,attr"`
			Template string `xml:"template,attr"`
		} `xml:"Url"`
	}
	env := newTestServer(t, withForwardedAllowIPs("10.0.0.0/8"))

	fetch := func(t *testing.T, req *http.Request) openSearch {
		t.Helper()
		rec := env.do(req)
		if rec.Code != 200 {
			t.Fatalf("status = %d", rec.Code)
		}
		if got := rec.Header().Get("Content-Type"); got != "application/opensearchdescription+xml" {
			t.Errorf("Content-Type = %q", got)
		}
		var doc openSearch
		if err := xml.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			t.Fatalf("%v: %s", err, rec.Body)
		}
		return doc
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/opensearch.xml", nil)
	req.Host = "linkhop.example"
	doc := fetch(t, req)
	if doc.ShortName != "linkhop" || doc.URL.Type != "text/html" || doc.URL.Template != "http://linkhop.example/?q={searchTerms}" {
		t.Errorf("doc = %+v", doc)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/opensearch.xml", nil)
	req.Host = "linkhop.example"
	req.RemoteAddr = "10.0.0.5:4711"
	req.Header.Set("X-Forwarded-Proto", "https")
	if got := fetch(t, req).URL.Template; got != "https://linkhop.example/?q={searchTerms}" {
		t.Errorf("forwarded template = %q", got)
	}
}

func TestQuoteAttrMatchesPython(t *testing.T) {
	tests := map[string]string{
		`http://a/?q={searchTerms}`: `"http://a/?q={searchTerms}"`,
		`a&b<c>`:                    `"a&amp;b&lt;c&gt;"`,
		`say "hi"`:                  `'say "hi"'`,
		`it's "x"`:                  `"it's &quot;x&quot;"`,
		"tab\tnl\ncr\r":             `"tab&#9;nl&#10;cr&#13;"`,
	}
	for in, want := range tests {
		if got := quoteAttr(in); got != want {
			t.Errorf("quoteAttr(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestOpenAPIEndpoint(t *testing.T) {
	env := newTestServer(t, withCORS("*"))
	rec := env.get("/api/v1/openapi.json", "Origin", "https://paul.wtf")
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("Allow-Origin = %q", got)
	}
	want, err := Spec("test")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Body.String() != string(want) {
		t.Errorf("served spec differs from Spec(\"test\")")
	}
}

func TestNoSwaggerUI(t *testing.T) {
	env := newTestServer(t)
	if rec := env.get("/api/v1/docs"); rec.Code != http.StatusNotFound {
		t.Errorf("/api/v1/docs status = %d, want 404", rec.Code)
	}
}
