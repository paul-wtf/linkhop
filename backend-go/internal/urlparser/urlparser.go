package urlparser

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

var ErrUnsupportedURL = errors.New("unsupported URL")

type UnsupportedError struct {
	Msg string
}

func (e *UnsupportedError) Error() string {
	return ErrUnsupportedURL.Error() + ": " + e.Msg
}

func (e *UnsupportedError) Is(target error) bool {
	return target == ErrUnsupportedURL
}

// ASCIIHostname refuses non-ASCII hosts: ToLower folds U+0130 and U+212A to "i" and "k", but net/http dials the IDNA name instead.
func ASCIIHostname(u *url.URL) (string, bool) {
	host := u.Hostname()
	for i := range len(host) {
		if host[i] >= 0x80 {
			return "", false
		}
	}
	return strings.ToLower(host), true
}

func Unsupported(format string, args ...any) error {
	return &UnsupportedError{Msg: fmt.Sprintf(format, args...)}
}

var (
	spotifyID   = regexp.MustCompile(`^[A-Za-z0-9]+$`)
	spotifyPath = regexp.MustCompile(`^(?:/intl-[A-Za-z-]+)?/(track|album|artist)/([A-Za-z0-9]+)/?$`)
	deezerPath  = regexp.MustCompile(`^(?:/[a-z]{2})?/(track|album|artist)/(\d+)/?$`)
	// Tidal share links append suffixes such as /u after the ID.
	tidalPath = regexp.MustCompile(`^(?:/browse)?/(track|album|artist)/(\d+)(?:/.*)?$`)

	ytmVideoID       = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	ytmAlbumPlaylist = regexp.MustCompile(`^OLAK5uy_[A-Za-z0-9_-]+$`)
	ytmChannelPath   = regexp.MustCompile(`^/channel/(UC[A-Za-z0-9_-]+)/?$`)
	ytmBrowsePath    = regexp.MustCompile(`^/browse/(MPREb_[A-Za-z0-9_-]+)/?$`)

	applePath = regexp.MustCompile(`^(?:/[a-z]{2})?/(song|album|artist)/(?:[^/]+/)?(?:id)?(\d+)/?$`)
	digits    = regexp.MustCompile(`^\d+$`)

	bandcampHost     = regexp.MustCompile(`^([a-z0-9-]+)\.bandcamp\.com$`)
	bandcampItemPath = regexp.MustCompile(`^/(track|album)/([A-Za-z0-9_-]+)/?$`)

	soundcloudSegment = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

	qobuzOpenPath = regexp.MustCompile(`^/(track|album|artist)/([A-Za-z0-9]+)/?$`)
	qobuzWebPath  = regexp.MustCompile(`^(?:/[a-z]{2}-[a-z]{2})?/(album|track|interpreter)/(?:[^/]+/)?([A-Za-z0-9]+)/?$`)

	isrcPattern = regexp.MustCompile(`(?i)^(?:isrc:)?([A-Z]{2}[A-Z0-9]{3}\d{7})$`)
	upcPattern  = regexp.MustCompile(`(?i)^(?:upc:|ean:)?(\d{12,13})$`)
)

var soundcloudReserved = map[string]bool{
	"discover": true, "stream": true, "search": true, "charts": true, "you": true,
	"upload": true, "pro": true, "go": true, "stations": true, "pages": true,
	"terms-of-use": true, "imprint": true, "signin": true, "signup": true,
}

var bandcampReserved = map[string]bool{"www": true, "daily": true, "f4": true}

func ParseIdentifier(raw string) (models.MatchType, string, bool) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" || strings.Contains(cleaned, "://") || strings.Contains(cleaned, " ") {
		return "", "", false
	}
	compact := strings.ReplaceAll(cleaned, "-", "")
	if m := isrcPattern.FindStringSubmatch(compact); m != nil {
		return models.MatchISRC, strings.ToUpper(m[1]), true
	}
	if m := upcPattern.FindStringSubmatch(compact); m != nil {
		return models.MatchUPC, m[1], true
	}
	return "", "", false
}

