package adapters

import (
	"context"

	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

type ParsedURL struct {
	Service string
	Type    models.ContentType
	ID      string
}

type Capabilities struct {
	Track, Album, Artist bool
}

type TextSearcher interface {
	TextSearch(ctx context.Context, query string) ([]models.ResolvedContent, error)
}

func (c Capabilities) Supports(t models.ContentType) bool {
	switch t {
	case models.ContentTypeTrack:
		return c.Track
	case models.ContentTypeAlbum:
		return c.Album
	case models.ContentTypeArtist:
		return c.Artist
	}
	return false
}

type ServiceAdapter interface {
	ServiceID() string
	Capabilities() Capabilities
	Resolve(ctx context.Context, parsed ParsedURL) (*models.ResolvedContent, error)
	Search(ctx context.Context, meta models.ResolvedContent, target models.ContentType) ([]models.SearchHit, error)
}

type AdapterError struct {
	Service string
	Message string
}

func (e *AdapterError) Error() string {
	return e.Service + ": " + e.Message
}
