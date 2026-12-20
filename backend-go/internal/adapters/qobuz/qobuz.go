package qobuz

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const searchLimit = 3

// Qobuz sends track and artist IDs as numbers but album IDs as strings.
type id string

func (i *id) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*i = id(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	s := n.String()
	if strings.ContainsAny(s, ".eE") {
		f, err := n.Float64()
		if err != nil {
			return err
		}
		s = strconv.FormatFloat(f, 'f', -1, 64)
	}
	*i = id(s)
	return nil
}

func (i id) valid() bool {
	return i != "" && i != "0"
}

type named struct {
	Name string `json:"name"`
}

type image struct {
	Large     string `json:"large"`
	Medium    string `json:"medium"`
	Small     string `json:"small"`
	Thumbnail string `json:"thumbnail"`
}

func (i image) best() string {
	return cmp.Or(i.Large, i.Medium, i.Small, i.Thumbnail)
}

type track struct {
	ID        id       `json:"id"`
	Title     string   `json:"title"`
	ISRC      string   `json:"isrc"`
	Duration  *float64 `json:"duration"`
	Performer named    `json:"performer"`
	Album     album    `json:"album"`
}

type album struct {
	ID     id     `json:"id"`
	Title  string `json:"title"`
	UPC    string `json:"upc"`
	Image  image  `json:"image"`
	Artist named  `json:"artist"`
}

type artist struct {
	ID    id     `json:"id"`
	Name  string `json:"name"`
	Image image  `json:"image"`
}

type searchItem struct {
	ID   id     `json:"id"`
	UPC  string `json:"upc"`
	ISRC string `json:"isrc"`
}

type itemPage struct {
	Items []searchItem `json:"items"`
}

type searchResponse struct {
	Albums  itemPage `json:"albums"`
	Tracks  itemPage `json:"tracks"`
	Artists itemPage `json:"artists"`
}

type Adapter struct {
	http    *http.Client
	apiBase string
	appID   string
	log     *slog.Logger
}

var _ adapters.ServiceAdapter = (*Adapter)(nil)

func New(client *http.Client, appID string, logger *slog.Logger) *Adapter {
	return &Adapter{
		http:    client,
		apiBase: "https://www.qobuz.com/api.json/0.2",
		appID:   appID,
		log:     logger.With("service", "qobuz"),
	}
}

func (a *Adapter) ServiceID() string {
	return "qobuz"
}

func (a *Adapter) Capabilities() adapters.Capabilities {
	return adapters.Capabilities{
		Track:  true,
		Album:  true,
		Artist: true,
	}
}

func (a *Adapter) get(ctx context.Context, path string, params url.Values, out any) (bool, error) {
	params.Set("app_id", a.appID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.apiBase+path+"?"+params.Encode(), nil)
	if err != nil {
		return false, err
	}

	resp, err := a.http.Do(req)
	if err != nil {
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err
		}
		return false, fmt.Errorf("qobuz: GET %s: %w", path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		a.log.WarnContext(ctx, "request failed", "request", "GET "+path, "status_code", resp.StatusCode, "body", string(body))
		return false, &adapters.AdapterError{Service: "qobuz", Message: fmt.Sprintf("GET %s: %d", path, resp.StatusCode)}
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return false, fmt.Errorf("qobuz: read %s: %w", path, err)
	}
	if !json.Valid(body) {
		return false, &adapters.AdapterError{Service: "qobuz", Message: fmt.Sprintf("GET %s: non-JSON response", path)}
	}
	if !bytes.HasPrefix(bytes.TrimSpace(body), []byte("{")) {
		return false, nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return false, fmt.Errorf("qobuz: decode %s: %w", path, err)
	}
	return true, nil
}

func webURL(typ models.ContentType, i id) string {
	return "https://open.qobuz.com/" + string(typ) + "/" + string(i)
}

