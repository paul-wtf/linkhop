package models

type ContentType string

const (
	ContentTypeTrack  ContentType = "track"
	ContentTypeAlbum  ContentType = "album"
	ContentTypeArtist ContentType = "artist"
)

type MatchType string

const (
	MatchISRC     MatchType = "isrc"
	MatchUPC      MatchType = "upc"
	MatchMetadata MatchType = "metadata"
)

type ResolvedContent struct {
	Service     string
	ContentType ContentType
	ID          string
	URL         string
	Title       string
	Artists     []string
	Album       string
	DurationMs  int
	Isrc        string
	Upc         string
	Artwork     string
	PreviewURL  string
	AlbumURL    string
}

type SearchHit struct {
	Service    string
	ID         string
	URL        string
	Confidence string
	Match      MatchType
	PreviewURL string
}
