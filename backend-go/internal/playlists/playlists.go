package playlists

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/apperr"
	"github.com/paul-wtf/linkhop/backend-go/internal/urlparser"
)

var (
	spotifyID       = regexp.MustCompile(`^[A-Za-z0-9]+$`)
	spotifyPlaylist = regexp.MustCompile(`^(?:/intl-[A-Za-z-]+)?/playlist/([A-Za-z0-9]+)/?$`)
	deezerPlaylist  = regexp.MustCompile(`^(?:/[a-z]{2})?/playlist/(\d+)/?$`)
	tidalPlaylist   = regexp.MustCompile(`^(?:/browse)?/playlist/([0-9a-fA-F-]+)(?:/.*)?$`)
	ytPlaylistID    = regexp.MustCompile(`^[A-Za-z0-9_-]{2,}$`)
)

const albumPlaylistPrefix = "OLAK5uy_"

type Parsed struct {
	Service string
	ID      string
}

// Python's str.strip also removes U+001C to U+001F, which unicode.IsSpace does not count as space.
func isSpace(r rune) bool {
	return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f
}

func ParseURL(raw string) (Parsed, error) {
	raw = strings.TrimFunc(raw, isSpace)
	if raw == "" {
		return Parsed{}, urlparser.Unsupported("empty playlist URL")
	}
	if id, ok := strings.CutPrefix(raw, "spotify:playlist:"); ok {
		if spotifyID.MatchString(id) {
			return Parsed{"spotify", id}, nil
		}
		return Parsed{}, urlparser.Unsupported("invalid spotify playlist URI")
	}

	u, err := url.Parse(raw)
	if err != nil {
		return Parsed{}, urlparser.Unsupported("invalid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return Parsed{}, urlparser.Unsupported("unsupported scheme: %s", u.Scheme)
	}
	host, ok := urlparser.ASCIIHostname(u)
	if !ok {
		return Parsed{}, urlparser.Unsupported("not a supported public playlist URL: %s", u.Hostname())
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}

	switch host {
	case "open.spotify.com", "spotify.com":
		if m := spotifyPlaylist.FindStringSubmatch(path); m != nil {
			return Parsed{"spotify", m[1]}, nil
		}
	case "www.deezer.com", "deezer.com":
		if m := deezerPlaylist.FindStringSubmatch(path); m != nil {
			return Parsed{"deezer", m[1]}, nil
		}
	case "tidal.com", "www.tidal.com", "listen.tidal.com":
		if m := tidalPlaylist.FindStringSubmatch(path); m != nil {
			return Parsed{"tidal", m[1]}, nil
		}
	case "music.youtube.com", "www.youtube.com", "youtube.com", "m.youtube.com":
		if strings.TrimRight(path, "/") == "/playlist" {
			if id := firstNonEmpty(u.Query()["list"]); ytPlaylistID.MatchString(id) && !strings.HasPrefix(id, albumPlaylistPrefix) {
				return Parsed{"youtube_music", id}, nil
			}
		}
	}
	return Parsed{}, urlparser.Unsupported("not a supported public playlist URL: %s", host)
}

// Python's parse_qs drops blank values, so "?list=&list=PL1" names PL1.
func firstNonEmpty(values []string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// Fetch requires the service's adapter, even for Deezer, whose public API Python called without one.
func Fetch(ctx context.Context, reg *adapters.Registry, p Parsed, limit int) (*adapters.Playlist, error) {
	adapter, _ := reg.Get(p.Service)
	fetcher, ok := adapter.(adapters.PlaylistFetcher)
	if !ok {
		return nil, apperr.SourceNotFound("%s adapter is not configured", p.Service)
	}
	pl, err := fetcher.Playlist(ctx, p.ID, limit)
	if err != nil {
		return nil, err
	}
	if pl == nil {
		return nil, apperr.SourceNotFound("playlist not found: %s/%s", p.Service, p.ID)
	}
	return pl, nil
}
