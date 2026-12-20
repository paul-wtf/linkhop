package server

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/apperr"
	"github.com/paul-wtf/linkhop/backend-go/internal/matching"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

// Both search without credentials. Deezer first: its results carry ISRC-backed ids, so the conversion that follows matches by identifier.
var searchableServices = []string{"deezer", "apple_music"}

const searchCacheTTL = time.Hour

func (s *Server) searchRoute(w http.ResponseWriter, r *http.Request) error {
	raw, err := requiredString(r.URL.Query(), "q", 2, 100)
	if err != nil {
		return err
	}
	query := collapseSpaces(raw)

	service, searcher := s.textSearcher()
	if searcher == nil {
		return apperr.New("search_unavailable", http.StatusServiceUnavailable, "no enabled service can search by text")
	}

	ctx := r.Context()
	key := "search:" + service + ":" + matching.PyLower(query)
	var cached []models.SearchResult
	if _, err := s.Cache.Get(ctx, key, &cached); err != nil {
		return err
	}
	if cached != nil {
		return writeJSON(w, http.StatusOK, models.SearchResponse{Results: cached})
	}

	found, err := searcher.TextSearch(ctx, query)
	if err != nil {
		if ae, ok := errors.AsType[*adapters.AdapterError](err); ok {
			return apperr.New("search_failed", http.StatusBadGateway, ae.Error())
		}
		return err
	}
	results := make([]models.SearchResult, len(found))
	for i, c := range found {
		results[i] = models.SearchResult{
			Service: c.Service,
			Type:    c.ContentType,
			URL:     c.URL,
			Title:   c.Title,
			Artists: slices.Clone(c.Artists),
			Album:   c.Album,
			Artwork: c.Artwork,
		}
	}
	if err := s.Cache.Set(ctx, key, results, searchCacheTTL); err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, models.SearchResponse{Results: results})
}

func (s *Server) textSearcher() (string, adapters.TextSearcher) {
	for _, id := range searchableServices {
		adapter, ok := s.Adapters.Get(id)
		if !ok {
			continue
		}
		if searcher, ok := adapter.(adapters.TextSearcher); ok {
			return id, searcher
		}
	}
	return "", nil
}
