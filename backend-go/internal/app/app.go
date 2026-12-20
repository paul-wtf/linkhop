package app

import (
	"log/slog"
	"net/http"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/adapters/applemusic"
	"github.com/paul-wtf/linkhop/backend-go/internal/adapters/bandcamp"
	"github.com/paul-wtf/linkhop/backend-go/internal/adapters/deezer"
	"github.com/paul-wtf/linkhop/backend-go/internal/adapters/qobuz"
	"github.com/paul-wtf/linkhop/backend-go/internal/adapters/soundcloud"
	"github.com/paul-wtf/linkhop/backend-go/internal/adapters/spotify"
	"github.com/paul-wtf/linkhop/backend-go/internal/adapters/tidal"
	"github.com/paul-wtf/linkhop/backend-go/internal/adapters/youtubemusic"
	"github.com/paul-wtf/linkhop/backend-go/internal/config"
)

func BuildRegistry(s config.Settings, client *http.Client, logger *slog.Logger) *adapters.Registry {
	var list []adapters.ServiceAdapter
	skip := func(service, missing string) {
		logger.Warn("adapter enabled but not configured, skipping", "service", service, "missing", missing)
	}

	if s.EnableSpotify {
		if s.SpotifyClientID != "" && s.SpotifyClientSecret != "" {
			list = append(list, spotify.New(client, s.SpotifyClientID, s.SpotifyClientSecret, logger))
		} else {
			skip("spotify", "LINKHOP_SPOTIFY_CLIENT_ID and LINKHOP_SPOTIFY_CLIENT_SECRET")
		}
	}
	if s.EnableDeezer {
		list = append(list, deezer.New(client, logger))
	}
	if s.EnableTidal {
		if s.TidalClientID != "" && s.TidalClientSecret != "" {
			list = append(list, tidal.New(client, s.TidalClientID, s.TidalClientSecret, s.TidalCountry))
		} else {
			skip("tidal", "LINKHOP_TIDAL_CLIENT_ID and LINKHOP_TIDAL_CLIENT_SECRET")
		}
	}
	if s.EnableYouTubeMusic {
		list = append(list, youtubemusic.New(client, logger))
	}
	if s.EnableAppleMusic {
		list = append(list, applemusic.New(client, s.AppleMusicStorefront, logger))
	}
	if s.EnableBandcamp {
		list = append(list, bandcamp.New(client, logger))
	}
	if s.EnableSoundCloud {
		list = append(list, soundcloud.New(client, s.SoundCloudClientID, logger))
	}
	if s.EnableQobuz {
		if s.QobuzAppID != "" {
			list = append(list, qobuz.New(client, s.QobuzAppID, logger))
		} else {
			skip("qobuz", "LINKHOP_QOBUZ_APP_ID")
		}
	}
	return adapters.NewRegistry(list...)
}
