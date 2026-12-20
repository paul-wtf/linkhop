package playlists

import (
	"context"
	"errors"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/apperr"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
	"github.com/paul-wtf/linkhop/backend-go/internal/urlparser"
)

const uuid = "1234abcd-5678-90ef-1234-567890abcdef"

// The expected values are what Python's parse_playlist_url returns for the same input.
func TestParseURL(t *testing.T) {
	tests := []struct {
		raw     string
		want    Parsed
		wantErr string
	}{
		{raw: "https://open.spotify.com/playlist/37i9dQZF1DXcBWIGoYBM5M", want: Parsed{"spotify", "37i9dQZF1DXcBWIGoYBM5M"}},
		{raw: "https://open.spotify.com/intl-de/playlist/37i9dQZF1DXcBWIGoYBM5M/", want: Parsed{"spotify", "37i9dQZF1DXcBWIGoYBM5M"}},
		{raw: "https://open.spotify.com/intl-pt-BR/playlist/abc", want: Parsed{"spotify", "abc"}},
		{raw: "https://spotify.com/playlist/abc?si=xyz", want: Parsed{"spotify", "abc"}},
		{raw: "https://OPEN.SPOTIFY.COM:443/playlist/abc", want: Parsed{"spotify", "abc"}},
		{raw: "spotify:playlist:37i9dQZF1DXcBWIGoYBM5M", want: Parsed{"spotify", "37i9dQZF1DXcBWIGoYBM5M"}},
		{raw: "spotify:playlist:bad-id", wantErr: "invalid spotify playlist URI"},
		{raw: "spotify:playlist:", wantErr: "invalid spotify playlist URI"},
		{raw: "spotify:playlist:abc:def", wantErr: "invalid spotify playlist URI"},
		{raw: "  https://www.deezer.com/de/playlist/908622995  ", want: Parsed{"deezer", "908622995"}},
		{raw: "https://deezer.com/playlist/908622995/", want: Parsed{"deezer", "908622995"}},
		{raw: "https://www.deezer.com/en-gb/playlist/1", wantErr: "not a supported public playlist URL: www.deezer.com"},
		{raw: "https://www.deezer.com/DE/playlist/1", wantErr: "not a supported public playlist URL: www.deezer.com"},
		{raw: "https://tidal.com/browse/playlist/" + uuid, want: Parsed{"tidal", uuid}},
		{raw: "https://listen.tidal.com/playlist/1234ABCD-5678-90EF-1234-567890ABCDEF/extra", want: Parsed{"tidal", "1234ABCD-5678-90EF-1234-567890ABCDEF"}},
		{raw: "https://www.tidal.com/playlist/" + uuid, want: Parsed{"tidal", uuid}},
		{raw: "https://tidal.com/playlist/xyz", wantErr: "not a supported public playlist URL: tidal.com"},
		{raw: "https://music.youtube.com/playlist?list=PL123456789", want: Parsed{"youtube_music", "PL123456789"}},
		{raw: "https://www.youtube.com/playlist/?list=PL1", want: Parsed{"youtube_music", "PL1"}},
		{raw: "https://m.youtube.com/playlist?list=RDCLAK5uy_abc", want: Parsed{"youtube_music", "RDCLAK5uy_abc"}},
		{raw: "https://youtube.com/playlist?list=PL1&list=PL2", want: Parsed{"youtube_music", "PL1"}},
		{raw: "https://music.youtube.com/playlist?list=&list=PL1234", want: Parsed{"youtube_music", "PL1234"}},
		{raw: "https://music.youtube.com/playlist?list=OLAK5uy_album123", wantErr: "not a supported public playlist URL: music.youtube.com"},
		{raw: "https://music.youtube.com/playlist?list=P", wantErr: "not a supported public playlist URL: music.youtube.com"},
		{raw: "https://music.youtube.com/playlist?list=PL%201", wantErr: "not a supported public playlist URL: music.youtube.com"},
		{raw: "https://music.youtube.com/watch?v=x&list=PL1", wantErr: "not a supported public playlist URL: music.youtube.com"},
		{raw: "https://example.com/playlist/1", wantErr: "not a supported public playlist URL: example.com"},
		{raw: "ftp://open.spotify.com/playlist/abc", wantErr: "unsupported scheme: ftp"},
		{raw: "open.spotify.com/playlist/abc", wantErr: "unsupported scheme: "},
		{raw: "", wantErr: "empty playlist URL"},
		{raw: "   ", wantErr: "empty playlist URL"},
		{raw: "https://open.spotify.com/track/abc", wantErr: "not a supported public playlist URL: open.spotify.com"},
		{raw: "https://opén.spotify.com/playlist/abc", wantErr: "not a supported public playlist URL: opén.spotify.com"},
		{raw: "https://open.spotify.com/playlist/abc%20", wantErr: "not a supported public playlist URL: open.spotify.com"},
		{raw: "https:///playlist/abc", wantErr: "not a supported public playlist URL: "},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			got, err := ParseURL(tt.raw)
			if tt.wantErr == "" {
				if err != nil || got != tt.want {
					t.Fatalf("ParseURL = %+v, %v, want %+v", got, err, tt.want)
				}
				return
			}
			if !errors.Is(err, urlparser.ErrUnsupportedURL) {
				t.Fatalf("ParseURL = %+v, %v, want an unsupported URL error", got, err)
			}
			if _, body, _ := apperr.Classify(err); body.Code != "unsupported_service" || body.Message != tt.wantErr {
				t.Errorf("error body = %+v, want %q", body, tt.wantErr)
			}
		})
	}
}

