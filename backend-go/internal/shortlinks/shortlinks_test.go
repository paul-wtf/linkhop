package shortlinks

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/urlparser"
)

type reply struct {
	status   int
	location string
	body     string
}

func redirect(location string) reply { return reply{status: http.StatusFound, location: location} }

func page(body string) reply { return reply{status: http.StatusOK, body: body} }

type fake struct {
	mu       sync.Mutex
	requests []string
	dials    []string
}

func (f *fake) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

func (f *fake) dialed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.dials...)
}

func newClient(t *testing.T, routes map[string]reply) (*http.Client, *fake) {
	t.Helper()
	f := &fake{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.ToLower(r.Host) + r.URL.RequestURI()
		f.mu.Lock()
		f.requests = append(f.requests, key)
		f.mu.Unlock()
		rep, ok := routes[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if rep.location != "" {
			w.Header().Set("Location", rep.location)
		}
		w.WriteHeader(rep.status)
		w.Write([]byte(rep.body))
	}))
	t.Cleanup(srv.Close)

	transport := srv.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	var dialer net.Dialer
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		f.mu.Lock()
		f.dials = append(f.dials, addr)
		f.mu.Unlock()
		return dialer.DialContext(ctx, network, srv.Listener.Addr().String())
	}
	t.Cleanup(func() {
		for _, addr := range f.dialed() {
			host, port, err := net.SplitHostPort(addr)
			known := false
			if idx := strings.IndexFunc(host, func(r rune) bool { return r >= 0x80 }); idx < 0 {
				_, known = allowedHops[strings.ToLower(host)]
			}
			if err != nil || port != "443" || !known {
				t.Errorf("transport dialed %q; want an allowlisted shortener host on port 443", addr)
			}
		}
	})
	return &http.Client{Transport: transport}, f
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func wantUnsupported(t *testing.T, err error, message string) {
	t.Helper()
	if !errors.Is(err, urlparser.ErrUnsupportedURL) {
		t.Fatalf("err = %v; want ErrUnsupportedURL", err)
	}
	ue, ok := errors.AsType[*urlparser.UnsupportedError](err)
	if !ok || ue.Msg != message {
		t.Fatalf("err = %#v; want UnsupportedError with message %q", err, message)
	}
}

const (
	msgUnresolved  = "short link could not be resolved"
	msgUnsupported = "short link leads to an unsupported address"
	msgTooOften    = "short link redirects too often"
)

func TestIsShortLink(t *testing.T) {
	cases := map[string]bool{
		"https://spotify.link/hRkBrwub9xb":              true,
		"https://spotify.app.link/x":                    true,
		"https://link.deezer.com/s/30abc":               true,
		"https://dzr.page.link/abc":                     true,
		"https://apple.co/3xyz":                         true,
		"https://on.soundcloud.com/abc":                 true,
		"https://song.link/i/12345":                     true,
		"https://album.link/s/abc":                      true,
		"https://artist.link/s/abc":                     true,
		"https://odesli.co/s/abc":                       true,
		"https://SPOTIFY.LINK/abc":                      true,
		"https://spotify.link:443/abc":                  true,
		"http://spotify.link/abc":                       true,
		"https://open.spotify.com/track/7xtG2Kac0KPcd1": false,
		"https://www.deezer.com/track/3135556":          false,
		"https://music.apple.com/de/song/12345":         false,
		"https://spotify.link.evil.example/abc":         false,
		"https://spotify.l\u0130nk/abc":                 false,
		"https://spotify.lin\u212a/abc":                 false,
		"https://spotify.l%C4%B0nk/abc":                 false,
		"https://evil.example/spotify.link":             false,
		"spotify.link/abc":                              false,
		"spotify:track:7xtG2Kac0KPcd1ThPEGbZw":          false,
		"":                                              false,
		"://":                                           false,
	}
	for raw, want := range cases {
		if got := IsShortLink(raw); got != want {
			t.Errorf("IsShortLink(%q) = %v; want %v", raw, got, want)
		}
	}
}

func TestExpandOrdinaryLinkIsReturnedWithoutARequest(t *testing.T) {
	client, f := newClient(t, nil)
	raw := "https://open.spotify.com/track/7xtG2Kac0KPcd1ThPEGbZw"
	got, err := Expand(t.Context(), client, raw)
	if err != nil || got != raw {
		t.Fatalf("Expand = %q, %v; want %q", got, err, raw)
	}
	if n := len(f.seen()); n != 0 {
		t.Fatalf("%d requests; want none", n)
	}
}

