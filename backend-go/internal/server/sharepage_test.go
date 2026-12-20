package server

import (
	"bytes"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/db"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const frontendIndex = `<!doctype html><html><head><title>linkhop</title>` +
	`<meta name="viewport" content="width=device-width" /></head>` +
	`<body><div id="app"></div></body></html>`

type fakeFrontend struct {
	url     string
	hits    atomic.Int32
	status  atomic.Int32
	body    atomic.Pointer[string]
	started chan struct{}
	release chan struct{}
}

func newFakeFrontend(t *testing.T) *fakeFrontend {
	t.Helper()
	f := &fakeFrontend{}
	f.status.Store(http.StatusOK)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/index.html" {
			http.NotFound(w, r)
			return
		}
		f.hits.Add(1)
		if f.release != nil {
			f.started <- struct{}{}
			<-f.release
		}
		w.WriteHeader(int(f.status.Load()))
		body := frontendIndex
		if p := f.body.Load(); p != nil {
			body = *p
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	f.url = srv.URL
	return f
}

func withFrontend(f *fakeFrontend) func(*Deps) {
	return func(d *Deps) { d.Settings.FrontendURL = f.url + "/" }
}

func (e *testEnv) getHost(target, host string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Host = host
	return e.do(req)
}

type shareFixture struct {
	env   *testEnv
	tidal *fakeAdapter
	id    string
}

func newShareFixture(t *testing.T, source *models.ResolvedContent, mutate ...func(*Deps)) shareFixture {
	t.Helper()
	tidal, spotify, deezer := convertStubs()
	if source != nil {
		tidal.resolve = resolvingTo(source)
	}
	env := newTestServer(t, append([]func(*Deps){withAdapters(tidal, spotify, deezer)}, mutate...)...)
	return shareFixture{env: env, tidal: tidal, id: shareSource(t, env)}
}

func (f shareFixture) breakConversion() {
	f.tidal.resolve = resolvingTo(nil)
	f.env.mr.FlushAll()
}

func quotedSource() *models.ResolvedContent {
	src := nightcall()
	src.Title = `Say "Hi" <now>`
	src.Artists = []string{"Kavinsky", "Lovefoxxx"}
	return src
}

func TestSharePageIsTheFrontendShellWithPreviewTags(t *testing.T) {
	fe := newFakeFrontend(t)
	fx := newShareFixture(t, quotedSource(), withFrontend(fe))

	rec := fx.env.getHost("/c/"+fx.id, "linkhop.example")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("content type = %q", got)
	}
	html := rec.Body.String()
	title := "Say &quot;Hi&quot; &lt;now&gt; · Kavinsky, Lovefoxxx"
	for _, want := range []string{
		`<div id="app"></div>`,
		`<meta name="viewport" content="width=device-width" />`,
		"<title>" + title + " · linkhop</title>",
		`<meta property="og:title" content="` + title + `" />`,
		`<meta property="og:site_name" content="linkhop" />`,
		`<meta property="og:image" content="http://linkhop.example/c/` + fx.id + `/og.png" />`,
		`<meta property="og:image:width" content="1200" />`,
		`<meta property="og:image:height" content="630" />`,
		`<meta name="twitter:card" content="summary_large_image" />`,
		`<meta property="og:type" content="music.song" />`,
		`<meta property="og:url" content="http://linkhop.example/c/` + fx.id + `" />`,
		`<meta property="og:description" content="Tidal · Spotify" />`,
		`<link rel="alternate" type="application/json+oembed" href="http://linkhop.example/api/v1/oembed?url=` +
			`http%3A%2F%2Flinkhop.example%2Fc%2F` + fx.id + `&amp;format=json" title="` + title + `" />`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("page lacks %s\n%s", want, html)
		}
	}
	if strings.Index(html, "og:title") > strings.Index(html, "</head>") {
		t.Error("tags come after </head>")
	}
	if strings.Count(html, "<title>") != 1 {
		t.Errorf("page has %d titles", strings.Count(html, "<title>"))
	}
}

func TestSharePageEscapesAsPythonDoes(t *testing.T) {
	src := nightcall()
	src.Title = `A&B <c> "d" 'e'`
	src.Artists = []string{"Tom & Jerry"}
	fx := newShareFixture(t, src, withFrontend(newFakeFrontend(t)))

	html := fx.env.getHost("/c/"+fx.id, "linkhop.example").Body.String()
	want := `<meta property="og:title" content="A&amp;B &lt;c&gt; &quot;d&quot; &#x27;e&#x27; · Tom &amp; Jerry" />`
	if !strings.Contains(html, want) {
		t.Errorf("page lacks %s\n%s", want, html)
	}
}

