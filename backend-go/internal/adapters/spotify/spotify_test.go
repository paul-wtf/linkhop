package spotify

import (
	"encoding/json"
	"testing"
)

func TestTrackShape(t *testing.T) {
	raw := `{"id": "4uLU", "name": "Song", "duration_ms": 185000,
	  "artists": [{"id": "a1", "name": "Band"}],
	  "album": {"id": "al1", "name": "Record", "images": [{"url": "https://i/640.jpg"}]},
	  "external_ids": {"isrc": "DEABC1234567"},
	  "external_urls": {"spotify": "https://open.spotify.com/track/4uLU"}}`
	var tr track
	if err := json.Unmarshal([]byte(raw), &tr); err != nil {
		t.Fatal(err)
	}
	if tr.Artists[0].Name != "Band" || tr.Album.Images[0].URL != "https://i/640.jpg" || tr.ExternalIDs.ISRC != "DEABC1234567" || tr.ExternalURLs.Spotify == "" || tr.DurationMS != 1850000 {
		t.Fatalf("%+v", tr)
	}
}