func TestExpandSpotifyShortLinkIsReadFromTheLandingPage(t *testing.T) {
	client, _ := newClient(t, map[string]reply{
		"spotify.link/hRkBrwub9xb":               {status: 307, location: "https://spotify.app.link/hRkBrwub9xb?_p=c41129"},
		"spotify.app.link/hRkBrwub9xb?_p=c41129": page(fixture(t, "spotify_app_link.html")),
	})
	got, err := Expand(t.Context(), client, "https://spotify.link/hRkBrwub9xb")
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://open.spotify.com/track/7xtG2Kac0KPcd1ThPEGbZw"; got != want {
		t.Fatalf("Expand = %q; want %q", got, want)
	}
}

func TestExpandDeezerShortLinkFollowsTheRedirect(t *testing.T) {
	client, _ := newClient(t, map[string]reply{
		"link.deezer.com/s/30abc": redirect("https://www.deezer.com/track/3135556?utm_source=deezer"),
	})
	got, err := Expand(t.Context(), client, "https://link.deezer.com/s/30abc")
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://www.deezer.com/track/3135556?utm_source=deezer"; got != want {
		t.Fatalf("Expand = %q; want %q", got, want)
	}
}

func TestExpandAggregatorsAndNewShorteners(t *testing.T) {
	client, _ := newClient(t, map[string]reply{
		"apple.co/3xyz":      redirect("https://music.apple.com/de/song/12345"),
		"song.link/i/12345":  page(`<a href="https://open.spotify.com/track/4cOdK2wGLETKBW3PvgPWqT">Spotify</a>`),
		"dzr.page.link/bad":  redirect("https://evil.example/steal"),
		"odesli.co/s/yt":     redirect("https://music.youtube.com/watch?v=dQw4w9WgXcQ"),
		"album.link/s/tidal": redirect("https://listen.tidal.com/album/12345"),
	})
	ctx := t.Context()

	got, err := Expand(ctx, client, "https://apple.co/3xyz")
	if err != nil || got != "https://music.apple.com/de/song/12345" {
		t.Fatalf("apple.co: %q, %v", got, err)
	}
	got, err = Expand(ctx, client, "https://song.link/i/12345")
	if err != nil || got != "https://open.spotify.com/track/4cOdK2wGLETKBW3PvgPWqT" {
		t.Fatalf("song.link: %q, %v", got, err)
	}
	got, err = Expand(ctx, client, "https://odesli.co/s/yt")
	if err != nil || got != "https://music.youtube.com/watch?v=dQw4w9WgXcQ" {
		t.Fatalf("odesli.co: %q, %v", got, err)
	}
	got, err = Expand(ctx, client, "https://album.link/s/tidal")
	if err != nil || got != "https://listen.tidal.com/album/12345" {
		t.Fatalf("album.link: %q, %v", got, err)
	}
	_, err = Expand(ctx, client, "https://dzr.page.link/bad")
	wantUnsupported(t, err, msgUnsupported)
}

func TestExpandRefusesRedirectsOutsideTheShortenersAllowlist(t *testing.T) {
	cases := []struct {
		name, from, location string
	}{
		{"foreign host", "https://link.deezer.com/s/a", "https://169.254.169.254/latest/meta-data"},
		{"plain http", "https://link.deezer.com/s/a", "http://www.deezer.com/track/3135556"},
		{"apple.co to spotify", "https://apple.co/a", "https://open.spotify.com/track/7xtG2Kac0KPcd1ThPEGbZw"},
		{"spotify.link to deezer", "https://spotify.link/a", "https://www.deezer.com/track/3135556"},
		{"deezer to apple", "https://link.deezer.com/s/a", "https://music.apple.com/de/song/12345"},
		{"soundcloud to spotify", "https://on.soundcloud.com/a", "https://open.spotify.com/track/7xtG2Kac0KPcd1ThPEGbZw"},
		{"suffix lookalike", "https://spotify.link/a", "https://open.spotify.com.evil.example/track/x"},
		{"prefix lookalike", "https://spotify.link/a", "https://evilopen.spotify.com/track/x"},
		{"userinfo trick", "https://spotify.link/a", "https://open.spotify.com@evil.example/track/x"},
		{"scheme-relative foreign host", "https://spotify.link/a", "//evil.example/track/x"},
		{"explicit port", "https://spotify.link/a", "https://open.spotify.com:8443/track/7xtG2Kac0KPcd1ThPEGbZw"},
		{"port 80", "https://spotify.link/a", "https://open.spotify.com:80/track/7xtG2Kac0KPcd1ThPEGbZw"},
		{"dotted capital I in host", "https://spotify.link/a", "https://open.spot\u0130fy.com/track/7xtG2Kac0KPcd1ThPEGbZw"},
		{"kelvin sign in host", "https://spotify.link/a", "https://spotify.lin\u212a/a"},
		{"percent-encoded dotted capital I", "https://spotify.link/a", "https://open.spot%C4%B0fy.com/track/x"},
		{"other scheme", "https://spotify.link/a", "ftp://open.spotify.com/track/x"},
		{"no host", "https://spotify.link/a", "https:///track/x"},
		{"mixed case foreign host", "https://spotify.link/a", "https://Evil.Example/x"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			routes := map[string]reply{}
			routes[strings.TrimPrefix(tc.from, "https://")] = redirect(tc.location)
			client, f := newClient(t, routes)
			_, err := Expand(t.Context(), client, tc.from)
			wantUnsupported(t, err, msgUnsupported)
			if n := len(f.seen()); n != 1 {
				t.Fatalf("requests = %v; want only the first hop", f.seen())
			}
		})
	}
}

