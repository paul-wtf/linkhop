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

func (ContentType) Enum() []any { return []any{ContentTypeTrack, ContentTypeAlbum, ContentTypeArtist} }

func (MatchType) Enum() []any { return []any{MatchISRC, MatchUPC, MatchMetadata} }

type ResolvedContent struct {
	Service     string
	ContentType ContentType
	ID          string
	URL         string
	Title       string
	Artists     []string
	Album       *string
	DurationMS  *int
	ISRC        *string
	UPC         *string
	Artwork     string
	PreviewURL  *string
	AlbumURL    *string
}

type SearchHit struct {
	Service    string
	ID         string
	URL        string
	Confidence float64
	Match      MatchType
	PreviewURL *string
}
