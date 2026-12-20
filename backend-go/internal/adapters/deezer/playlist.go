package deezer

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
)

type playlistDoc struct {
	Title         string `json:"title"`
	Link          string `json:"link"`
	PictureMedium string `json:"picture_medium"`
	Picture       string `json:"picture"`
	NbTracks      int    `json:"nb_tracks"`
	Creator       struct {
		Name *string `json:"name"`
	} `json:"creator"`
	Tracks dataPage[playlistItem] `json:"tracks"`
}

type playlistItem struct {
	ID       int64    `json:"id"`
	Title    string   `json:"title"`
	Link     string   `json:"link"`
	Duration *float64 `json:"duration"`
	Artist   struct {
		Name string `json:"name"`
	} `json:"artist"`
	Album struct {
		Title       *string `json:"title"`
		CoverMedium string  `json:"cover_medium"`
		Cover       string  `json:"cover"`
	} `json:"album"`
}

var _ adapters.PlaylistFetcher = (*Adapter)(nil)

func (a *Adapter) Playlist(ctx context.Context, id string, limit int) (*adapters.Playlist, error) {
	var doc playlistDoc
	found, err := a.get(ctx, "/playlist/"+url.PathEscape(id), nil, &doc)
	if re, ok := errors.AsType[*requestError](err); ok && (re.status == 0 || re.status == http.StatusNotFound) {
		return nil, nil
	}
	if err != nil || !found {
		return nil, err
	}

	raw := doc.Tracks.Data
	tracks := make([]adapters.PlaylistTrack, 0, min(limit, len(raw)))
	for _, item := range raw[:min(limit, len(raw))] {
		if item.ID == 0 {
			continue
		}
		artists := []string{}
		if item.Artist.Name != "" {
			artists = append(artists, item.Artist.Name)
		}
		var duration *int
		if item.Duration != nil {
			duration = new(int(*item.Duration) * 1000)
		}
		tracks = append(tracks, adapters.PlaylistTrack{
			URL:        cmp.Or(item.Link, "https://www.deezer.com/track/"+strconv.FormatInt(item.ID, 10)),
			Title:      item.Title,
			Artists:    artists,
			Album:      item.Album.Title,
			DurationMS: duration,
			Artwork:    cmp.Or(item.Album.CoverMedium, item.Album.Cover),
		})
	}
	return &adapters.Playlist{
		Service:     a.ServiceID(),
		ID:          id,
		URL:         cmp.Or(doc.Link, "https://www.deezer.com/playlist/"+id),
		Title:       cmp.Or(doc.Title, "Playlist"),
		Owner:       doc.Creator.Name,
		Artwork:     cmp.Or(doc.PictureMedium, doc.Picture),
		TotalTracks: cmp.Or(doc.NbTracks, len(raw)),
		Tracks:      tracks,
	}, nil
}
