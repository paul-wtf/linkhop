package applemusic

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
	"golang.org/x/sync/errgroup"
)

const (
	defaultStorefront = "de"
	searchLimit       = 3

	wrapperTrack      = "track"
	wrapperCollection = "collection"
	wrapperArtist     = "artist"
)

type Adapter struct {
	http       *http.Client
	apiBase    string
	storefront string
	log        *slog.Logger
}

type item struct {
	WrapperType       string `json:"wrapperType"`
	TrackID           int64  `json:"trackId"`
	CollectionID      int64  `json:"collectionId"`
	ArtistID          int64  `json:"artistId"`
	ArtistName        string `json:"artistName"`
	CollectionName    string `json:"collectionName"`
	TrackName         string `json:"trackName"`
	TrackViewURL      string `json:"trackViewUrl"`
	CollectionViewURL string `json:"collectionViewUrl"`
	ArtistLinkURL     string `json:"artistLinkUrl"`
	ArtworkURL100     string `json:"artworkUrl100"`
	PreviewURL        string `json:"previewUrl"`
	TrackTimeMillis   *int   `json:"trackTimeMillis"`
}

type page struct {
	Results []item `json:"results"`
}

var _ adapters.ServiceAdapter = (*Adapter)(nil)
var _ adapters.TextSearcher = (*Adapter)(nil)

func New(client *http.Client, storefront string, logger *slog.Logger) *Adapter {
	storefront = strings.ToLower(strings.TrimSpace(storefront))
	if storefront == "" {
		storefront = defaultStorefront
	}
	return &Adapter{
		http:       client,
		apiBase:    "https://itunes.apple.com",
		storefront: storefront,
		log:        logger.With("service", "apple_music"),
	}
}

func (a *Adapter) ServiceID() string {
	return "apple_music"
}

func (a *Adapter) Capabilities() adapters.Capabilities {
	return adapters.Capabilities{
		Track:  true,
		Album:  true,
		Artist: true,
	}
}

func (a *Adapter) get(ctx context.Context, path string, params url.Values) ([]item, error) {
	q := url.Values{}
	maps.Copy(q, params)
	q.Set("country", a.storefront)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.apiBase+path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}

	resp, err := a.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("apple_music: GET %s: %w", path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		a.log.WarnContext(ctx, "request failed", "request", "GET "+path, "status_code", resp.StatusCode, "body", string(body))
		return nil, &adapters.AdapterError{Service: "apple_music", Message: fmt.Sprintf("GET %s: %d", path, resp.StatusCode)}
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("apple_music: read %s: %w", path, err)
	}

	// Some iTunes failures come back as an HTML page with status 200.
	if !json.Valid(body) {
		return nil, &adapters.AdapterError{Service: "apple_music", Message: fmt.Sprintf("GET %s: non-JSON response", path)}
	}
	var p page
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, fmt.Errorf("apple_music: decode %s: %w", path, err)
	}
	return p.Results, nil
}

func (a *Adapter) Resolve(ctx context.Context, parsed adapters.ParsedURL) (*models.ResolvedContent, error) {
	results, err := a.get(ctx, "/lookup", url.Values{"id": {parsed.ID}})
	if err != nil || len(results) == 0 {
		return nil, err
	}
	it := results[0]

	// Lookup by id is typeless: an id of another kind is not-found, not an error.
	switch {
	case parsed.Type == models.ContentTypeTrack && it.WrapperType == wrapperTrack:
		return &models.ResolvedContent{
			Service:     a.ServiceID(),
			ContentType: models.ContentTypeTrack,
			ID:          strconv.FormatInt(it.TrackID, 10),
			URL:         it.TrackViewURL,
			Title:       it.TrackName,
			Artists:     []string{it.ArtistName},
			Album:       adapters.NonEmpty(it.CollectionName),
			DurationMS:  it.TrackTimeMillis,
			Artwork:     artwork(it),
			PreviewURL:  adapters.NonEmpty(it.PreviewURL),
			AlbumURL:    a.albumURL(it.CollectionID),
		}, nil
	case parsed.Type == models.ContentTypeAlbum && it.WrapperType == wrapperCollection:
		return &models.ResolvedContent{
			Service:     a.ServiceID(),
			ContentType: models.ContentTypeAlbum,
			ID:          strconv.FormatInt(it.CollectionID, 10),
			URL:         it.CollectionViewURL,
			Title:       it.CollectionName,
			Artists:     []string{it.ArtistName},
			Artwork:     artwork(it),
		}, nil
	case parsed.Type == models.ContentTypeArtist && it.WrapperType == wrapperArtist:
		return &models.ResolvedContent{
			Service:     a.ServiceID(),
			ContentType: models.ContentTypeArtist,
			ID:          strconv.FormatInt(it.ArtistID, 10),
			URL:         it.ArtistLinkURL,
			Title:       it.ArtistName,
			Artists:     []string{it.ArtistName},
			Artwork:     artwork(it),
		}, nil
	}
	return nil, nil
}

