package urlparser

import (
	"errors"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

func TestParseValid(t *testing.T) {
	cases := []struct {
		url, service, kind, id string
	}{
		{"https://open.spotify.com/track/6habFhsOp2NvshLv26DqMb", "spotify", "track", "6habFhsOp2NvshLv26DqMb"},
		{"https://open.spotify.com/album/2dIGnmEIy1WZIcZCFSj6i8", "spotify", "album", "2dIGnmEIy1WZIcZCFSj6i8"},
		{"https://open.spotify.com/artist/0du5cEVh5yTK9QJze8zA0C", "spotify", "artist", "0du5cEVh5yTK9QJze8zA0C"},
		{"https://open.spotify.com/track/6habFhsOp2NvshLv26DqMb?si=abc", "spotify", "track", "6habFhsOp2NvshLv26DqMb"},
		{"spotify:track:6habFhsOp2NvshLv26DqMb", "spotify", "track", "6habFhsOp2NvshLv26DqMb"},
		{"https://open.spotify.com/intl-de/track/6habFhsOp2NvshLv26DqMb?si=abc", "spotify", "track", "6habFhsOp2NvshLv26DqMb"},
		{"https://open.spotify.com/intl-pt/album/2dIGnmEIy1WZIcZCFSj6i8", "spotify", "album", "2dIGnmEIy1WZIcZCFSj6i8"},
		{"https://OPEN.SPOTIFY.COM/track/6habFhsOp2NvshLv26DqMb", "spotify", "track", "6habFhsOp2NvshLv26DqMb"},

		{"https://www.deezer.com/track/3135556", "deezer", "track", "3135556"},
		{"https://www.deezer.com/album/302127", "deezer", "album", "302127"},
		{"https://www.deezer.com/artist/27", "deezer", "artist", "27"},
		{"https://deezer.com/en/track/3135556", "deezer", "track", "3135556"},

		{"https://tidal.com/browse/track/77640617", "tidal", "track", "77640617"},
		{"https://tidal.com/track/77640617", "tidal", "track", "77640617"},
		{"https://tidal.com/album/77640616", "tidal", "album", "77640616"},
		{"https://tidal.com/artist/3527", "tidal", "artist", "3527"},
		{"https://tidal.com/track/513174201/u", "tidal", "track", "513174201"},
		{"https://tidal.com/browse/album/77640616/u", "tidal", "album", "77640616"},

		{"https://music.youtube.com/watch?v=dQw4w9WgXcQ", "youtube_music", "track", "dQw4w9WgXcQ"},
		{"https://music.youtube.com/watch?v=dQw4w9WgXcQ&si=AbC", "youtube_music", "track", "dQw4w9WgXcQ"},
		{"https://music.youtube.com/playlist?list=OLAK5uy_kkmbD9ZRiBSpYRrrFiEW8u17rPWLKecJk", "youtube_music", "album", "OLAK5uy_kkmbD9ZRiBSpYRrrFiEW8u17rPWLKecJk"},
		{"https://music.youtube.com/browse/MPREb_K0OB6WlC9bF", "youtube_music", "album", "MPREb_K0OB6WlC9bF"},
		{"https://music.youtube.com/channel/UC0FvDIzS3wnvBJN1DyGZv6g", "youtube_music", "artist", "UC0FvDIzS3wnvBJN1DyGZv6g"},
		{"https://music.youtube.com/watch/?v=dQw4w9WgXcQ", "youtube_music", "track", "dQw4w9WgXcQ"},
		{"https://music.youtube.com/playlist/?list=OLAK5uy_kkmbD9ZRiBSpYRrrFiEW8u17rPWLKecJk", "youtube_music", "album", "OLAK5uy_kkmbD9ZRiBSpYRrrFiEW8u17rPWLKecJk"},
		{"https://www.youtube.com/watch?v=dQw4w9WgXcQ", "youtube_music", "track", "dQw4w9WgXcQ"},
		{"https://youtube.com/watch?v=dQw4w9WgXcQ&t=42s", "youtube_music", "track", "dQw4w9WgXcQ"},
		{"https://m.youtube.com/watch?v=dQw4w9WgXcQ", "youtube_music", "track", "dQw4w9WgXcQ"},
		{"https://youtu.be/dQw4w9WgXcQ", "youtube_music", "track", "dQw4w9WgXcQ"},
		{"https://youtu.be/dQw4w9WgXcQ?si=AbC", "youtube_music", "track", "dQw4w9WgXcQ"},

		{"https://music.apple.com/de/song/nightcall/719245988", "apple_music", "track", "719245988"},
		{"https://music.apple.com/us/song/719245988", "apple_music", "track", "719245988"},
		{"https://music.apple.com/song/nightcall/719245988", "apple_music", "track", "719245988"},
		{"https://music.apple.com/de/album/outrun/719245563?i=719245988", "apple_music", "track", "719245988"},
		{"https://music.apple.com/de/album/outrun/719245563", "apple_music", "album", "719245563"},
		{"https://music.apple.com/de/album/719245563/", "apple_music", "album", "719245563"},
		{"https://music.apple.com/de/artist/kavinsky/358714030", "apple_music", "artist", "358714030"},
		{"https://geo.music.apple.com/de/album/outrun/719245563", "apple_music", "album", "719245563"},
		{"https://itunes.apple.com/de/album/outrun/id719245563", "apple_music", "album", "719245563"},
		{"https://itunes.apple.com/de/artist/kavinsky/id358714030", "apple_music", "artist", "358714030"},
		{"https://music.apple.com/de/album/caf%C3%A9-society/719245563", "apple_music", "album", "719245563"},

		{"https://artistname.bandcamp.com/track/my-song", "bandcamp", "track", "artistname/track/my-song"},
		{"https://artistname.bandcamp.com/album/my-lp", "bandcamp", "album", "artistname/album/my-lp"},
		{"https://artistname.bandcamp.com/", "bandcamp", "artist", "artistname"},
		{"https://artistname.bandcamp.com", "bandcamp", "artist", "artistname"},
		{"https://artistname.bandcamp.com/music", "bandcamp", "artist", "artistname"},

		{"https://soundcloud.com/daftpunk/around-the-world", "soundcloud", "track", "daftpunk/around-the-world"},
		{"https://soundcloud.com/daftpunk/sets/homework", "soundcloud", "album", "daftpunk/sets/homework"},
		{"https://soundcloud.com/daftpunk", "soundcloud", "artist", "daftpunk"},
		{"https://m.soundcloud.com/daftpunk/", "soundcloud", "artist", "daftpunk"},

		{"https://open.qobuz.com/track/123456", "qobuz", "track", "123456"},
		{"https://play.qobuz.com/album/abc123", "qobuz", "album", "abc123"},
		{"https://www.qobuz.com/de-de/interpreter/daft-punk/777", "qobuz", "artist", "777"},
		{"https://www.qobuz.com/de-de/album/homework-daft-punk/0724384260958", "qobuz", "album", "0724384260958"},
	}
	for _, c := range cases {
		t.Run(c.url, func(t *testing.T) {
			got, err := Parse(c.url)
			if err != nil {
				t.Fatalf("Parse(%q) error: %v", c.url, err)
			}
			if got.Service != c.service || got.Type != models.ContentType(c.kind) || got.ID != c.id {
				t.Fatalf("Parse(%q) = %+v, want {%s %s %s}", c.url, got, c.service, c.kind, c.id)
			}
		})
	}
}

func TestParseErrorMessagesMatchPython(t *testing.T) {
	cases := map[string]string{
		"":                                "empty URL",
		"spotify:track:":                  "invalid spotify URI",
		"http://[invalid":                 "invalid URL",
		"ftp://tidal.com/track/1":         "unsupported scheme: ftp",
		"https://Example.com/track/1":     "no matching service for host: example.com",
		"https://open.spotify.com/foo/42": "no matching service for host: open.spotify.com",
	}
	for raw, want := range cases {
		_, err := Parse(raw)
		ue, ok := errors.AsType[*UnsupportedError](err)
		if !ok || ue.Msg != want {
			t.Errorf("Parse(%q) error = %#v; want UnsupportedError %q", raw, err, want)
		}
		if !errors.Is(err, ErrUnsupportedURL) {
			t.Errorf("Parse(%q) error does not match ErrUnsupportedURL", raw)
		}
	}
}

func TestParseInvalid(t *testing.T) {
	cases := []string{
		"",
		"not-a-url",
		"https://example.com/foo",
		"https://open.spotify.com/show/abc",
		"https://open.spotify.com/intl-de/show/abc",
		"https://open.spotify.com/foo/track/6habFhsOp2NvshLv26DqMb",
		"https://www.deezer.com/podcast/123",
		"ftp://tidal.com/track/1",
		"spotify:track:",
		"spotify:track:abc def",
		"spotify:track:has/slash",
		"spotify:episode:6habFhsOp2NvshLv26DqMb",
		"http://[invalid",
		"https://music.youtube.com/playlist?list=PLabc12345",
		"https://music.youtube.com/watch",
		"https://music.youtube.com/watch?v=tooshort",
		"https://www.youtube.com/shorts/dQw4w9WgXcQ",
		"https://youtu.be/tooshort",
		"https://youtu.be/dQw4w9WgXcQ/extra",
		"https://music.youtube.com/browse/PLsome_normal_playlist",
		"https://music.youtube.com/channel/XCsomethingNotUC",
		"https://music.apple.com/de/playlist/pl.u-abc123",
		"https://music.apple.com/de/song/nightcall/notanumber",
		"https://music.apple.com/de/music-video/foo/123",
		"https://music.apple.com/de/album/outrun",
		"https://soundcloud.com/discover",
		"https://soundcloud.com/Discover/foo",
		"https://soundcloud.com/daftpunk/sets",
		"https://soundcloud.com/daftpunk/a/b",
		"https://soundcloud.com/daft%20punk",
		"https://www.bandcamp.com/",
		"https://daily.bandcamp.com/features/foo",
		"https://artistname.bandcamp.com/merch",
		"https://open.qobuz.com/playlist/123",
		"https://open.spot\u0130fy.com/track/6habFhsOp2NvshLv26DqMb",
		"https://mus\u0130c.youtube.com/watch?v=dQw4w9WgXcQ",
	}
	for _, raw := range cases {
		t.Run(raw, func(t *testing.T) {
			got, err := Parse(raw)
			if !errors.Is(err, ErrUnsupportedURL) {
				t.Fatalf("Parse(%q) = %+v, %v; want ErrUnsupportedURL", raw, got, err)
			}
		})
	}
}

func TestParseIdentifier(t *testing.T) {
	cases := []struct {
		raw   string
		kind  models.MatchType
		value string
	}{
		{"USRC17607839", models.MatchISRC, "USRC17607839"},
		{"us-rc1-76-07839", models.MatchISRC, "USRC17607839"},
		{"isrc:GBAYE0601498", models.MatchISRC, "GBAYE0601498"},
		{"ISRC:gbaye0601498", models.MatchISRC, "GBAYE0601498"},
		{"  USRC17607839  ", models.MatchISRC, "USRC17607839"},
		{"0060254728859", models.MatchUPC, "0060254728859"},
		{"upc:190295289263", models.MatchUPC, "190295289263"},
		{"EAN:1902952892630", models.MatchUPC, "1902952892630"},
	}
	for _, c := range cases {
		kind, value, ok := ParseIdentifier(c.raw)
		if !ok || kind != c.kind || value != c.value {
			t.Errorf("ParseIdentifier(%q) = %q, %q, %v; want %q, %q", c.raw, kind, value, ok, c.kind, c.value)
		}
	}

	for _, raw := range []string{
		"",
		"https://open.spotify.com/track/abc",
		"hello world",
		"12345678901",
		"12345678901234",
		"USRC1760783",
	} {
		if kind, value, ok := ParseIdentifier(raw); ok {
			t.Errorf("ParseIdentifier(%q) = %q, %q; want no match", raw, kind, value)
		}
	}
}
