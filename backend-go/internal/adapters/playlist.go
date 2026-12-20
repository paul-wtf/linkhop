package adapters

import "context"

type Playlist struct {
	Service     string
	ID          string
	URL         string
	Title       string
	Owner       *string
	Artwork     string
	TotalTracks int
	Tracks      []PlaylistTrack
}

type PlaylistTrack struct {
	URL        string
	Title      string
	Artists    []string
	Album      *string
	DurationMS *int
	Artwork    string
}

// PlaylistFetcher returns a nil playlist and a nil error when the playlist does not exist.
type PlaylistFetcher interface {
	Playlist(ctx context.Context, id string, limit int) (*Playlist, error)
}