func Parse(raw string) (adapters.ParsedURL, error) {
	if raw == "" {
		return adapters.ParsedURL{}, Unsupported("empty URL")
	}

	if strings.HasPrefix(raw, "spotify:") {
		parts := strings.Split(raw, ":")
		if len(parts) == 3 && isContentType(parts[1]) && spotifyID.MatchString(parts[2]) {
			return parsed("spotify", parts[1], parts[2]), nil
		}
		return adapters.ParsedURL{}, Unsupported("invalid spotify URI")
	}

	u, err := url.Parse(raw)
	if err != nil {
		return adapters.ParsedURL{}, Unsupported("invalid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return adapters.ParsedURL{}, Unsupported("unsupported scheme: %s", u.Scheme)
	}

	host, ok := ASCIIHostname(u)
	if !ok {
		return adapters.ParsedURL{}, Unsupported("no matching service for host: %s", u.Hostname())
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}

	if p, ok := parseHost(host, path, u.Query()); ok {
		return p, nil
	}
	return adapters.ParsedURL{}, Unsupported("no matching service for host: %s", host)
}

func parseHost(host, path string, query url.Values) (adapters.ParsedURL, bool) {
	switch host {
	case "open.spotify.com", "spotify.com":
		return matchPath(spotifyPath, path, "spotify")

	case "www.deezer.com", "deezer.com":
		return matchPath(deezerPath, path, "deezer")

	case "tidal.com", "www.tidal.com", "listen.tidal.com":
		return matchPath(tidalPath, path, "tidal")

	case "music.youtube.com":
		switch strings.TrimRight(path, "/") {
		case "/watch":
			if v := query.Get("v"); ytmVideoID.MatchString(v) {
				return parsed("youtube_music", "track", v), true
			}
		case "/playlist":
			if list := query.Get("list"); ytmAlbumPlaylist.MatchString(list) {
				return parsed("youtube_music", "album", list), true
			}
		default:
			if m := ytmChannelPath.FindStringSubmatch(path); m != nil {
				return parsed("youtube_music", "artist", m[1]), true
			}
			if m := ytmBrowsePath.FindStringSubmatch(path); m != nil {
				return parsed("youtube_music", "album", m[1]), true
			}
		}

	case "www.youtube.com", "youtube.com", "m.youtube.com":
		if strings.TrimRight(path, "/") == "/watch" {
			if v := query.Get("v"); ytmVideoID.MatchString(v) {
				return parsed("youtube_music", "track", v), true
			}
		}

	case "youtu.be":
		if v := strings.Trim(path, "/"); ytmVideoID.MatchString(v) {
			return parsed("youtube_music", "track", v), true
		}

	case "music.apple.com", "geo.music.apple.com", "itunes.apple.com":
		return parseApple(path, query)

	case "soundcloud.com", "www.soundcloud.com", "m.soundcloud.com":
		return parseSoundCloud(path)

	case "open.qobuz.com", "play.qobuz.com":
		return matchPath(qobuzOpenPath, path, "qobuz")

	case "www.qobuz.com", "qobuz.com":
		if m := qobuzWebPath.FindStringSubmatch(path); m != nil {
			kind := m[1]
			if kind == "interpreter" {
				kind = "artist"
			}
			return parsed("qobuz", kind, m[2]), true
		}

	default:
		return parseBandcamp(host, path)
	}
	return adapters.ParsedURL{}, false
}

func parseApple(path string, query url.Values) (adapters.ParsedURL, bool) {
	m := applePath.FindStringSubmatch(path)
	if m == nil {
		return adapters.ParsedURL{}, false
	}
	switch m[1] {
	case "song":
		return parsed("apple_music", "track", m[2]), true
	case "album":
		// ?i=<trackId> on an album URL points at a single track.
		if i := query.Get("i"); digits.MatchString(i) {
			return parsed("apple_music", "track", i), true
		}
		return parsed("apple_music", "album", m[2]), true
	}
	return parsed("apple_music", "artist", m[2]), true
}

func parseSoundCloud(path string) (adapters.ParsedURL, bool) {
	var segs []string
	for s := range strings.SplitSeq(path, "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}
	if len(segs) == 0 || soundcloudReserved[strings.ToLower(segs[0])] {
		return adapters.ParsedURL{}, false
	}
	for _, s := range segs {
		if !soundcloudSegment.MatchString(s) {
			return adapters.ParsedURL{}, false
		}
	}
	switch {
	case len(segs) == 1:
		return parsed("soundcloud", "artist", segs[0]), true
	case len(segs) == 2 && segs[1] != "sets":
		return parsed("soundcloud", "track", segs[0]+"/"+segs[1]), true
	case len(segs) == 3 && segs[1] == "sets":
		return parsed("soundcloud", "album", segs[0]+"/sets/"+segs[2]), true
	}
	return adapters.ParsedURL{}, false
}

func parseBandcamp(host, path string) (adapters.ParsedURL, bool) {
	hm := bandcampHost.FindStringSubmatch(host)
	if hm == nil || bandcampReserved[hm[1]] {
		return adapters.ParsedURL{}, false
	}
	sub := hm[1]
	if path == "/" || strings.TrimRight(path, "/") == "/music" {
		return parsed("bandcamp", "artist", sub), true
	}
	if m := bandcampItemPath.FindStringSubmatch(path); m != nil {
		return parsed("bandcamp", m[1], sub+"/"+m[1]+"/"+m[2]), true
	}
	return adapters.ParsedURL{}, false
}

func matchPath(re *regexp.Regexp, path, service string) (adapters.ParsedURL, bool) {
	m := re.FindStringSubmatch(path)
	if m == nil {
		return adapters.ParsedURL{}, false
	}
	return parsed(service, m[1], m[2]), true
}

func parsed(service, kind, id string) adapters.ParsedURL {
	return adapters.ParsedURL{Service: service, Type: models.ContentType(kind), ID: id}
}

func isContentType(s string) bool {
	switch models.ContentType(s) {
	case models.ContentTypeTrack, models.ContentTypeAlbum, models.ContentTypeArtist:
		return true
	}
	return false
}