func TestExpandRefusesLocationThatDoesNotParse(t *testing.T) {
	for _, location := range []string{
		`https://evil.example\@open.spotify.com/track/x`,
		"https://open.spotify.com:bad/track/x",
	} {
		t.Run(location, func(t *testing.T) {
			client, f := newClient(t, map[string]reply{"spotify.link/a": redirect(location)})
			_, err := Expand(t.Context(), client, "https://spotify.link/a")
			if !errors.Is(err, urlparser.ErrUnsupportedURL) {
				t.Fatalf("err = %v; want ErrUnsupportedURL", err)
			}
			if n := len(f.seen()); n != 1 {
				t.Fatalf("requests = %v; want only the first hop", f.seen())
			}
		})
	}
}

func TestExpandAcceptsAllowedRedirectsRegardlessOfHostCase(t *testing.T) {
	client, _ := newClient(t, map[string]reply{
		"spotify.link/a": redirect("https://OPEN.Spotify.com/track/7xtG2Kac0KPcd1ThPEGbZw"),
	})
	got, err := Expand(t.Context(), client, "https://SPOTIFY.LINK/a")
	if err != nil || got != "https://OPEN.Spotify.com/track/7xtG2Kac0KPcd1ThPEGbZw" {
		t.Fatalf("Expand = %q, %v", got, err)
	}
}

func TestExpandDoesNotFetchLookalikeStartHosts(t *testing.T) {
	client, f := newClient(t, nil)
	for _, raw := range []string{
		"https://spotify.l\u0130nk/a",
		"https://spotify.lin\u212a/a",
		"https://spotify.l%C4%B0nk/a",
	} {
		got, err := Expand(t.Context(), client, raw)
		if err != nil || got != raw {
			t.Errorf("Expand(%q) = %q, %v; want the URL back untouched", raw, got, err)
		}
	}
	if n := len(f.dialed()); n != 0 {
		t.Fatalf("dialed %v; want nothing", f.dialed())
	}
}

func TestExpandRefusesStartURLThatIsNotPlainHTTPS(t *testing.T) {
	for _, raw := range []string{
		"http://spotify.link/a",
		"http://spotify.link:8080/a",
		"https://spotify.link:8080/a",
		"https://spotify.link:80/a",
	} {
		t.Run(raw, func(t *testing.T) {
			client, f := newClient(t, map[string]reply{})
			_, err := Expand(t.Context(), client, raw)
			wantUnsupported(t, err, msgUnsupported)
			if len(f.seen()) != 0 || len(f.dialed()) != 0 {
				t.Fatalf("requests %v, dials %v; want none", f.seen(), f.dialed())
			}
		})
	}
}

func TestExpandAcceptsStartURLWithPort443(t *testing.T) {
	client, _ := newClient(t, map[string]reply{
		"spotify.link:443/a": redirect("https://open.spotify.com/track/7xtG2Kac0KPcd1ThPEGbZw"),
	})
	got, err := Expand(t.Context(), client, "https://spotify.link:443/a")
	if err != nil || got != "https://open.spotify.com/track/7xtG2Kac0KPcd1ThPEGbZw" {
		t.Fatalf("Expand = %q, %v", got, err)
	}
}

