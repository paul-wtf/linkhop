package deezer

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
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
	codeNoData  = 800
	searchLimit = 3
)

type searchItem struct {
	ID   int    `json:"id"`
	Link string `json:"link"`
}

type Adapter struct {
	http    *http.Client
	apiBase string
	log     *slog.Logger
}

type apiError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	Code    int    `json:"code"`
}

// requestError keeps what get saw, so a playlist lookup can treat every Deezer refusal as not found; status is 0 for an error payload.
type requestError struct {
	*adapters.AdapterError
	status int
}

func (e *requestError) Unwrap() error { return e.AdapterError }

type track struct {
	ID       int    `json:"id"`
	Link     string `json:"link"`
	Title    string `json:"title"`
	Artist   artist `json:"artist"`
	Album    album  `json:"album"`
	Duration *int   `json:"duration"`
	ISRC     string `json:"isrc"`
}

type album struct {
	ID      int    `json:"id"`
	Link    string `json:"link"`
	Title   string `json:"title"`
	Artist  artist `json:"artist"`
	UPC     string `json:"upc"`
	CoverXL string `json:"cover_xl"`
}

type artist struct {
	ID        int    `json:"id"`
	Link      string `json:"link"`
	Name      string `json:"name"`
	PictureXL string `json:"picture_xl"`
}

type dataPage[T any] struct {
	Data []T `json:"data"`
}

var _ adapters.ServiceAdapter = (*Adapter)(nil)
var _ adapters.TextSearcher = (*Adapter)(nil)

func New(client *http.Client, logger *slog.Logger) *Adapter {
	a := &Adapter{
		http:    client,
		apiBase: "https://api.deezer.com",
		log:     logger.With("service", "deezer"),
	}
	return a
}

func (a *Adapter) ServiceID() string {
	return "deezer"
}

func (a *Adapter) Capabilities() adapters.Capabilities {
	return adapters.Capabilities{
		Track:  true,
		Album:  true,
		Artist: true,
	}
}

