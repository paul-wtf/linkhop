package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func mustLoadFrom(t *testing.T, environ ...string) Settings {
	t.Helper()
	s, err := LoadFrom(environ)
	if err != nil {
		t.Fatalf("LoadFrom(%v): %v", environ, err)
	}
	return s
}

func TestLoadDefaults(t *testing.T) {
	s := mustLoadFrom(t)

	if s.DatabaseURL != "postgresql+asyncpg://linkhop:linkhop@localhost:5432/linkhop" {
		t.Errorf("DatabaseURL = %q", s.DatabaseURL)
	}
	if s.RedisURL != "redis://localhost:6379/0" {
		t.Errorf("RedisURL = %q", s.RedisURL)
	}
	if s.RateAnonymousPerMinute != 20 {
		t.Errorf("RateAnonymousPerMinute = %d", s.RateAnonymousPerMinute)
	}
	if s.RateWithKeyPerMinute != 300 {
		t.Errorf("RateWithKeyPerMinute = %d", s.RateWithKeyPerMinute)
	}
	if s.CacheTTL != 604800*time.Second {
		t.Errorf("CacheTTL = %v", s.CacheTTL)
	}
	if s.TidalCountry != "DE" {
		t.Errorf("TidalCountry = %q", s.TidalCountry)
	}
	if s.AppleMusicStorefront != "de" {
		t.Errorf("AppleMusicStorefront = %q", s.AppleMusicStorefront)
	}
	if s.LogLevel != "INFO" {
		t.Errorf("LogLevel = %q", s.LogLevel)
	}
	if !reflect.DeepEqual(s.CORSAllowOrigins, []string{"*"}) {
		t.Errorf("CORSAllowOrigins = %q", s.CORSAllowOrigins)
	}
	if !reflect.DeepEqual(s.ForwardedAllowIPs, []string{"127.0.0.1"}) {
		t.Errorf("ForwardedAllowIPs = %q", s.ForwardedAllowIPs)
	}
	if s.Addr != ":8080" {
		t.Errorf("Addr = %q", s.Addr)
	}
	enabled := map[string]bool{
		"Spotify": s.EnableSpotify, "Deezer": s.EnableDeezer, "Tidal": s.EnableTidal,
		"YouTubeMusic": s.EnableYouTubeMusic, "AppleMusic": s.EnableAppleMusic,
		"Bandcamp": s.EnableBandcamp, "SoundCloud": s.EnableSoundCloud, "Qobuz": s.EnableQobuz,
	}
	for name, on := range enabled {
		if !on {
			t.Errorf("Enable%s = false, want true", name)
		}
	}
	for name, v := range map[string]string{
		"SpotifyClientID": s.SpotifyClientID, "SpotifyClientSecret": s.SpotifyClientSecret,
		"TidalClientID": s.TidalClientID, "TidalClientSecret": s.TidalClientSecret,
		"SoundCloudClientID": s.SoundCloudClientID, "QobuzAppID": s.QobuzAppID,
		"FrontendURL": s.FrontendURL, "DiscordPublicKey": s.DiscordPublicKey,
	} {
		if v != "" {
			t.Errorf("%s = %q, want empty", name, v)
		}
	}
}