func TestSharePageOGTypeFollowsTheContentType(t *testing.T) {
	for kind, want := range map[models.ContentType]string{
		models.ContentTypeTrack:  "music.song",
		models.ContentTypeAlbum:  "music.album",
		models.ContentTypeArtist: "profile",
	} {
		src := nightcall()
		src.ContentType = kind
		fx := newShareFixture(t, src, withFrontend(newFakeFrontend(t)))
		html := fx.env.getHost("/c/"+fx.id, "linkhop.example").Body.String()
		if !strings.Contains(html, `<meta property="og:type" content="`+want+`" />`) {
			t.Errorf("%s page lacks og:type %s\n%s", kind, want, html)
		}
	}
}

func TestSharePageDoesNotCountAsAnOpen(t *testing.T) {
	fx := newShareFixture(t, nil, withFrontend(newFakeFrontend(t)))
	fx.env.get("/c/" + fx.id)
	fx.env.get("/c/" + fx.id)
	fx.env.get("/c/" + fx.id + "/og.png")
	fx.env.get("/api/v1/oembed?url=" + url.QueryEscape("http://linkhop.example/c/"+fx.id))
	resp := mustOK(t, fx.env.get("/api/v1/c/"+fx.id))
	if resp.Opens == nil || *resp.Opens != 1 {
		t.Errorf("opens = %v, want 1", resp.Opens)
	}
}

func TestSharePageForAnUnknownIDIsThePlainShell(t *testing.T) {
	env := newConvertServer(t, withFrontend(newFakeFrontend(t)))
	rec := env.get("/c/nothere")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
	if rec.Body.String() != frontendIndex {
		t.Errorf("body = %s", rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("content type = %q", got)
	}
}

func TestSharePageForAnUnknownIDWithoutFrontendIsEmpty(t *testing.T) {
	rec := newConvertServer(t).get("/c/nothere")
	if rec.Code != http.StatusNotFound || rec.Body.Len() != 0 {
		t.Errorf("status = %d, body = %q", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("content type = %q", got)
	}
}

func TestSharePageFetchesTheShellOnceWhileItIsFresh(t *testing.T) {
	fe := newFakeFrontend(t)
	fx := newShareFixture(t, nil, withFrontend(fe))
	now := time.Now()
	fx.env.srv.shell.now = func() time.Time { return now }

	fx.env.get("/c/" + fx.id)
	now = now.Add(59 * time.Second)
	fx.env.get("/c/" + fx.id)
	if got := fe.hits.Load(); got != 1 {
		t.Fatalf("frontend hits = %d, want 1", got)
	}
	now = now.Add(2 * time.Second)
	fx.env.get("/c/" + fx.id)
	if got := fe.hits.Load(); got != 2 {
		t.Errorf("frontend hits after the TTL = %d, want 2", got)
	}
}

func TestSharePageKeepsAStaleShellWhenTheRefreshFails(t *testing.T) {
	fe := newFakeFrontend(t)
	fx := newShareFixture(t, nil, withFrontend(fe))
	now := time.Now()
	fx.env.srv.shell.now = func() time.Time { return now }

	fx.env.get("/c/" + fx.id)
	fe.status.Store(http.StatusBadGateway)
	now = now.Add(2 * time.Minute)
	rec := fx.env.get("/c/" + fx.id)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `<div id="app"></div>`) || !strings.Contains(rec.Body.String(), "og:title") {
		t.Errorf("stale page = %d %s", rec.Code, rec.Body)
	}
	if got := fe.hits.Load(); got != 2 {
		t.Errorf("frontend hits = %d, want a failed refresh", got)
	}
	fe.status.Store(http.StatusOK)
	now = now.Add(shellBackoff)
	fx.env.get("/c/" + fx.id)
	if got := fe.hits.Load(); got != 3 {
		t.Errorf("frontend hits = %d, want a retry once the backoff is over", got)
	}
}

func TestSharePageBacksOffAfterAFailedFetch(t *testing.T) {
	fe := newFakeFrontend(t)
	fe.status.Store(http.StatusBadGateway)
	fx := newShareFixture(t, nil, withFrontend(fe))
	now := time.Now()
	fx.env.srv.shell.now = func() time.Time { return now }

	for range 3 {
		rec := fx.env.get("/c/" + fx.id)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `<meta http-equiv="refresh"`) {
			t.Fatalf("fallback page = %d %s", rec.Code, rec.Body)
		}
		now = now.Add(shellBackoff / 4)
	}
	if got := fe.hits.Load(); got != 1 {
		t.Errorf("frontend hits within the backoff = %d, want 1", got)
	}
	now = now.Add(shellBackoff)
	fx.env.get("/c/" + fx.id)
	if got := fe.hits.Load(); got != 2 {
		t.Errorf("frontend hits after the backoff = %d, want 2", got)
	}

	fe.status.Store(http.StatusOK)
	now = now.Add(shellBackoff)
	rec := fx.env.get("/c/" + fx.id)
	if got := fe.hits.Load(); got != 3 || !strings.Contains(rec.Body.String(), `<div id="app"></div>`) {
		t.Errorf("recovery: hits = %d, body = %s", got, rec.Body)
	}
}