func (a *Adapter) get(ctx context.Context, path string, params url.Values, out any) (bool, error) {
	u := a.apiBase + path
	if q := params.Encode(); q != "" {
		u += "?" + q
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return false, err
	}

	resp, err := a.http.Do(req)
	if err != nil {
		return false, fmt.Errorf("deezer: GET %s: %w", path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		a.log.WarnContext(ctx, "request failed", "request", "GET "+path, "status_code", resp.StatusCode, "body", string(body))
		return false, &requestError{
			AdapterError: &adapters.AdapterError{Service: "deezer", Message: fmt.Sprintf("GET %s: %d", path, resp.StatusCode)},
			status:       resp.StatusCode,
		}
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return false, fmt.Errorf("deezer: read %s: %w", path, err)
	}

	var envelope struct {
		Error *apiError `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return false, fmt.Errorf("deezer: decode %s: %w", path, err)
	}
	if e := envelope.Error; e != nil {
		if e.Code == codeNoData {
			return false, nil
		}
		a.log.WarnContext(ctx, "request failed", "request", "GET "+path, "error_code", e.Code, "error_type", e.Type, "message", e.Message)
		msg := strings.TrimSpace(fmt.Sprintf("GET %s: error %d %s", path, e.Code, e.Message))
		return false, &requestError{AdapterError: &adapters.AdapterError{Service: "deezer", Message: msg}}
	}

	if err := json.Unmarshal(body, out); err != nil {
		return false, fmt.Errorf("deezer: decode %s: %w", path, err)
	}

	return true, nil
}

func (a *Adapter) resolveTrack(ctx context.Context, id string) (*models.ResolvedContent, error) {
	var track track
	found, err := a.get(ctx, "/track/"+url.PathEscape(id), nil, &track)
	if err != nil || !found {
		return nil, err
	}
	return &models.ResolvedContent{
		Service:     a.ServiceID(),
		ContentType: models.ContentTypeTrack,
		ID:          strconv.Itoa(track.ID),
		URL:         track.Link,
		Title:       track.Title,
		Artists:     []string{track.Artist.Name},
		Album:       adapters.NonEmpty(track.Album.Title),
		DurationMS:  secondsToMS(track.Duration),
		ISRC:        adapters.NonEmpty(track.ISRC),
		Artwork:     track.Album.CoverXL,
		AlbumURL:    albumURL(track.Album.ID),
	}, nil
}

func (a *Adapter) resolveAlbum(ctx context.Context, id string) (*models.ResolvedContent, error) {
	var album album
	found, err := a.get(ctx, "/album/"+url.PathEscape(id), nil, &album)
	if err != nil || !found {
		return nil, err
	}
	return &models.ResolvedContent{
		Service:     a.ServiceID(),
		ContentType: models.ContentTypeAlbum,
		ID:          strconv.Itoa(album.ID),
		URL:         album.Link,
		Title:       album.Title,
		Artists:     []string{album.Artist.Name},
		UPC:         adapters.NonEmpty(album.UPC),
		Artwork:     album.CoverXL,
	}, nil
}

func (a *Adapter) resolveArtist(ctx context.Context, id string) (*models.ResolvedContent, error) {
	var artist artist
	found, err := a.get(ctx, "/artist/"+url.PathEscape(id), nil, &artist)
	if err != nil || !found {
		return nil, err
	}
	return &models.ResolvedContent{
		Service:     a.ServiceID(),
		ContentType: models.ContentTypeArtist,
		ID:          strconv.Itoa(artist.ID),
		URL:         artist.Link,
		Title:       artist.Name,
		Artists:     []string{artist.Name},
		Artwork:     artist.PictureXL,
	}, nil
}

func (a *Adapter) Resolve(ctx context.Context, parsed adapters.ParsedURL) (*models.ResolvedContent, error) {
	switch parsed.Type {
	case models.ContentTypeTrack:
		return a.resolveTrack(ctx, parsed.ID)
	case models.ContentTypeAlbum:
		return a.resolveAlbum(ctx, parsed.ID)
	case models.ContentTypeArtist:
		return a.resolveArtist(ctx, parsed.ID)
	}
	return nil, nil
}

func (a *Adapter) Search(ctx context.Context, meta models.ResolvedContent, target models.ContentType) ([]models.SearchHit, error) {
	if target == models.ContentTypeTrack && meta.ISRC != nil && *meta.ISRC != "" {
		hits, err := a.searchByCode(ctx, "/track/isrc:"+url.PathEscape(*meta.ISRC), models.MatchISRC)
		if err != nil || len(hits) > 0 {
			return hits, err
		}
	}
	if target == models.ContentTypeAlbum && meta.UPC != nil && *meta.UPC != "" {
		hits, err := a.searchByCode(ctx, "/album/upc:"+url.PathEscape(*meta.UPC), models.MatchUPC)
		if err != nil || len(hits) > 0 {
			return hits, err
		}
	}

	title := adapters.StripQuotes(meta.Title)
	artistClause := ""
	if len(meta.Artists) > 0 {
		artistClause = ` artist:"` + adapters.StripQuotes(meta.Artists[0]) + `"`
	}

	switch target {
	case models.ContentTypeTrack:
		return a.searchMetadata(ctx, "/search/track", `track:"`+title+`"`+artistClause)
	case models.ContentTypeAlbum:
		return a.searchMetadata(ctx, "/search/album", `album:"`+title+`"`+artistClause)
	case models.ContentTypeArtist:
		return a.searchMetadata(ctx, "/search/artist", title)
	}
	return nil, nil
}

func (a *Adapter) searchByCode(ctx context.Context, path string, match models.MatchType) ([]models.SearchHit, error) {
	var item searchItem
	found, err := a.get(ctx, path, nil, &item)
	if err != nil || !found {
		return nil, err
	}
	return []models.SearchHit{{
		Service:    a.ServiceID(),
		ID:         strconv.Itoa(item.ID),
		URL:        item.Link,
		Confidence: 1.0,
		Match:      match,
	}}, nil
}

func (a *Adapter) searchMetadata(ctx context.Context, path, q string) ([]models.SearchHit, error) {
	var resp dataPage[searchItem]
	found, err := a.get(ctx, path, url.Values{"q": {q}}, &resp)
	if err != nil || !found {
		return nil, err
	}
	items := resp.Data[:min(len(resp.Data), searchLimit)]
	hits := make([]models.SearchHit, 0, len(items))
	for _, it := range items {
		hits = append(hits, models.SearchHit{
			Service:    a.ServiceID(),
			ID:         strconv.Itoa(it.ID),
			URL:        it.Link,
			Confidence: 0.0,
			Match:      models.MatchMetadata,
		})
	}
	return hits, nil
}

func (a *Adapter) TextSearch(ctx context.Context, query string) ([]models.ResolvedContent, error) {
	var tracks, albums, artists []models.ResolvedContent
	g, gctx := errgroup.WithContext(ctx)

	g.Go(func() error {
		var page dataPage[track]
		found, err := a.get(gctx, "/search/track", url.Values{"q": {query}, "limit": {"4"}}, &page)
		if err != nil || !found {
			return err
		}
		tracks = make([]models.ResolvedContent, 0, len(page.Data))
		for _, it := range page.Data {
			tracks = append(tracks, models.ResolvedContent{
				Service:     a.ServiceID(),
				ContentType: models.ContentTypeTrack,
				ID:          strconv.Itoa(it.ID),
				URL:         it.Link,
				Title:       it.Title,
				Artists:     []string{it.Artist.Name},
				Album:       adapters.NonEmpty(it.Album.Title),
				Artwork:     it.Album.CoverXL,
			})
		}
		return nil
	})

	g.Go(func() error {
		var page dataPage[album]
		found, err := a.get(gctx, "/search/album", url.Values{"q": {query}, "limit": {"3"}}, &page)
		if err != nil || !found {
			return err
		}
		albums = make([]models.ResolvedContent, 0, len(page.Data))
		for _, it := range page.Data {
			albums = append(albums, models.ResolvedContent{
				Service:     a.ServiceID(),
				ContentType: models.ContentTypeAlbum,
				ID:          strconv.Itoa(it.ID),
				URL:         it.Link,
				Title:       it.Title,
				Artists:     []string{it.Artist.Name},
				Artwork:     it.CoverXL,
			})
		}
		return nil
	})

	g.Go(func() error {
		var page dataPage[artist]
		found, err := a.get(gctx, "/search/artist", url.Values{"q": {query}, "limit": {"2"}}, &page)
		if err != nil || !found {
			return err
		}
		artists = make([]models.ResolvedContent, 0, len(page.Data))
		for _, it := range page.Data {
			artists = append(artists, models.ResolvedContent{
				Service:     a.ServiceID(),
				ContentType: models.ContentTypeArtist,
				ID:          strconv.Itoa(it.ID),
				URL:         it.Link,
				Title:       it.Name,
				Artists:     []string{it.Name},
				Artwork:     it.PictureXL,
			})
		}
		return nil
	})

	if err := g.Wait(); err != nil {
		return nil, err
	}
	return slices.Concat(tracks, albums, artists), nil
}

func albumURL(id int) *string {
	if id == 0 {
		return nil
	}
	u := "https://www.deezer.com/album/" + strconv.Itoa(id)
	return &u
}

func secondsToMS(seconds *int) *int {
	if seconds == nil {
		return nil
	}

	return new(*seconds * 1000)
}