func TestLoadReadsEveryField(t *testing.T) {
	s := mustLoadFrom(t,
		"LINKHOP_DATABASE_URL=postgresql://x",
		"LINKHOP_REDIS_URL=redis://r:1/2",
		"LINKHOP_ENABLE_SPOTIFY=false",
		"LINKHOP_ENABLE_DEEZER=false",
		"LINKHOP_ENABLE_TIDAL=false",
		"LINKHOP_ENABLE_YOUTUBE_MUSIC=false",
		"LINKHOP_ENABLE_APPLE_MUSIC=false",
		"LINKHOP_ENABLE_BANDCAMP=false",
		"LINKHOP_ENABLE_SOUNDCLOUD=false",
		"LINKHOP_ENABLE_QOBUZ=false",
		"LINKHOP_SPOTIFY_CLIENT_ID=sid",
		"LINKHOP_SPOTIFY_CLIENT_SECRET=ssecret",
		"LINKHOP_TIDAL_CLIENT_ID=tid",
		"LINKHOP_TIDAL_CLIENT_SECRET=tsecret",
		"LINKHOP_TIDAL_COUNTRY=SE",
		"LINKHOP_SOUNDCLOUD_CLIENT_ID=scid",
		"LINKHOP_QOBUZ_APP_ID=qid",
		"LINKHOP_APPLE_MUSIC_STOREFRONT=us",
		"LINKHOP_FRONTEND_URL=http://frontend",
		"LINKHOP_DISCORD_PUBLIC_KEY=abcd",
		"LINKHOP_LOG_LEVEL=DEBUG",
		"LINKHOP_FORWARDED_ALLOW_IPS=10.0.0.1, 10.0.0.2",
		"LINKHOP_ADDR=127.0.0.1:9000",
	)
	want := Settings{
		DatabaseURL: "postgresql://x", RedisURL: "redis://r:1/2",
		RateAnonymousPerMinute: 20, RateWithKeyPerMinute: 300, CacheTTL: 604800 * time.Second,
		SpotifyClientID: "sid", SpotifyClientSecret: "ssecret",
		TidalClientID: "tid", TidalClientSecret: "tsecret", TidalCountry: "SE",
		SoundCloudClientID: "scid", QobuzAppID: "qid", AppleMusicStorefront: "us",
		FrontendURL: "http://frontend", DiscordPublicKey: "abcd",
		CORSAllowOrigins:  []string{"*"},
		LogLevel:          "DEBUG",
		ForwardedAllowIPs: []string{"10.0.0.1", "10.0.0.2"},
		Addr:              "127.0.0.1:9000",
	}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("got  %+v\nwant %+v", s, want)
	}
}

func TestLoadAliases(t *testing.T) {
	cases := []struct {
		name    string
		environ []string
		check   func(Settings) bool
	}{
		{"rate anonymous short", []string{"LINKHOP_RATE_ANONYMOUS=5"}, func(s Settings) bool { return s.RateAnonymousPerMinute == 5 }},
		{"rate anonymous long", []string{"LINKHOP_RATE_ANONYMOUS_PER_MINUTE=7"}, func(s Settings) bool { return s.RateAnonymousPerMinute == 7 }},
		{"rate anonymous both, short wins", []string{"LINKHOP_RATE_ANONYMOUS_PER_MINUTE=7", "LINKHOP_RATE_ANONYMOUS=5"}, func(s Settings) bool { return s.RateAnonymousPerMinute == 5 }},
		{"rate with key short", []string{"LINKHOP_RATE_WITH_KEY=50"}, func(s Settings) bool { return s.RateWithKeyPerMinute == 50 }},
		{"rate with key long", []string{"LINKHOP_RATE_WITH_KEY_PER_MINUTE=70"}, func(s Settings) bool { return s.RateWithKeyPerMinute == 70 }},
		{"cache ttl short", []string{"LINKHOP_CACHE_TTL=60"}, func(s Settings) bool { return s.CacheTTL == time.Minute }},
		{"cache ttl long", []string{"LINKHOP_CACHE_TTL_SECONDS=120"}, func(s Settings) bool { return s.CacheTTL == 2*time.Minute }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if s := mustLoadFrom(t, c.environ...); !c.check(s) {
				t.Errorf("unexpected settings %+v", s)
			}
		})
	}
}

func TestLoadIgnoresUnprefixedAndUnknown(t *testing.T) {
	s := mustLoadFrom(t, "TIDAL_COUNTRY=SE", "LINKHOP_NOT_A_SETTING=1", "malformed")
	if s.TidalCountry != "DE" {
		t.Errorf("TidalCountry = %q, want default", s.TidalCountry)
	}
}