func TestSharePageServesTheStaleShellDuringTheBackoff(t *testing.T) {
	fe := newFakeFrontend(t)
	fx := newShareFixture(t, nil, withFrontend(fe))
	now := time.Now()
	fx.env.srv.shell.now = func() time.Time { return now }

	fx.env.get("/c/" + fx.id)
	fe.status.Store(http.StatusBadGateway)
	now = now.Add(shellTTL + time.Second)
	for range 2 {
		if rec := fx.env.get("/c/" + fx.id); !strings.Contains(rec.Body.String(), `<div id="app"></div>`) {
			t.Fatalf("stale page = %d %s", rec.Code, rec.Body)
		}
	}
	if got := fe.hits.Load(); got != 2 {
		t.Errorf("frontend hits = %d, want 2 (first fetch and one failed refresh)", got)
	}
}

func TestSharePageRejectsAnOversizedShell(t *testing.T) {
	fe := newFakeFrontend(t)
	fx := newShareFixture(t, nil, withFrontend(fe))
	now := time.Now()
	fx.env.srv.shell.now = func() time.Time { return now }

	exact := frontendIndex + strings.Repeat(" ", maxShellLength-len(frontendIndex))
	fe.body.Store(&exact)
	if rec := fx.env.get("/c/" + fx.id); !strings.Contains(rec.Body.String(), "og:title") || !strings.Contains(rec.Body.String(), `<div id="app"></div>`) {
		t.Fatalf("a shell of exactly the limit was refused: %.200s", rec.Body)
	}

	over := exact + "<!--over-->"
	fe.body.Store(&over)
	now = now.Add(shellTTL + shellBackoff)
	rec := fx.env.get("/c/" + fx.id)
	if got := fe.hits.Load(); got != 2 {
		t.Fatalf("frontend hits = %d, want 2", got)
	}
	if strings.Contains(rec.Body.String(), "<!--over-->") || !strings.Contains(rec.Body.String(), "og:title") {
		t.Errorf("an oversized refresh replaced the stale shell")
	}

	fresh := newShareFixture(t, nil, withFrontend(fe))
	rec = fresh.env.get("/c/" + fresh.id)
	if strings.Contains(rec.Body.String(), "<!--over-->") || !strings.Contains(rec.Body.String(), `<meta http-equiv="refresh"`) {
		t.Errorf("without a stale shell the oversized one must fall back: %.200s", rec.Body)
	}
}

func TestPreviewEscapesHostileInputEverywhere(t *testing.T) {
	src := nightcall()
	src.Title = `A&B <c> "d" 'e'`
	src.Artists = []string{`X & <Y>`}
	const escapedTitle = `A&amp;B &lt;c&gt; &quot;d&quot; &#x27;e&#x27; · X &amp; &lt;Y&gt;`
	wants := []string{
		"<title>" + escapedTitle + " · linkhop</title>",
		`<meta property="og:title" content="` + escapedTitle + `" />`,
		`title="` + escapedTitle + `" />`,
	}
	for name, mutate := range map[string]func(*Deps){
		"with shell":    withFrontend(newFakeFrontend(t)),
		"without shell": func(d *Deps) {},
	} {
		t.Run(name, func(t *testing.T) {
			fx := newShareFixture(t, src, mutate)
			html := fx.env.get("/c/" + fx.id).Body.String()
			for _, want := range wants {
				if !strings.Contains(html, want) {
					t.Errorf("page lacks %s\n%s", want, html)
				}
			}
			for _, raw := range []string{`<c>`, `"d"`, `'e'`, `<Y>`} {
				if strings.Contains(html, raw) {
					t.Errorf("page contains the raw %s\n%s", raw, html)
				}
			}
		})
	}
}