func artistList(name string) []string {
	if name == "" {
		return nil
	}
	return []string{name}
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

func (a *Adapter) resolveTrack(ctx context.Context, trackID string) (*models.ResolvedContent, error) {
	var t track
	found, err := a.get(ctx, "/track/get", url.Values{"track_id": {trackID}}, &t)
	if err != nil || !found || !t.ID.valid() {
		return nil, err
	}

	var albumURL *string
	if t.Album.ID.valid() {
		albumURL = new(webURL(models.ContentTypeAlbum, t.Album.ID))
	}
	var durationMS *int
	if t.Duration != nil {
		durationMS = new(int(*t.Duration) * 1000)
	}
	return &models.ResolvedContent{
		Service:     a.ServiceID(),
		ContentType: models.ContentTypeTrack,
		ID:          string(t.ID),
		URL:         webURL(models.ContentTypeTrack, t.ID),
		Title:       t.Title,
		Artists:     artistList(strings.TrimSpace(cmp.Or(t.Performer.Name, t.Album.Artist.Name))),
		Album:       adapters.NonEmpty(t.Album.Title),
		DurationMS:  durationMS,
		ISRC:        adapters.NonEmpty(t.ISRC),
		Artwork:     t.Album.Image.best(),
		AlbumURL:    albumURL,
	}, nil
}

func (a *Adapter) resolveAlbum(ctx context.Context, albumID string) (*models.ResolvedContent, error) {
	var al album
	found, err := a.get(ctx, "/album/get", url.Values{"album_id": {albumID}}, &al)
	if err != nil || !found || !al.ID.valid() {
		return nil, err
	}
	return &models.ResolvedContent{
		Service:     a.ServiceID(),
		ContentType: models.ContentTypeAlbum,
		ID:          string(al.ID),
		URL:         webURL(models.ContentTypeAlbum, al.ID),
		Title:       al.Title,
		Artists:     artistList(strings.TrimSpace(al.Artist.Name)),
		UPC:         adapters.NonEmpty(al.UPC),
		Artwork:     al.Image.best(),
	}, nil
}

func (a *Adapter) resolveArtist(ctx context.Context, artistID string) (*models.ResolvedContent, error) {
	var ar artist
	found, err := a.get(ctx, "/artist/get", url.Values{"artist_id": {artistID}}, &ar)
	if err != nil || !found || !ar.ID.valid() {
		return nil, err
	}
	return &models.ResolvedContent{
		Service:     a.ServiceID(),
		ContentType: models.ContentTypeArtist,
		ID:          string(ar.ID),
		URL:         webURL(models.ContentTypeArtist, ar.ID),
		Title:       ar.Name,
		Artists:     artistList(ar.Name),
		Artwork:     ar.Image.best(),
	}, nil
}

func (a *Adapter) Search(ctx context.Context, meta models.ResolvedContent, target models.ContentType) ([]models.SearchHit, error) {
	switch target {
	case models.ContentTypeTrack, models.ContentTypeAlbum, models.ContentTypeArtist:
	default:
		return nil, nil
	}

	if target == models.ContentTypeAlbum && meta.UPC != nil && *meta.UPC != "" {
		resp, err := a.catalogSearch(ctx, *meta.UPC)
		if err != nil {
			return nil, err
		}
		for _, it := range resp.Albums.Items {
			if it.UPC == *meta.UPC && it.ID.valid() {
				return []models.SearchHit{a.hit(target, it.ID, 1.0, models.MatchUPC)}, nil
			}
		}
	}

	if target == models.ContentTypeTrack && meta.ISRC != nil && *meta.ISRC != "" {
		resp, err := a.catalogSearch(ctx, *meta.ISRC)
		if err != nil {
			return nil, err
		}
		for _, it := range resp.Tracks.Items {
			if strings.EqualFold(it.ISRC, *meta.ISRC) && it.ID.valid() {
				return []models.SearchHit{a.hit(target, it.ID, 1.0, models.MatchISRC)}, nil
			}
		}
	}

	query := meta.Title
	if target != models.ContentTypeArtist && len(meta.Artists) > 0 {
		query += " " + meta.Artists[0]
	}
	resp, err := a.catalogSearch(ctx, query)
	if err != nil {
		return nil, err
	}

	var items []searchItem
	switch target {
	case models.ContentTypeTrack:
		items = resp.Tracks.Items
	case models.ContentTypeAlbum:
		items = resp.Albums.Items
	case models.ContentTypeArtist:
		items = resp.Artists.Items
	}
	items = items[:min(len(items), searchLimit)]

	hits := make([]models.SearchHit, 0, len(items))
	for _, it := range items {
		if it.ID.valid() {
			hits = append(hits, a.hit(target, it.ID, 0.0, models.MatchMetadata))
		}
	}
	return hits, nil
}

func (a *Adapter) catalogSearch(ctx context.Context, query string) (searchResponse, error) {
	var resp searchResponse
	params := url.Values{"query": {query}, "limit": {strconv.Itoa(searchLimit)}}
	if _, err := a.get(ctx, "/catalog/search", params, &resp); err != nil {
		return searchResponse{}, err
	}
	return resp, nil
}

func (a *Adapter) hit(typ models.ContentType, i id, confidence float64, match models.MatchType) models.SearchHit {
	return models.SearchHit{
		Service:    a.ServiceID(),
		ID:         string(i),
		URL:        webURL(typ, i),
		Confidence: confidence,
		Match:      match,
	}
}
