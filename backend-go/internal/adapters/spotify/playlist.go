package spotify

import (
	"cmp"
	"context"
	"encoding/json"
	"net/url"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const playlistFields = "id,name,external_urls,owner(display_name),images," +
	"tracks(total,items(track(id,name,artists(name),album(name,images),duration_ms)))"

type playlistDoc struct {
	Name         string `json:"name"`
	ExternalURLs struct {
		Spotify string `json:"spotify"`
	} `json:"external_urls"`
	Owner struct {
		DisplayName *string `json:"display_name"`
	} `json:"owner"`
	Images []image `json:"images"`
	Tracks struct {
		Total int              `json:"total"`
		Items []*playlistEntry `json:"items"`
	} `json:"tracks"`
}

type playlistEntry struct {
	Track *playlistTrack `json:"track"`
}

type playlistTrack struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Artists []artist `json:"artists"`
	Album   struct {
		Name   *string `json:"name"`
		Images []image `json:"images"`
	} `json:"album"`
	DurationMS *int `json:"duration_ms"`
}

var _ adapters.PlaylistFetcher = (*Adapter)(nil)

func (a *Adapter) Playlist(ctx context.Context, id string, limit int) (*adapters.Playlist, error) {
	var raw json.RawMessage
	found, err := a.get(ctx, "/playlists/"+url.PathEscape(id), url.Values{"fields": {playlistFields}}, &raw)
	if err != nil || !found || adapters.EmptyJSON(raw) {
		return nil, err
	}
	var doc playlistDoc
	if err := models.Unmarshal(raw, &doc); err != nil {
		return nil, &adapters.AdapterError{Service: "spotify", Message: "invalid playlist payload: " + err.Error()}
	}

	items := doc.Tracks.Items
	var tracks []adapters.PlaylistTrack
	for _, entry := range items {
		if len(tracks) >= limit {
			break
		}
		if entry == nil || entry.Track == nil || entry.Track.ID == "" {
			continue
		}
		t := entry.Track
		artists := []string{}
		for _, ar := range t.Artists {
			if ar.Name != "" {
				artists = append(artists, ar.Name)
			}
		}
		tracks = append(tracks, adapters.PlaylistTrack{
			URL:        "https://open.spotify.com/track/" + t.ID,
			Title:      t.Name,
			Artists:    artists,
			Album:      t.Album.Name,
			DurationMS: t.DurationMS,
			Artwork:    firstImage(t.Album.Images),
		})
	}
	return &adapters.Playlist{
		Service:     a.ServiceID(),
		ID:          id,
		URL:         cmp.Or(doc.ExternalURLs.Spotify, "https://open.spotify.com/playlist/"+id),
		Title:       cmp.Or(doc.Name, "Playlist"),
		Owner:       doc.Owner.DisplayName,
		Artwork:     firstImage(doc.Images),
		TotalTracks: cmp.Or(doc.Tracks.Total, len(items)),
		Tracks:      tracks,
	}, nil
}
