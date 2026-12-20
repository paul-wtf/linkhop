package app

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/config"
)

func allCredentials(t *testing.T) config.Settings {
	t.Helper()
	s, err := config.LoadFrom([]string{
		"LINKHOP_SPOTIFY_CLIENT_ID=sid",
		"LINKHOP_SPOTIFY_CLIENT_SECRET=ssecret",
		"LINKHOP_TIDAL_CLIENT_ID=tid",
		"LINKHOP_TIDAL_CLIENT_SECRET=tsecret",
		"LINKHOP_QOBUZ_APP_ID=qid",
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func warnings(t *testing.T, buf *bytes.Buffer) []string {
	t.Helper()
	var skipped []string
	dec := json.NewDecoder(buf)
	for dec.More() {
		var rec struct {
			Level   string `json:"level"`
			Service string `json:"service"`
		}
		if err := dec.Decode(&rec); err != nil {
			t.Fatal(err)
		}
		if rec.Level == "WARN" {
			skipped = append(skipped, rec.Service)
		}
	}
	return skipped
}

func TestBuildRegistryOrderAndSkips(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*config.Settings)
		want    []string
		skipped []string
	}{
		{
			name:   "all credentials",
			mutate: func(*config.Settings) {},
			want:   []string{"spotify", "deezer", "tidal", "youtube_music", "apple_music", "bandcamp", "soundcloud", "qobuz"},
		},
		{
			name:    "missing spotify secret",
			mutate:  func(s *config.Settings) { s.SpotifyClientSecret = "" },
			want:    []string{"deezer", "tidal", "youtube_music", "apple_music", "bandcamp", "soundcloud", "qobuz"},
			skipped: []string{"spotify"},
		},
		{
			name:    "missing tidal id",
			mutate:  func(s *config.Settings) { s.TidalClientID = "" },
			want:    []string{"spotify", "deezer", "youtube_music", "apple_music", "bandcamp", "soundcloud", "qobuz"},
			skipped: []string{"tidal"},
		},
		{
			name:    "missing qobuz app id",
			mutate:  func(s *config.Settings) { s.QobuzAppID = "" },
			want:    []string{"spotify", "deezer", "tidal", "youtube_music", "apple_music", "bandcamp", "soundcloud"},
			skipped: []string{"qobuz"},
		},
		{
			name:   "deezer disabled",
			mutate: func(s *config.Settings) { s.EnableDeezer = false },
			want:   []string{"spotify", "tidal", "youtube_music", "apple_music", "bandcamp", "soundcloud", "qobuz"},
		},
		{
			name: "disabled without credentials is no warning",
			mutate: func(s *config.Settings) {
				s.EnableSpotify, s.SpotifyClientID, s.SpotifyClientSecret = false, "", ""
				s.EnableQobuz, s.QobuzAppID = false, ""
			},
			want: []string{"deezer", "tidal", "youtube_music", "apple_music", "bandcamp", "soundcloud"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := allCredentials(t)
			tc.mutate(&s)
			var buf bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&buf, nil))

			reg := BuildRegistry(s, &http.Client{}, logger)

			if got := reg.IDs(); !slices.Equal(got, tc.want) {
				t.Errorf("IDs() = %v, want %v", got, tc.want)
			}
			if got := warnings(t, &buf); !slices.Equal(got, tc.skipped) {
				t.Errorf("warned for %v, want %v", got, tc.skipped)
			}
		})
	}
}