func TestExpandAcceptsExplicitPort443(t *testing.T) {
	client, _ := newClient(t, map[string]reply{
		"spotify.link/a": redirect("https://open.spotify.com:443/track/7xtG2Kac0KPcd1ThPEGbZw"),
	})
	got, err := Expand(t.Context(), client, "https://spotify.link/a")
	if err != nil || got != "https://open.spotify.com:443/track/7xtG2Kac0KPcd1ThPEGbZw" {
		t.Fatalf("Expand = %q, %v", got, err)
	}
}

func TestExpandResolvesRelativeLocationAgainstTheCurrentURL(t *testing.T) {
	client, f := newClient(t, map[string]reply{
		"spotify.link/a/b":   redirect("../c?x=1"),
		"spotify.link/c?x=1": redirect("/d"),
		"spotify.link/d":     redirect("//spotify.app.link/e"),
		"spotify.app.link/e": page(`<a href="https://open.spotify.com/album/1A2b3C">x</a>`),
	})
	got, err := Expand(t.Context(), client, "https://spotify.link/a/b")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://open.spotify.com/album/1A2b3C" {
		t.Fatalf("Expand = %q", got)
	}
	want := []string{"spotify.link/a/b", "spotify.link/c?x=1", "spotify.link/d", "spotify.app.link/e"}
	if seen := f.seen(); !slices.Equal(seen, want) {
		t.Fatalf("requests = %v; want %v", seen, want)
	}
}

func TestExpandRefusesRedirectLoopAfterFiveRequests(t *testing.T) {
	client, f := newClient(t, map[string]reply{
		"spotify.link/a": {status: 307, location: "https://spotify.link/a"},
	})
	_, err := Expand(t.Context(), client, "https://spotify.link/a")
	wantUnsupported(t, err, msgTooOften)
	if n := len(f.seen()); n != 5 {
		t.Fatalf("%d requests; want 5", n)
	}
}

func TestExpandSixHopsEndWithTooManyRedirects(t *testing.T) {
	routes := map[string]reply{}
	for i := 1; i <= 6; i++ {
		routes[fmt.Sprintf("spotify.link/%d", i)] = redirect(fmt.Sprintf("https://spotify.link/%d", i+1))
	}
	routes["spotify.link/7"] = page(`<a href="https://open.spotify.com/track/7xtG2Kac0KPcd1ThPEGbZw">x</a>`)
	client, f := newClient(t, routes)
	_, err := Expand(t.Context(), client, "https://spotify.link/1")
	wantUnsupported(t, err, msgTooOften)
	if n := len(f.seen()); n != 5 {
		t.Fatalf("%d requests; want 5", n)
	}
}

func TestExpandFifthRequestMayStillReturnALandingPage(t *testing.T) {
	routes := map[string]reply{}
	for i := 1; i <= 4; i++ {
		routes[fmt.Sprintf("spotify.link/%d", i)] = redirect(fmt.Sprintf("https://spotify.link/%d", i+1))
	}
	routes["spotify.link/5"] = page(`<a href="https://open.spotify.com/track/7xtG2Kac0KPcd1ThPEGbZw">x</a>`)
	client, _ := newClient(t, routes)
	got, err := Expand(t.Context(), client, "https://spotify.link/1")
	if err != nil || got != "https://open.spotify.com/track/7xtG2Kac0KPcd1ThPEGbZw" {
		t.Fatalf("Expand = %q, %v", got, err)
	}
}

func TestExpandRefusesLandingPageWithoutAServiceLink(t *testing.T) {
	client, _ := newClient(t, map[string]reply{
		"spotify.app.link/x": page("<html>nothing here</html>"),
	})
	_, err := Expand(t.Context(), client, "https://spotify.app.link/x")
	wantUnsupported(t, err, msgUnresolved)
}

func TestExpandIgnoresServiceLinksInNon200Responses(t *testing.T) {
	body := `<a href="https://open.spotify.com/track/7xtG2Kac0KPcd1ThPEGbZw">x</a>`
	for _, status := range []int{http.StatusNotFound, http.StatusInternalServerError, http.StatusMultipleChoices, http.StatusNotModified} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			client, _ := newClient(t, map[string]reply{
				"spotify.app.link/x": {status: status, body: body},
			})
			_, err := Expand(t.Context(), client, "https://spotify.app.link/x")
			wantUnsupported(t, err, msgUnresolved)
		})
	}
}