func TestFallbackPageEscapesTheForwardTarget(t *testing.T) {
	shares := newMemShares()
	shares.rows["hostile"] = db.Conversion{ShortID: "hostile", SourceURL: `https://x.test/a"<b>&c='d'`}
	env := newConvertServer(t, func(d *Deps) { d.Shares = shares })

	html := env.get("/c/hostile").Body.String()
	target := `/?url=https%3A%2F%2Fx.test%2Fa%22%3Cb%3E%26c%3D%27d%27`
	for _, want := range []string{
		`<meta http-equiv="refresh" content="0; url=` + target + `" />`,
		`<body><a href="` + target + `">linkhop</a></body>`,
		`<title>linkhop · linkhop</title>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("page lacks %s\n%s", want, html)
		}
	}
	if strings.Contains(html, `a"<b>`) || strings.Contains(html, "c='d'") {
		t.Errorf("the source URL reached the page unquoted: %s", html)
	}
}

func TestSharePageWithoutAReachableFrontendStillPreviewsAndForwards(t *testing.T) {
	for name, mutate := range map[string]func(*Deps){
		"bad gateway": func(d *Deps) {
			fe := newFakeFrontend(t)
			fe.status.Store(http.StatusBadGateway)
			withFrontend(fe)(d)
		},
		"no frontend": func(d *Deps) { d.Settings.FrontendURL = "" },
	} {
		t.Run(name, func(t *testing.T) {
			fx := newShareFixture(t, nil, mutate)
			rec := fx.env.get("/c/" + fx.id)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d", rec.Code)
			}
			html := rec.Body.String()
			for _, want := range []string{
				`<!doctype html><html><head><meta charset="utf-8" />`,
				"<title>Nightcall · Kavinsky · linkhop</title>",
				`property="og:title"`,
				`<meta http-equiv="refresh" content="0; url=/?url=https%3A%2F%2Ftidal.com%2Ftrack%2F1" />`,
				`<body><a href="/?url=https%3A%2F%2Ftidal.com%2Ftrack%2F1">linkhop</a></body></html>`,
			} {
				if !strings.Contains(html, want) {
					t.Errorf("page lacks %s\n%s", want, html)
				}
			}
		})
	}
}

func TestSharePageWhenTheConversionFails(t *testing.T) {
	fx := newShareFixture(t, nil, withFrontend(newFakeFrontend(t)))
	fx.breakConversion()
	rec := fx.env.get("/c/" + fx.id)
	if rec.Code != http.StatusOK || rec.Body.String() != frontendIndex {
		t.Errorf("with shell = %d %s", rec.Code, rec.Body)
	}

	fx = newShareFixture(t, nil)
	fx.breakConversion()
	rec = fx.env.get("/c/" + fx.id)
	want := `<!doctype html><html><head><meta charset="utf-8" /><title>linkhop · linkhop</title>` +
		`<meta http-equiv="refresh" content="0; url=/?url=https%3A%2F%2Ftidal.com%2Ftrack%2F1" /></head>` +
		`<body><a href="/?url=https%3A%2F%2Ftidal.com%2Ftrack%2F1">linkhop</a></body></html>`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("without shell = %d %s", rec.Code, rec.Body)
	}
}

func TestSharePageFetchesTheShellOnceForConcurrentRequests(t *testing.T) {
	fe := newFakeFrontend(t)
	fe.started = make(chan struct{}, 64)
	fe.release = make(chan struct{})
	fx := newShareFixture(t, nil, withFrontend(fe))

	const requests = 32
	var wg sync.WaitGroup
	bodies := make([]string, requests)
	for i := range requests {
		wg.Go(func() {
			rec := httptest.NewRecorder()
			fx.env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/c/"+fx.id, nil))
			bodies[i] = rec.Body.String()
		})
	}
	<-fe.started
	time.Sleep(50 * time.Millisecond)
	close(fe.release)
	wg.Wait()

	if got := fe.hits.Load(); got != 1 {
		t.Errorf("frontend hits = %d, want 1", got)
	}
	for i, body := range bodies {
		if !strings.Contains(body, `<div id="app"></div>`) || !strings.Contains(body, "og:title") {
			t.Errorf("request %d got %s", i, body)
		}
	}
}

