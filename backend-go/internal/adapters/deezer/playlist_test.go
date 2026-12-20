package deezer

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
)

const playlistJSON = `{
  "id": 908622995,
  "title": "Drive Night",
  "link": "https://www.deezer.com/playlist/908622995",
  "picture_medium": "https://img/pl.jpg",
  "picture": "https://img/pl-small.jpg",
  "nb_tracks": 3,
  "creator": {"name": "Paul"},
  "tracks": {"data": [
    {"id": 101, "title": "Nightcall", "duration": 257, "link": "https://www.deezer.com/track/101",
     "artist": {"name": "Kavinsky"}, "album": {"title": "Outrun", "cover_medium": "https://img/1.jpg", "cover": "https://img/1s.jpg"}},
    {"id": 0, "title": "no id"},
    {"id": -7, "title": "", "duration": 12.9, "artist": {"name": ""}, "album": {"title": "", "cover": "https://img/2s.jpg"}},
    {"id": 103, "title": "Beyond the limit"}
  ]}
}`

func TestPlaylist(t *testing.T) {
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /playlist/908622995": respond(playlistJSON),
	})

	got, err := a.Playlist(context.Background(), "908622995", 3)
	if err != nil || got == nil {
		t.Fatalf("Playlist = %v, %v", got, err)
	}
	if got.Service != "deezer" || got.ID != "908622995" || got.URL != "https://www.deezer.com/playlist/908622995" ||
		got.Title != "Drive Night" || deref(got.Owner) != "Paul" || got.Artwork != "https://img/pl.jpg" || got.TotalTracks != 3 {
		t.Errorf("playlist = %+v", got)
	}
	want := []adapters.PlaylistTrack{
		{URL: "https://www.deezer.com/track/101", Title: "Nightcall", Artists: []string{"Kavinsky"},
			Album: new("Outrun"), DurationMS: new(257000), Artwork: "https://img/1.jpg"},
		{URL: "https://www.deezer.com/track/-7", Title: "", Artists: []string{},
			Album: new(""), DurationMS: new(12000), Artwork: "https://img/2s.jpg"},
	}
	assertTracks(t, got.Tracks, want)
}

func TestPlaylistFallbacks(t *testing.T) {
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /playlist/5": respond(`{"picture": "https://img/small.jpg", "tracks": {"data": [{"id": 9}, {"id": 10}]}}`),
	})

	got, err := a.Playlist(context.Background(), "5", 50)
	if err != nil || got == nil {
		t.Fatalf("Playlist = %v, %v", got, err)
	}
	if got.URL != "https://www.deezer.com/playlist/5" || got.Title != "Playlist" || got.Owner != nil ||
		got.Artwork != "https://img/small.jpg" || got.TotalTracks != 2 {
		t.Errorf("playlist = %+v", got)
	}
	want := []adapters.PlaylistTrack{
		{URL: "https://www.deezer.com/track/9", Artists: []string{}},
		{URL: "https://www.deezer.com/track/10", Artists: []string{}},
	}
	assertTracks(t, got.Tracks, want)
}

func TestPlaylistNotFound(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"no data":        respond(noDataJSON),
		"other error":    respond(`{"error": {"type": "OAuthException", "message": "private", "code": 200}}`),
		"http not found": func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
	}
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{"GET /playlist/1": handler})
			got, err := a.Playlist(context.Background(), "1", 50)
			if got != nil || err != nil {
				t.Fatalf("Playlist = %+v, %v, want nil, nil", got, err)
			}
		})
	}
}

func TestPlaylistServerErrorIsAnError(t *testing.T) {
	a := newFakeDeezer(t, nil, map[string]http.HandlerFunc{
		"GET /playlist/1": func(w http.ResponseWriter, r *http.Request) { http.Error(w, "down", http.StatusBadGateway) },
	})
	got, err := a.Playlist(context.Background(), "1", 50)
	if got != nil || err == nil {
		t.Fatalf("Playlist = %+v, %v, want an error", got, err)
	}
}

func assertTracks(t *testing.T, got, want []adapters.PlaylistTrack) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("tracks = %+v, want %+v", got, want)
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.URL != w.URL || g.Title != w.Title || !slices.Equal(g.Artists, w.Artists) || deref(g.Album) != deref(w.Album) ||
			deref(g.DurationMS) != deref(w.DurationMS) || g.Artwork != w.Artwork {
			t.Errorf("track %d = %+v (album %v, duration %v), want %+v (album %v, duration %v)",
				i, g, deref(g.Album), deref(g.DurationMS), w, deref(w.Album), deref(w.DurationMS))
		}
	}
}