func TestExpandTreatsRedirectWithoutLocationAsAnOrdinaryResponse(t *testing.T) {
	client, _ := newClient(t, map[string]reply{
		"spotify.link/a": {status: http.StatusFound, body: `<a href="https://open.spotify.com/track/7xtG2Kac0KPcd1ThPEGbZw">x</a>`},
	})
	_, err := Expand(t.Context(), client, "https://spotify.link/a")
	wantUnsupported(t, err, msgUnresolved)
}

func TestExpandUnreachableShortHostIsRefused(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("boom")
	})}
	_, err := Expand(t.Context(), client, "https://spotify.link/a")
	wantUnsupported(t, err, msgUnresolved)
}

func TestExpandReturnsContextErrorWhenCancelled(t *testing.T) {
	client, _ := newClient(t, map[string]reply{"spotify.link/a": redirect("https://spotify.link/a")})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := Expand(ctx, client, "https://spotify.link/a")
	if !errors.Is(err, context.Canceled) || errors.Is(err, urlparser.ErrUnsupportedURL) {
		t.Fatalf("err = %v; want context.Canceled only", err)
	}
}

func TestExpandDoesNotChangeTheCallersClient(t *testing.T) {
	client, _ := newClient(t, map[string]reply{
		"link.deezer.com/s/a": redirect("https://www.deezer.com/track/1"),
	})
	if _, err := Expand(t.Context(), client, "https://link.deezer.com/s/a"); err != nil {
		t.Fatal(err)
	}
	if client.CheckRedirect != nil {
		t.Fatal("Expand replaced CheckRedirect on the caller's client")
	}
}

func TestExpandReadsAtMostOneMebibyteOfALandingPage(t *testing.T) {
	link := `<a href="https://open.spotify.com/track/7xtG2Kac0KPcd1ThPEGbZw">x</a>`
	padding := strings.Repeat("a", maxPageBytes)

	client, _ := newClient(t, map[string]reply{
		"spotify.app.link/late":  page(padding + link),
		"spotify.app.link/early": page(link + padding),
	})
	_, err := Expand(t.Context(), client, "https://spotify.app.link/late")
	wantUnsupported(t, err, msgUnresolved)

	got, err := Expand(t.Context(), client, "https://spotify.app.link/early")
	if err != nil || got != "https://open.spotify.com/track/7xtG2Kac0KPcd1ThPEGbZw" {
		t.Fatalf("early link: %q, %v", got, err)
	}
}

func TestServiceInPageMatchesEachService(t *testing.T) {
	cases := map[string]string{
		`href="https://open.spotify.com/intl-de/track/7xtG2Kac0KPcd1ThPEGbZw?si=x"`:                        "https://open.spotify.com/intl-de/track/7xtG2Kac0KPcd1ThPEGbZw",
		`href="https://open.spotify.com/album/1A2b3C"`:                                                     "https://open.spotify.com/album/1A2b3C",
		`href="https://www.deezer.com/en/track/3135556?x=1"`:                                               "https://www.deezer.com/en/track/3135556",
		`href="https://deezer.com/artist/27"`:                                                              "https://deezer.com/artist/27",
		`href="https://listen.tidal.com/browse/track/12345"`:                                               "https://listen.tidal.com/browse/track/12345",
		`href="https://tidal.com/album/12345/u"`:                                                           "https://tidal.com/album/12345",
		`href="https://music.apple.com/de/song/some-title/12345?i=1" rel`:                                  "https://music.apple.com/de/song/some-title/12345?i=1",
		`href='https://geo.music.apple.com/us/album/x/1'`:                                                  "https://geo.music.apple.com/us/album/x/1",
		`href="https://music.youtube.com/watch?v=dQw4w9WgXcQ&list=x"`:                                      "https://music.youtube.com/watch?v=dQw4w9WgXcQ",
		`<a href="https://open.spotify.com/track/AAA">a</a><a href="https://www.deezer.com/track/1">b</a>`: "https://open.spotify.com/track/AAA",
	}
	for in, want := range cases {
		if got := serviceInPage.FindString(in); got != want {
			t.Errorf("FindString(%q) = %q; want %q", in, got, want)
		}
	}
	for _, in := range []string{
		`http://open.spotify.com/track/AAA`,
		`https://open.spotify.com/playlist/AAA`,
		`https://evil.example/https://open.spotify.com.evil.example/x`,
		`https://music.youtube.com/watch?v=short`,
		`https://www.deezer.com/track/abc`,
	} {
		if got := serviceInPage.FindString(in); got != "" {
			t.Errorf("FindString(%q) = %q; want no match", in, got)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
