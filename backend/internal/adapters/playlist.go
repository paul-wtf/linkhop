package adapters

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"slices"
)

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

// EmptyJSON reports a missing value, null, {} or [], which Python's "if not data" treats as no playlist.
func EmptyJSON(raw []byte) bool {
	v := jsontext.Value(bytes.Clone(raw))
	if len(bytes.TrimSpace(v)) == 0 {
		return true
	}
	if v.Compact() != nil {
		return false
	}
	return slices.Contains([]string{"null", "{}", "[]"}, string(v))
}