func TestParseURLRejectsAnUnparsableURL(t *testing.T) {
	_, err := ParseURL("https://[::1/playlist/1")
	if _, body, _ := apperr.Classify(err); body.Code != "unsupported_service" || body.Message != "invalid URL" {
		t.Errorf("error body = %+v", body)
	}
}

type plainAdapter struct{ id string }

func (p plainAdapter) ServiceID() string                   { return p.id }
func (p plainAdapter) Capabilities() adapters.Capabilities { return adapters.Capabilities{Track: true} }
func (p plainAdapter) Resolve(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error) {
	return nil, nil
}
func (p plainAdapter) Search(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
	return nil, nil
}

type fetchingAdapter struct {
	plainAdapter
	fetch func(ctx context.Context, id string, limit int) (*adapters.Playlist, error)
}

func (f fetchingAdapter) Playlist(ctx context.Context, id string, limit int) (*adapters.Playlist, error) {
	return f.fetch(ctx, id, limit)
}

func TestFetch(t *testing.T) {
	want := &adapters.Playlist{Service: "deezer", ID: "908622995", Title: "Drive Night"}
	var gotID string
	var gotLimit int
	reg := adapters.NewRegistry(fetchingAdapter{plainAdapter{"deezer"}, func(_ context.Context, id string, limit int) (*adapters.Playlist, error) {
		gotID, gotLimit = id, limit
		return want, nil
	}})
	got, err := Fetch(context.Background(), reg, Parsed{"deezer", "908622995"}, 7)
	if err != nil || got != want || gotID != "908622995" || gotLimit != 7 {
		t.Fatalf("Fetch = %+v, %v (id %q, limit %d)", got, err, gotID, gotLimit)
	}
}

func TestFetchErrors(t *testing.T) {
	boom := errors.New("boom")
	reg := adapters.NewRegistry(
		plainAdapter{"spotify"},
		fetchingAdapter{plainAdapter{"deezer"}, func(context.Context, string, int) (*adapters.Playlist, error) { return nil, nil }},
		fetchingAdapter{plainAdapter{"tidal"}, func(context.Context, string, int) (*adapters.Playlist, error) { return nil, boom }},
	)
	tests := []struct {
		parsed            Parsed
		status            int
		message           string
		wantUnderlyingErr error
	}{
		{parsed: Parsed{"youtube_music", "PL1"}, status: 404, message: "youtube_music adapter is not configured"},
		{parsed: Parsed{"spotify", "abc"}, status: 404, message: "spotify adapter is not configured"},
		{parsed: Parsed{"deezer", "908622995"}, status: 404, message: "playlist not found: deezer/908622995"},
		{parsed: Parsed{"tidal", uuid}, status: 500, message: "boom", wantUnderlyingErr: boom},
	}
	for _, tt := range tests {
		t.Run(tt.parsed.Service, func(t *testing.T) {
			got, err := Fetch(context.Background(), reg, tt.parsed, 50)
			if got != nil || err == nil {
				t.Fatalf("Fetch = %+v, %v, want an error", got, err)
			}
			status, body, _ := apperr.Classify(err)
			if status != tt.status || body.Message != tt.message {
				t.Errorf("classified = %d %+v, want %d %q", status, body, tt.status, tt.message)
			}
			if tt.wantUnderlyingErr != nil && !errors.Is(err, tt.wantUnderlyingErr) {
				t.Errorf("err = %v, want %v", err, tt.wantUnderlyingErr)
			}
		})
	}
}