func TestShareOGImageIsA1200x630PNG(t *testing.T) {
	fx := newShareFixture(t, nil)
	rec := fx.env.get("/c/" + fx.id + "/og.png")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "image/png" {
		t.Errorf("content type = %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=3600" {
		t.Errorf("cache control = %q", got)
	}
	if !bytes.HasPrefix(rec.Body.Bytes(), []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatalf("not a PNG: %q", rec.Body.Bytes()[:8])
	}
	cfg, err := png.DecodeConfig(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 1200 || cfg.Height != 630 {
		t.Errorf("size = %dx%d", cfg.Width, cfg.Height)
	}
}

func TestShareOGImageForAnUnknownIDIs404(t *testing.T) {
	assertError(t, newConvertServer(t).get("/c/nothere/og.png"), http.StatusNotFound, "share_not_found", "short id not found: nothere")
}

func TestShareOGImageFailsWithTheConversionError(t *testing.T) {
	fx := newShareFixture(t, nil)
	fx.breakConversion()
	assertError(t, fx.env.get("/c/"+fx.id+"/og.png"), http.StatusNotFound, "source_unavailable", "")
}

func TestOEmbedReturnsMetadataForAShareURL(t *testing.T) {
	fx := newShareFixture(t, nil)
	rec := fx.env.getHost("/api/v1/oembed?url="+url.QueryEscape("http://linkhop.example/c/"+fx.id), "linkhop.example")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("content type = %q", got)
	}
	want := `{"version":"1.0","type":"link","title":"Nightcall · Kavinsky","author_name":"Kavinsky",` +
		`"provider_name":"linkhop","provider_url":"http://linkhop.example",` +
		`"thumbnail_url":"http://linkhop.example/c/` + fx.id + `/og.png","thumbnail_width":1200,"thumbnail_height":630}`
	if rec.Body.String() != want {
		t.Errorf("body = %s\nwant   %s", rec.Body, want)
	}
}

func TestOEmbedAcceptsEveryShapeOfShareURL(t *testing.T) {
	fx := newShareFixture(t, nil)
	for _, shareURL := range []string{
		"http://linkhop.example/c/" + fx.id,
		"https://other.example/c/" + fx.id + "/",
		"/c/" + fx.id,
		"//linkhop.example/c/" + fx.id + "?utm=1#top",
		"http://linkhop.example/c/" + fx.id + ";x=1",
		" \thttp://linkhop.example/c/" + fx.id + "\n",
	} {
		rec := fx.env.get("/api/v1/oembed?url=" + url.QueryEscape(shareURL) + "&format=JSON")
		if rec.Code != http.StatusOK {
			t.Errorf("url %q: status = %d, body = %s", shareURL, rec.Code, rec.Body)
		}
	}
}

func TestOEmbedRejections(t *testing.T) {
	fx := newShareFixture(t, nil)
	get := func(params ...string) *httptest.ResponseRecorder {
		q := url.Values{}
		for i := 0; i+1 < len(params); i += 2 {
			q.Set(params[i], params[i+1])
		}
		return fx.env.get("/api/v1/oembed?" + q.Encode())
	}
	good := "http://linkhop.example/c/" + fx.id

	assertError(t, get("url", good, "format", "xml"), http.StatusNotImplemented, "unsupported_format", "only json oEmbed is supported")
	assertError(t, get("url", good, "format", ""), http.StatusNotImplemented, "unsupported_format", "")
	assertError(t, get("format", "xml"), http.StatusUnprocessableEntity, "invalid_request", "url: field required")
	assertError(t, get(), http.StatusUnprocessableEntity, "invalid_request", "url: field required")
	for _, bad := range []string{
		"http://linkhop.example/",
		"http://linkhop.example/c/",
		"http://linkhop.example/c/" + fx.id + "/og.png",
		"http://linkhop.example/x/" + fx.id,
		"http://linkhop.example/c/a%20b",
		"http://linkhop.example/c/é",
		"not a url",
		"",
	} {
		assertError(t, get("url", bad), http.StatusBadRequest, "invalid_url", "expected a /c/<id> share URL")
	}
	assertError(t, get("url", "http://linkhop.example/c/nothere"), http.StatusNotFound, "share_not_found", "short id not found: nothere")
}

func TestShareRoutesAreNotRateLimitedAndRefuseHEAD(t *testing.T) {
	fx := newShareFixture(t, nil, withFrontend(newFakeFrontend(t)))
	for _, target := range []string{"/c/" + fx.id, "/c/" + fx.id + "/og.png", "/api/v1/oembed?url=%2Fc%2F" + fx.id} {
		rec := fx.env.get(target)
		if got := rec.Header().Get("X-RateLimit-Limit"); got != "" {
			t.Errorf("%s: X-RateLimit-Limit = %q", target, got)
		}
		head := fx.env.do(httptest.NewRequest(http.MethodHead, target, nil))
		if head.Code != http.StatusMethodNotAllowed {
			t.Errorf("HEAD %s = %d, want 405", target, head.Code)
		}
	}
}

func TestMuxRoutesOGBeforeService(t *testing.T) {
	fx := newShareFixture(t, nil, withFrontend(newFakeFrontend(t)))

	og := fx.env.get("/c/abc/og.png")
	assertError(t, og, http.StatusNotFound, "share_not_found", "short id not found: abc")
	if got := og.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("og.png of an unknown id answered %q, want the JSON error of the image handler", got)
	}
	page := fx.env.get("/c/abc")
	if page.Code != http.StatusNotFound || page.Body.String() != frontendIndex {
		t.Errorf("/c/abc = %d %s, want the shell with 404", page.Code, page.Body)
	}

	if got := fx.env.get("/c/" + fx.id + "/og.png").Header().Get("Content-Type"); got != "image/png" {
		t.Errorf("og.png content type = %q", got)
	}
	if got := fx.env.get("/c/" + fx.id).Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("page content type = %q", got)
	}

	assertError(t, fx.env.get("/c/abc/spotify"), http.StatusNotFound, "share_not_found", "short id not found: abc")
	redirect := fx.env.get("/c/" + fx.id + "/spotify")
	if redirect.Code != http.StatusFound || redirect.Header().Get("Location") != spotifyTrackURL {
		t.Errorf("/c/<id>/spotify = %d, Location %q, want the redirect handler", redirect.Code, redirect.Header().Get("Location"))
	}
}

