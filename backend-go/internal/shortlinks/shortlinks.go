package shortlinks

import (
	"context"
	"io"
	"maps"
	"net/http"
	"net/url"
	"regexp"

	"github.com/paul-wtf/linkhop/backend-go/internal/urlparser"
)

const (
	maxHops      = 5
	maxPageBytes = 1 << 20
)

func hosts(names ...string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, name := range names {
		set[name] = true
	}
	return set
}

var (
	spotifyHops    = hosts("spotify.link", "spotify.app.link", "open.spotify.com", "spotify.com")
	deezerHops     = hosts("link.deezer.com", "dzr.page.link", "www.deezer.com", "deezer.com")
	appleHops      = hosts("apple.co", "music.apple.com", "geo.music.apple.com", "itunes.apple.com")
	soundcloudHops = hosts("on.soundcloud.com", "soundcloud.com", "www.soundcloud.com", "m.soundcloud.com")
	aggregatorHops = hosts("song.link", "album.link", "artist.link", "odesli.co")
	allServiceHops = unite(
		spotifyHops, deezerHops, appleHops, soundcloudHops, aggregatorHops,
		hosts(
			"tidal.com", "www.tidal.com", "listen.tidal.com",
			"music.youtube.com", "www.youtube.com", "youtube.com", "m.youtube.com", "youtu.be",
			"open.qobuz.com", "play.qobuz.com",
		),
	)
)

// A redirect may only lead to hosts of the shortener's own service, so a short
// link cannot steer the backend toward unrelated hosts.
var allowedHops = buildAllowedHops()

func unite(sets ...map[string]bool) map[string]bool {
	union := map[string]bool{}
	for _, set := range sets {
		maps.Copy(union, set)
	}
	return union
}

func buildAllowedHops() map[string]map[string]bool {
	allowed := map[string]map[string]bool{
		"spotify.link":      spotifyHops,
		"spotify.app.link":  spotifyHops,
		"link.deezer.com":   deezerHops,
		"dzr.page.link":     deezerHops,
		"apple.co":          appleHops,
		"on.soundcloud.com": soundcloudHops,
	}
	for host := range aggregatorHops {
		allowed[host] = allServiceHops
	}
	return allowed
}

// Landing pages (spotify.app.link, song.link, odesli.co, dzr.page.link) answer
// 200 with HTML embedding the canonical streaming URL instead of redirecting.
var serviceInPage = regexp.MustCompile(
	`https://(?:` +
		`open\.spotify\.com/(?:intl-[A-Za-z-]+/)?(?:track|album|artist)/[A-Za-z0-9]+` +
		`|(?:www\.)?deezer\.com/(?:[a-z]{2}/)?(?:track|album|artist)/\d+` +
		`|(?:(?:www|listen)\.)?tidal\.com/(?:browse/)?(?:track|album|artist)/\d+` +
		`|(?:geo\.)?music\.apple\.com/[a-z]{2}/(?:song|album|artist)/[^\s\p{Z}"'<>]+` +
		`|music\.youtube\.com/watch\?v=[A-Za-z0-9_-]{11}` +
		`)`)

func IsShortLink(raw string) bool {
	_, _, ok := shortener(raw)
	return ok
}

func shortener(raw string) (*url.URL, map[string]bool, bool) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, nil, false
	}
	host, ok := urlparser.ASCIIHostname(u)
	if !ok {
		return nil, nil, false
	}
	allowed, ok := allowedHops[host]
	return u, allowed, ok
}

func reachable(u *url.URL) bool {
	return u.Scheme == "https" && (u.Port() == "" || u.Port() == "443")
}

func Expand(ctx context.Context, client *http.Client, raw string) (string, error) {
	noFollow := *client
	noFollow.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	current := raw
	for range maxHops {
		u, allowed, ok := shortener(current)
		if !ok {
			return current, nil
		}
		next, landed, err := hop(ctx, &noFollow, u, allowed)
		if err != nil {
			return "", err
		}
		if landed != "" {
			return landed, nil
		}
		current = next
	}
	return "", refuse("short link redirects too often")
}

func hop(ctx context.Context, client *http.Client, current *url.URL, allowed map[string]bool) (next, landed string, err error) {
	if !reachable(current) {
		return "", "", refuse("short link leads to an unsupported address")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, current.String(), nil)
	if err != nil {
		return "", "", refuse("short link could not be resolved")
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		return "", "", refuse("short link could not be resolved")
	}
	defer resp.Body.Close()

	if isRedirect(resp) {
		next, err = redirectTarget(current, resp.Header.Get("Location"), allowed)
		return next, "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", "", refuse("short link could not be resolved")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes))
	if err != nil {
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		return "", "", refuse("short link could not be resolved")
	}
	if match := serviceInPage.FindString(string(body)); match != "" {
		return "", match, nil
	}
	return "", "", refuse("short link could not be resolved")
}

func isRedirect(resp *http.Response) bool {
	switch resp.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return len(resp.Header.Values("Location")) > 0
	}
	return false
}

func redirectTarget(current *url.URL, location string, allowed map[string]bool) (string, error) {
	target, err := current.Parse(location)
	if err != nil || !reachable(target) {
		return "", refuse("short link leads to an unsupported address")
	}
	if host, ok := urlparser.ASCIIHostname(target); !ok || !allowed[host] {
		return "", refuse("short link leads to an unsupported address")
	}
	return target.String(), nil
}

func refuse(message string) error {
	return urlparser.Unsupported("%s", message)
}
