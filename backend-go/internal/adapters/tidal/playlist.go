package tidal

import (
	"cmp"
	"context"
	"net/url"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
)

type playlistDoc struct {
	Data *struct {
		Attributes struct {
			Name          string `json:"name"`
			NumberOfItems int    `json:"numberOfItems"`
		} `json:"attributes"`
		Relationships struct {
			Items jsonAPIRelationship `json:"items"`
		} `json:"relationships"`
	} `json:"data"`
	Included []struct {
		jsonAPIRef
		Attributes struct {
			Title string `json:"title"`
		} `json:"attributes"`
	} `json:"included"`
}

var _ adapters.PlaylistFetcher = (*Adapter)(nil)

func (a *Adapter) Playlist(ctx context.Context, id string, limit int) (*adapters.Playlist, error) {
	var doc playlistDoc
	found, err := a.get(ctx, "/playlists/"+url.PathEscape(id), url.Values{"include": {"items"}}, &doc)
	if err != nil || !found || doc.Data == nil {
		return nil, err
	}

	titles := map[string]string{}
	for _, obj := range doc.Included {
		if obj.Type == "tracks" && obj.ID != "" {
			titles[obj.ID] = obj.Attributes.Title
		}
	}
	refs := doc.Data.Relationships.Items.Data
	var tracks []adapters.PlaylistTrack
	for _, ref := range refs[:min(limit, len(refs))] {
		if ref.ID == "" {
			continue
		}
		tracks = append(tracks, adapters.PlaylistTrack{
			URL:     "https://tidal.com/track/" + ref.ID,
			Title:   cmp.Or(titles[ref.ID], "Track "+ref.ID),
			Artists: []string{},
		})
	}
	attrs := doc.Data.Attributes
	return &adapters.Playlist{
		Service:     a.ServiceID(),
		ID:          id,
		URL:         "https://tidal.com/playlist/" + id,
		Title:       cmp.Or(attrs.Name, "Playlist"),
		TotalTracks: cmp.Or(attrs.NumberOfItems, len(refs)),
		Tracks:      tracks,
	}, nil
}
