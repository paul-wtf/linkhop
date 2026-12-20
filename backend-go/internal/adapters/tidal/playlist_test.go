package tidal

import (
	"context"
	"net/http"
	"testing"
)

const playlistID = "1234abcd-5678-90ef-1234-567890abcdef"

const playlistJSON = `{
  "data": {
    "id": "1234abcd-5678-90ef-1234-567890abcdef",
    "type": "playlists",
    "attributes": {"name": "Synthwave Essentials", "numberOfItems": 40},
    "relationships": {"items": {"data": [
      {"id": "77646168", "type": "tracks"},
      {"id": "", "type": "tracks"},
      {"id": "4242", "type": "videos"},
      {"id": "77646170", "type": "tracks"},
      {"id": "1", "type": "tracks"}
    ]}}
  },
  "included": [
    {"id": "77646168", "type": "tracks", "attributes": {"title": "Nightcall"}},
    {"id": "77646170", "type": "tracks", "attributes": {"title": ""}},
    {"id": "4242", "type": "videos", "attributes": {"title": "A video"}}
  ]
}`

func TestPlaylist(t *testing.T) {
	_, a := newFakeTidal(t, map[string]http.HandlerFunc{
		"GET /playlists/" + playlistID: func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if q.Get("include") != "items" || q.Get("countryCode") != "AT" {
				t.Errorf("query = %v", q)
			}
			w.Write([]byte(playlistJSON))
		},
	})

	got, err := a.Playlist(context.Background(), playlistID, 4)
	if err != nil || got == nil {
		t.Fatalf("Playlist = %v, %v", got, err)
	}
	if got.Service != "tidal" || got.ID != playlistID || got.URL != "https://tidal.com/playlist/"+playlistID ||
		got.Title != "Synthwave Essentials" || got.Owner != nil || got.Artwork != "" || got.TotalTracks != 40 {
		t.Errorf("playlist = %+v", got)
	}
	want := []struct{ url, title string }{
		{"https://tidal.com/track/77646168", "Nightcall"},
		{"https://tidal.com/track/4242", "Track 4242"},
		{"https://tidal.com/track/77646170", "Track 77646170"},
	}
	if len(got.Tracks) != len(want) {
		t.Fatalf("tracks = %+v", got.Tracks)
	}
	for i, w := range want {
		g := got.Tracks[i]
		if g.URL != w.url || g.Title != w.title || len(g.Artists) != 0 || g.Album != nil || g.DurationMS != nil || g.Artwork != "" {
			t.Errorf("track %d = %+v, want %s %q", i, g, w.url, w.title)
		}
	}
}

func TestPlaylistFallbacks(t *testing.T) {
	_, a := newFakeTidal(t, map[string]http.HandlerFunc{
		"GET /playlists/abc": respond(`{"data": {"relationships": {"items": {"data": [{"id": "9"}]}}}}`),
	})
	got, err := a.Playlist(context.Background(), "abc", 50)
	if err != nil || got == nil {
		t.Fatalf("Playlist = %v, %v", got, err)
	}
	if got.Title != "Playlist" || got.TotalTracks != 1 || len(got.Tracks) != 1 || got.Tracks[0].Title != "Track 9" {
		t.Errorf("playlist = %+v", got)
	}
}

func TestPlaylistNotFound(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"http not found": func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
		"no data":        respond(`{"data": null}`),
		"empty data":     respond(`{"data": {}}`),
		"empty document": respond(`{}`),
	}
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			_, a := newFakeTidal(t, map[string]http.HandlerFunc{"GET /playlists/x": handler})
			got, err := a.Playlist(context.Background(), "x", 50)
			if got != nil || err != nil {
				t.Fatalf("Playlist = %+v, %v, want nil, nil", got, err)
			}
		})
	}
}
