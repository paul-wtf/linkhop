package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const prefix = "LINKHOP_"

type Settings struct {
	DatabaseURL string
	RedisURL    string

	RateAnonymousPerMinute int
	RateWithKeyPerMinute   int
	CacheTTL               time.Duration

	EnableSpotify      bool
	EnableDeezer       bool
	EnableTidal        bool
	EnableYouTubeMusic bool
	EnableAppleMusic   bool
	EnableBandcamp     bool
	EnableSoundCloud   bool
	EnableQobuz        bool

	SpotifyClientID      string
	SpotifyClientSecret  string
	TidalClientID        string
	TidalClientSecret    string
	TidalCountry         string
	SoundCloudClientID   string
	QobuzAppID           string
	AppleMusicStorefront string

	FrontendURL      string
	DiscordPublicKey string

	CORSAllowOrigins []string
	LogLevel         string

	ForwardedAllowIPs []string
	Addr              string
}

type lookup func(name string) (string, bool)

// Load cannot tell an empty variable from an unset one, so empty counts as unset.
func Load(getenv func(string) string) (Settings, error) {
	return load(func(name string) (string, bool) {
		v := getenv(name)
		return v, v != ""
	})
}

func LoadFrom(environ []string) (Settings, error) {
	vars := make(map[string]string, len(environ))
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok {
			vars[strings.ToLower(k)] = v
		}
	}
	return load(func(name string) (string, bool) {
		v, ok := vars[strings.ToLower(name)]
		return v, ok
	})
}

func (s Settings) PgxURL() string {
	scheme, rest, ok := strings.Cut(s.DatabaseURL, "://")
	if !ok {
		return s.DatabaseURL
	}
	base, _, _ := strings.Cut(scheme, "+")
	return base + "://" + rest
}

func LoadDotEnv(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		key, value, ok := parseDotEnvLine(sc.Text())
		if !ok {
			continue
		}
		if _, set := os.LookupEnv(key); set {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return err
		}
	}
	return sc.Err()
}

func parseDotEnvLine(line string) (key, value string, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}
	line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
	key, value, ok = strings.Cut(line, "=")
	if !ok {
		return "", "", false
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return "", "", false
	}
	return key, dotEnvValue(strings.TrimSpace(value)), true
}

func dotEnvValue(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') {
		if end := strings.IndexByte(v[1:], v[0]); end >= 0 {
			return v[1 : end+1]
		}
	}
	if i := strings.Index(v, " #"); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}

type loader struct {
	lookup lookup
	errs   []error
}

func load(lookup lookup) (Settings, error) {
	l := &loader{lookup: lookup}
	s := Settings{
		DatabaseURL: l.str("postgresql+asyncpg://linkhop:linkhop@localhost:5432/linkhop", "DATABASE_URL"),
		RedisURL:    l.str("redis://localhost:6379/0", "REDIS_URL"),

		RateAnonymousPerMinute: l.integer(20, "RATE_ANONYMOUS", "RATE_ANONYMOUS_PER_MINUTE"),
		RateWithKeyPerMinute:   l.integer(300, "RATE_WITH_KEY", "RATE_WITH_KEY_PER_MINUTE"),
		CacheTTL:               time.Duration(l.integer(604800, "CACHE_TTL", "CACHE_TTL_SECONDS")) * time.Second,

		EnableSpotify:      l.boolean(true, "ENABLE_SPOTIFY"),
		EnableDeezer:       l.boolean(true, "ENABLE_DEEZER"),
		EnableTidal:        l.boolean(true, "ENABLE_TIDAL"),
		EnableYouTubeMusic: l.boolean(true, "ENABLE_YOUTUBE_MUSIC"),
		EnableAppleMusic:   l.boolean(true, "ENABLE_APPLE_MUSIC"),
		EnableBandcamp:     l.boolean(true, "ENABLE_BANDCAMP"),
		EnableSoundCloud:   l.boolean(true, "ENABLE_SOUNDCLOUD"),
		EnableQobuz:        l.boolean(true, "ENABLE_QOBUZ"),

		SpotifyClientID:      l.str("", "SPOTIFY_CLIENT_ID"),
		SpotifyClientSecret:  l.str("", "SPOTIFY_CLIENT_SECRET"),
		TidalClientID:        l.str("", "TIDAL_CLIENT_ID"),
		TidalClientSecret:    l.str("", "TIDAL_CLIENT_SECRET"),
		TidalCountry:         l.str("DE", "TIDAL_COUNTRY"),
		SoundCloudClientID:   l.str("", "SOUNDCLOUD_CLIENT_ID"),
		QobuzAppID:           l.str("", "QOBUZ_APP_ID"),
		AppleMusicStorefront: l.str("de", "APPLE_MUSIC_STOREFRONT"),

		FrontendURL:      l.str("", "FRONTEND_URL"),
		DiscordPublicKey: l.str("", "DISCORD_PUBLIC_KEY"),

		CORSAllowOrigins: l.list([]string{"*"}, "CORS_ALLOW_ORIGINS"),
		LogLevel:         l.str("INFO", "LOG_LEVEL"),

		ForwardedAllowIPs: l.list([]string{"127.0.0.1"}, "FORWARDED_ALLOW_IPS"),
		Addr:              l.str(":8080", "ADDR"),
	}
	if err := errors.Join(l.errs...); err != nil {
		return Settings{}, err
	}
	return s, nil
}

func (l *loader) first(suffixes []string) (name, value string, ok bool) {
	for _, suffix := range suffixes {
		name = prefix + suffix
		if value, ok = l.lookup(name); ok {
			return name, value, true
		}
	}
	return "", "", false
}

func (l *loader) str(def string, suffixes ...string) string {
	if _, v, ok := l.first(suffixes); ok {
		return v
	}
	return def
}

func (l *loader) integer(def int, suffixes ...string) int {
	name, v, ok := l.first(suffixes)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		l.errs = append(l.errs, fmt.Errorf("%s: %q is not an integer", name, v))
		return def
	}
	return n
}

func (l *loader) boolean(def bool, suffixes ...string) bool {
	name, v, ok := l.first(suffixes)
	if !ok {
		return def
	}
	switch strings.ToLower(v) {
	case "1", "true", "t", "yes", "y", "on":
		return true
	case "0", "false", "f", "no", "n", "off":
		return false
	}
	l.errs = append(l.errs, fmt.Errorf("%s: %q is not a boolean", name, v))
	return def
}

func (l *loader) list(def []string, suffixes ...string) []string {
	_, v, ok := l.first(suffixes)
	if !ok {
		return def
	}
	items := []string{}
	for item := range strings.SplitSeq(v, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}