// The expected values come from Python's urlparse and the share path regex.
func TestSharePathID(t *testing.T) {
	for raw, want := range map[string]string{
		"http://h/c/abc":         "abc",
		"https://h:80/c/A_b-9/":  "A_b-9",
		"/c/abc":                 "abc",
		"//h/c/abc?x=/c/zzz":     "abc",
		"//h/c/abc#/c/zzz":       "abc",
		"c/abc":                  "",
		"http://h/c/abc;p=1":     "abc",
		"http://h/c/abc/;p=1":    "abc",
		"\x01 http://h/c/abc":    "abc",
		"htt\tp://h/\nc/abc":     "abc",
		"http://h/c/abc//":       "",
		"http://h/c/abc/def":     "",
		"http://h/c/":            "",
		"http://h?/c/abc":        "",
		"http://h#/c/abc":        "",
		"mailto:/c/abc":          "abc",
		"http://h/c/ab c":        "",
		"http://[::1]/c/abc":     "abc",
		"1http://h/c/abc":        "",
		"a:b/c/abc":              "",
		"http://h/c/abc\u2028":   "",
		"http://exa mple/c/abc":  "abc",
		"http://h/c/\u0430bc":    "",
		"http://h/c/abc%41":      "",
		"http://h/C/abc":         "",
		"http://h//c/abc":        "",
		"//c/abc":                "",
		"http://h/c/abc;p=1;q=2": "abc",
		"http://h/c/abc;p=1/x":   "",
		"http://h/c/abc?;":       "abc",
		"ftp://h/c/abc;p=1":      "abc",
		"foo://h/c/abc;p=1":      "",
		"http://h/c/abc/?x#y":    "abc",
		"http://h/c/ab\x00c":     "",
		"http://h/c/abc\x85":     "",
		"http://h/c/abc\u00a0":   "",
		"http://h/c/__init__":    "__init__",
		"http://h/c/-":           "-",
		"c:/c/abc":               "abc",
		"+a:/c/abc":              "",
		"a+b:/c/abc":             "abc",
		"a.b:/c/abc":             "abc",
		"http:///c/abc":          "abc",
		"http:/c/abc":            "abc",
		"http:c/abc":             "",
		"/c/abc;x":               "abc",
		"\u00e9http://h/c/abc":   "",
		"":                       "",
	} {
		got, ok := sharePathID(raw)
		if got != want || ok != (want != "") {
			t.Errorf("sharePathID(%q) = %q, %v; want %q", raw, got, ok, want)
		}
	}
}
