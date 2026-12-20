package spotify

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
)

const playlistJSON = `{
  "id": "37i9dQZF1DXcBWIGoYBM5M",
  "name": "Today's Top Hits",
  "external_urls": {"spotify": "https://open.spotify.com/playlist/37i9dQZF1DXcBWIGoYBM5M"},
  "owner": {"display_name": "Spotify"},
  "images": [{"url": "https://i.scdn.co/pl-large.jpg"}, {"url": "https://i.scdn.co/pl-small.jpg"}],
  "tracks": {"total": 50, "items": [
    {"track": {"id": "0U0ldCRmgCqhVvD6ksG63j", "name": "Nightcall",
      "artists": [{"name": "Kavinsky"}, {"name": ""}, {"name": "Lovefoxxx"}],
      "album": {"name": "OutRun", "images": [{"url": "https://i.scdn.co/a.jpg"}]}, "duration_ms": 258586}},
    {"track": null},
    null,
    {"track": {"id": null, "name": "local file"}},
    {"track": {"id": "1", "name": "", "artists": [], "album": {}, "duration_ms": null}},
    {"track": {"id": "2", "name": "Over the limit"}}
  ]}
}`

func TestPlaylist(t *testing.T) {
	_, a := newFakeSpotify(t, nil, map[string]http.HandlerFunc{
		"GET /playlists/37i9dQZF1DXcBWIGoYBM5M": func(w http.ResponseWriter, r *http.Request) {
			if got := r.URL.Query().Get("fields"); got != playlistFields {
				t.Errorf("fields = %q", got)
			}
			w.Write([]byte(playlistJSON))
		},
	})

	got, err := a.Playlist(context.Background(), "37i9dQZF1DXcBWIGoYBM5M", 2)
	if err != nil || got == nil {
		t.Fatalf("Playlist = %v, %v", got, err)
	}
	if got.Service != "spotify" || got.ID != "37i9dQZF1DXcBWIGoYBM5M" ||
		got.URL != "https://open.spotify.com/playlist/37i9dQZF1DXcBWIGoYBM5M" || got.Title != "Today's Top Hits" ||
		deref(got.Owner) != "Spotify" || got.Artwork != "https://i.scdn.co/pl-large.jpg" || got.TotalTracks != 50 {
		t.Errorf("playlist = %+v", got)
	}
	want := []adapters.PlaylistTrack{
		{URL: "https://open.spotify.com/track/0U0ldCRmgCqhVvD6ksG63j", Title: "Nightcall", Artists: []string{"Kavinsky", "Lovefoxxx"},
			Album: new("OutRun"), DurationMS: new(258586), Artwork: "https://i.scdn.co/a.jpg"},
		{URL: "https://open.spotify.com/track/1", Title: "", Artists: []string{}},
	}
	if len(got.Tracks) != len(want) {
		t.Fatalf("tracks = %+v", got.Tracks)
	}
	for i, w := range want {
		g := got.Tracks[i]
		if g.URL != w.URL || g.Title != w.Title || !slices.Equal(g.Artists, w.Artists) || deref(g.Album) != deref(w.Album) ||
			deref(g.DurationMS) != deref(w.DurationMS) || g.Artwork != w.Artwork {
			t.Errorf("track %d = %+v (album %v, duration %v), want %+v", i, g, deref(g.Album), deref(g.DurationMS), w)
		}
	}
}

func TestPlaylistFallbacks(t *testing.T) {
	_, a := newFakeSpotify(t, nil, map[string]http.HandlerFunc{
		"GET /playlists/abc": respond(`{"tracks": {"items": [{"track": {"id": "1"}}, {"track": null}]}}`),
	})

	got, err := a.Playlist(context.Background(), "abc", 50)
	if err != nil || got == nil {
		t.Fatalf("Playlist = %v, %v", got, err)
	}
	if got.URL != "https://open.spotify.com/playlist/abc" || got.Title != "Playlist" || got.Owner != nil ||
		got.Artwork != "" || got.TotalTracks != 2 || len(got.Tracks) != 1 {
		t.Errorf("playlist = %+v", got)
	}
}

func TestPlaylistNotFound(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"http not found": func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
		"empty object":   respond(`{}`),
		"null":           respond(`null`),
	}
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			_, a := newFakeSpotify(t, nil, map[string]http.HandlerFunc{"GET /playlists/missing": handler})
			got, err := a.Playlist(context.Background(), "missing", 50)
			if got != nil || err != nil {
				t.Fatalf("Playlist = %+v, %v, want nil, nil", got, err)
			}
		})
	}
}