func TestLoadIsCaseInsensitive(t *testing.T) {
	s := mustLoadFrom(t, "linkhop_tidal_country=se", "Linkhop_Rate_Anonymous=3")
	if s.TidalCountry != "se" {
		t.Errorf("TidalCountry = %q, want se", s.TidalCountry)
	}
	if s.RateAnonymousPerMinute != 3 {
		t.Errorf("RateAnonymousPerMinute = %d, want 3", s.RateAnonymousPerMinute)
	}
}

func TestLoadFirstDuplicateWins(t *testing.T) {
	s := mustLoadFrom(t, "LINKHOP_TIDAL_COUNTRY=SE", "linkhop_tidal_country=FR")
	if s.TidalCountry != "SE" {
		t.Errorf("TidalCountry = %q, want SE", s.TidalCountry)
	}
}

func TestDotEnvLowercaseDoesNotBeatRealEnvironment(t *testing.T) {
	t.Setenv("LINKHOP_TIDAL_COUNTRY", "SE")
	t.Setenv("linkhop_tidal_country", "")
	os.Unsetenv("linkhop_tidal_country")

	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("linkhop_tidal_country=FR\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := LoadDotEnv(path); err != nil {
		t.Fatal(err)
	}
	s := mustLoadFrom(t, os.Environ()...)
	if s.TidalCountry != "SE" {
		t.Errorf("TidalCountry = %q, want SE from the real environment", s.TidalCountry)
	}
}

func TestLoadSetButEmpty(t *testing.T) {
	s := mustLoadFrom(t, "LINKHOP_TIDAL_COUNTRY=", "LINKHOP_CORS_ALLOW_ORIGINS=")
	if s.TidalCountry != "" {
		t.Errorf("TidalCountry = %q, want empty", s.TidalCountry)
	}
	if len(s.CORSAllowOrigins) != 0 {
		t.Errorf("CORSAllowOrigins = %q, want none", s.CORSAllowOrigins)
	}
	_, err := LoadFrom([]string{"LINKHOP_ENABLE_QOBUZ="})
	if err == nil || !strings.Contains(err.Error(), "LINKHOP_ENABLE_QOBUZ") {
		t.Errorf("err = %v, want one naming LINKHOP_ENABLE_QOBUZ", err)
	}
}

func TestLoadBools(t *testing.T) {
	for _, v := range []string{"false", "0", "no", "off", "FALSE", "Off", "f", "n"} {
		if s := mustLoadFrom(t, "LINKHOP_ENABLE_QOBUZ="+v); s.EnableQobuz {
			t.Errorf("%q parsed as true", v)
		}
	}
	for _, v := range []string{"true", "1", "yes", "on", "TRUE", "On", "t", "y"} {
		if s := mustLoadFrom(t, "LINKHOP_ENABLE_QOBUZ="+v); !s.EnableQobuz {
			t.Errorf("%q parsed as false", v)
		}
	}
	_, err := LoadFrom([]string{"LINKHOP_ENABLE_QOBUZ=maybe"})
	if err == nil || !strings.Contains(err.Error(), "LINKHOP_ENABLE_QOBUZ") {
		t.Errorf("err = %v, want one naming LINKHOP_ENABLE_QOBUZ", err)
	}
}

func TestLoadInvalidInts(t *testing.T) {
	for _, kv := range []string{
		"LINKHOP_RATE_ANONYMOUS=many",
		"LINKHOP_RATE_WITH_KEY_PER_MINUTE=",
		"LINKHOP_CACHE_TTL_SECONDS=1h",
	} {
		name, _, _ := strings.Cut(kv, "=")
		_, err := LoadFrom([]string{kv})
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: err = %v, want one naming the variable", kv, err)
		}
	}
}

func TestLoadReportsAllErrors(t *testing.T) {
	_, err := LoadFrom([]string{"LINKHOP_ENABLE_QOBUZ=maybe", "LINKHOP_RATE_ANONYMOUS=x"})
	if err == nil {
		t.Fatal("want error")
	}
	for _, name := range []string{"LINKHOP_ENABLE_QOBUZ", "LINKHOP_RATE_ANONYMOUS"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("err %q does not name %s", err, name)
		}
	}
}