func (a *Adapter) Search(ctx context.Context, meta models.ResolvedContent, target models.ContentType) ([]models.SearchHit, error) {
	// No ISRC path: the iTunes lookup by isrc returns no results.
	if target == models.ContentTypeAlbum && meta.UPC != nil && *meta.UPC != "" {
		results, err := a.get(ctx, "/lookup", url.Values{"upc": {*meta.UPC}})
		if err != nil {
			return nil, err
		}
		for _, it := range results {
			if it.WrapperType != wrapperCollection {
				continue
			}
			id, u := idAndURL(it, target)
			return []models.SearchHit{{
				Service:    a.ServiceID(),
				ID:         id,
				URL:        u,
				Confidence: 1.0,
				Match:      models.MatchUPC,
			}}, nil
		}
	}

	entity, ok := entities[target]
	if !ok {
		return nil, nil
	}
	term := meta.Title
	if target != models.ContentTypeArtist && len(meta.Artists) > 0 {
		term += " " + meta.Artists[0]
	}

	results, err := a.get(ctx, "/search", searchParams(term, entity, searchLimit))
	if err != nil {
		return nil, err
	}
	results = results[:min(len(results), searchLimit)]
	hits := make([]models.SearchHit, 0, len(results))
	for _, it := range results {
		id, u := idAndURL(it, target)
		hits = append(hits, models.SearchHit{
			Service:    a.ServiceID(),
			ID:         id,
			URL:        u,
			Confidence: 0.0,
			Match:      models.MatchMetadata,
			PreviewURL: adapters.NonEmpty(it.PreviewURL),
		})
	}
	return hits, nil
}

var textSearchPlan = []struct {
	typ   models.ContentType
	limit int
}{
	{models.ContentTypeTrack, 4},
	{models.ContentTypeAlbum, 3},
	{models.ContentTypeArtist, 2},
}

func (a *Adapter) TextSearch(ctx context.Context, query string) ([]models.ResolvedContent, error) {
	groups := make([][]models.ResolvedContent, len(textSearchPlan))
	g, gctx := errgroup.WithContext(ctx)

	for i, plan := range textSearchPlan {
		g.Go(func() error {
			results, err := a.get(gctx, "/search", searchParams(query, entities[plan.typ], plan.limit))
			if err != nil {
				return err
			}
			results = results[:min(len(results), plan.limit)]
			groups[i] = make([]models.ResolvedContent, 0, len(results))
			for _, it := range results {
				groups[i] = append(groups[i], a.textSearchResult(it, plan.typ))
			}
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}
	return slices.Concat(groups...), nil
}

func (a *Adapter) textSearchResult(it item, typ models.ContentType) models.ResolvedContent {
	id, u := idAndURL(it, typ)
	rc := models.ResolvedContent{
		Service:     a.ServiceID(),
		ContentType: typ,
		ID:          id,
		URL:         u,
		Artists:     []string{it.ArtistName},
		Artwork:     artwork(it),
	}
	switch typ {
	case models.ContentTypeTrack:
		rc.Title = it.TrackName
		rc.Album = adapters.NonEmpty(it.CollectionName)
	case models.ContentTypeAlbum:
		rc.Title = it.CollectionName
	case models.ContentTypeArtist:
		rc.Title = it.ArtistName
	}
	return rc
}

var entities = map[models.ContentType]string{
	models.ContentTypeTrack:  "song",
	models.ContentTypeAlbum:  "album",
	models.ContentTypeArtist: "musicArtist",
}

func searchParams(term, entity string, limit int) url.Values {
	return url.Values{
		"term":   {term},
		"media":  {"music"},
		"entity": {entity},
		"limit":  {strconv.Itoa(limit)},
	}
}

func idAndURL(it item, typ models.ContentType) (string, string) {
	switch typ {
	case models.ContentTypeTrack:
		return strconv.FormatInt(it.TrackID, 10), it.TrackViewURL
	case models.ContentTypeAlbum:
		return strconv.FormatInt(it.CollectionID, 10), it.CollectionViewURL
	}
	return strconv.FormatInt(it.ArtistID, 10), it.ArtistLinkURL
}

// artworkUrl100 is the largest documented size; the CDN serves any size named in the path.
func artwork(it item) string {
	return strings.ReplaceAll(it.ArtworkURL100, "100x100", "600x600")
}

func (a *Adapter) albumURL(collectionID int64) *string {
	if collectionID == 0 {
		return nil
	}
	u := "https://music.apple.com/" + a.storefront + "/album/" + strconv.FormatInt(collectionID, 10)
	return &u
}
