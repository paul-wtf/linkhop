package server

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/apperr"
	"github.com/paul-wtf/linkhop/backend-go/internal/matching"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
	"github.com/paul-wtf/linkhop/backend-go/internal/pipeline"
)

var matchLookupOrder = []string{"deezer", "spotify", "tidal", "apple_music", "youtube_music"}

const (
	matchCacheTTL       = time.Hour
	albumHintSimilarity = 0.7
)

func (s *Server) matchRoute(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	contentType, err := enum(q, "type", "track", "track", "album", "artist")
	if err != nil {
		return err
	}
	title, err := optionalString(q, "title", 1, 200)
	if err != nil {
		return err
	}
	artist, err := optionalString(q, "artist", 1, 200)
	if err != nil {
		return err
	}
	album, err := optionalString(q, "album", 0, 200)
	if err != nil {
		return err
	}
	targetsParam, err := optionalString(q, "targets", 0, 0)
	if err != nil {
		return err
	}
	share, err := boolParam(q, "share")
	if err != nil {
		return err
	}
	var targets []string
	if targetsParam != nil {
		targets = splitTargets(*targetsParam)
	}

	matched, err := s.resolveMetadataURL(r.Context(), models.ContentType(contentType), title, artist, album)
	if err != nil {
		return err
	}
	resp, err := s.convert(r.Context(), r, matched, targets, share)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, resp)
}

func cleanText(s *string) string {
	if s == nil {
		return ""
	}
	return collapseSpaces(*s)
}

func (s *Server) resolveMetadataURL(ctx context.Context, contentType models.ContentType, title, artist, album *string) (string, error) {
	cleanTitle, cleanArtist, cleanAlbum := cleanText(title), cleanText(artist), cleanText(album)

	var effectiveTitle string
	var effectiveArtists []string
	if contentType == models.ContentTypeArtist {
		effectiveTitle = cmp.Or(cleanTitle, cleanArtist)
		if effectiveTitle == "" {
			return "", apperr.New("invalid_query", http.StatusBadRequest, "artist or title is required for artist matches")
		}
		effectiveArtists = []string{effectiveTitle}
	} else {
		if cleanTitle == "" {
			return "", apperr.New("invalid_query", http.StatusBadRequest, "title is required for track and album matches")
		}
		effectiveTitle = cleanTitle
		if cleanArtist != "" {
			effectiveArtists = []string{cleanArtist}
		}
	}

	key := "match:" + s.Adapters.Fingerprint() + ":" + string(contentType) + ":" +
		strings.ToLower(cleanArtist) + ":" + strings.ToLower(effectiveTitle) + ":" + strings.ToLower(cleanAlbum)
	var cached any
	if _, err := s.Cache.Get(ctx, key, &cached); err != nil {
		return "", err
	}
	if u, ok := cached.(string); ok && u != "" {
		return u, nil
	}

	query := models.ResolvedContent{ContentType: contentType, Title: effectiveTitle, Artists: effectiveArtists}
	if cleanAlbum != "" {
		query.Album = &cleanAlbum
	}

	var best struct {
		url        string
		score      float64
		albumMatch int
		found      bool
	}
	for _, id := range s.orderedIDs(matchLookupOrder) {
		adapter, _ := s.Adapters.Get(id)
		if !adapter.Capabilities().Supports(contentType) {
			continue
		}
		hits, err := pipeline.SafeSearch(ctx, adapter, query, contentType)
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			continue
		}
		if len(hits) == 0 {
			continue
		}

		resolved := make([]*models.ResolvedContent, len(hits))
		var wg sync.WaitGroup
		for i, hit := range hits {
			wg.Go(func() {
				resolved[i], _ = pipeline.SafeResolve(ctx, adapter, adapters.ParsedURL{Service: id, Type: contentType, ID: hit.ID})
			})
		}
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return "", err
		}

		for _, candidate := range resolved {
			if candidate == nil {
				continue
			}
			score := matching.ScoreCandidate(query, *candidate, models.MatchMetadata)
			albumMatch := 0
			if contentType == models.ContentTypeTrack && cleanAlbum != "" && candidate.Album != nil && *candidate.Album != "" &&
				matching.TitleSimilarity(cleanAlbum, *candidate.Album) >= albumHintSimilarity {
				albumMatch = 1
			}
			if score > best.score || score == best.score && albumMatch > best.albumMatch {
				best.url, best.score, best.albumMatch, best.found = candidate.URL, score, albumMatch, true
			}
		}
		if matching.ThresholdStatus(best.score) == models.StatusOK && best.found {
			return s.storeMatch(ctx, key, best.url)
		}
	}

	if matching.ThresholdStatus(best.score) != models.StatusNotFound && best.found {
		return s.storeMatch(ctx, key, best.url)
	}
	return "", apperr.SourceNotFound("no matching content found")
}

func (s *Server) storeMatch(ctx context.Context, key, matched string) (string, error) {
	if err := s.Cache.Set(ctx, key, matched, matchCacheTTL); err != nil {
		return "", err
	}
	return matched, nil
}

func (s *Server) orderedIDs(preferred []string) []string {
	ordered := make([]string, 0, s.Adapters.Len())
	for _, id := range preferred {
		if _, ok := s.Adapters.Get(id); ok {
			ordered = append(ordered, id)
		}
	}
	for _, id := range s.Adapters.IDs() {
		if !slices.Contains(preferred, id) {
			ordered = append(ordered, id)
		}
	}
	return ordered
}