func TestLoadCORSCSV(t *testing.T) {
	s := mustLoadFrom(t, "LINKHOP_CORS_ALLOW_ORIGINS= https://a.example , ,https://b.example")
	want := []string{"https://a.example", "https://b.example"}
	if !reflect.DeepEqual(s.CORSAllowOrigins, want) {
		t.Errorf("CORSAllowOrigins = %q, want %q", s.CORSAllowOrigins, want)
	}
}

func TestLoadForwardedAllowIPs(t *testing.T) {
	s := mustLoadFrom(t, "LINKHOP_FORWARDED_ALLOW_IPS=*")
	if !reflect.DeepEqual(s.ForwardedAllowIPs, []string{"*"}) {
		t.Errorf("ForwardedAllowIPs = %q", s.ForwardedAllowIPs)
	}
}

func TestPgxURLStripsDriverSuffix(t *testing.T) {
	cases := map[string]string{
		"postgresql+asyncpg://u:p@h:5432/d": "postgresql://u:p@h:5432/d",
		"postgres://u:p@h:5432/d":           "postgres://u:p@h:5432/d",
		"postgresql://u:p@h:5432/d?x=a+b":   "postgresql://u:p@h:5432/d?x=a+b",
	}
	for in, want := range cases {
		if got := (Settings{DatabaseURL: in}).PgxURL(); got != want {
			t.Errorf("PgxURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLoadDotEnvDoesNotOverride(t *testing.T) {
	t.Setenv("LINKHOP_DOTENV_A", "9")
	t.Setenv("LINKHOP_DOTENV_B", "")
	os.Unsetenv("LINKHOP_DOTENV_B")

	path := filepath.Join(t.TempDir(), ".env")
	content := "# comment\n\nLINKHOP_DOTENV_A=1\nLINKHOP_DOTENV_B=\"2\"\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := LoadDotEnv(path); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("LINKHOP_DOTENV_A"); got != "9" {
		t.Errorf("A = %q, want 9", got)
	}
	if got := os.Getenv("LINKHOP_DOTENV_B"); got != "2" {
		t.Errorf("B = %q, want 2", got)
	}
}

func TestLoadDotEnvSyntax(t *testing.T) {
	names := []string{"LINKHOP_DOTENV_C", "LINKHOP_DOTENV_D", "LINKHOP_DOTENV_E", "LINKHOP_DOTENV_F", "LINKHOP_DOTENV_G", "LINKHOP_DOTENV_H"}
	for _, n := range names {
		t.Setenv(n, "")
		os.Unsetenv(n)
	}
	path := filepath.Join(t.TempDir(), ".env")
	content := strings.Join([]string{
		"  LINKHOP_DOTENV_C = spaced  ",
		"LINKHOP_DOTENV_D='single # kept'",
		"LINKHOP_DOTENV_E=plain # trailing comment",
		"export LINKHOP_DOTENV_F=exported",
		"LINKHOP_DOTENV_G=a=b",
		"not a assignment",
		"LINKHOP_DOTENV_H=",
	}, "\n")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := LoadDotEnv(path); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"LINKHOP_DOTENV_C": "spaced",
		"LINKHOP_DOTENV_D": "single # kept",
		"LINKHOP_DOTENV_E": "plain",
		"LINKHOP_DOTENV_F": "exported",
		"LINKHOP_DOTENV_G": "a=b",
		"LINKHOP_DOTENV_H": "",
	}
	for k, v := range want {
		got, ok := os.LookupEnv(k)
		if !ok || got != v {
			t.Errorf("%s = %q (set=%v), want %q", k, got, ok, v)
		}
	}
}

func TestLoadDotEnvMissingFile(t *testing.T) {
	if err := LoadDotEnv(filepath.Join(t.TempDir(), "absent.env")); err != nil {
		t.Errorf("missing file: %v", err)
	}
}
