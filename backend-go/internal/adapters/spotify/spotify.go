package spotify

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const searchLimit = 3

type image struct {
	URL string `json:"url"`
}

type artist struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Images       []image `json:"images"`
	ExternalURLs struct {
		Spotify string `json:"spotify"`
	} `json:"external_urls"`
}

type album struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Images      []image  `json:"images"`
	Artists     []artist `json:"artists"`
	ExternalIDs struct {
		UPC string `json:"upc"`
	} `json:"external_ids"`
	ExternalURLs struct {
		Spotify string `json:"spotify"`
	} `json:"external_urls"`
}

type track struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	DurationMS  int      `json:"duration_ms"`
	Artists     []artist `json:"artists"`
	Album       album    `json:"album"`
	ExternalIDs struct {
		ISRC string `json:"isrc"`
	} `json:"external_ids"`
	ExternalURLs struct {
		Spotify string `json:"spotify"`
	} `json:"external_urls"`
}

type Adapter struct {
	http         *http.Client
	apiBase      string
	tokenURL     string
	clientID     string
	clientSecret string
	tokens       *adapters.TokenSource
	log          *slog.Logger
}

var _ adapters.ServiceAdapter = (*Adapter)(nil)

func New(client *http.Client, clientID, clientSecret string, logger *slog.Logger) *Adapter {
	a := &Adapter{
		http:         client,
		apiBase:      "https://api.spotify.com/v1",
		tokenURL:     "https://accounts.spotify.com/api/token",
		clientID:     clientID,
		clientSecret: clientSecret,
		log:          logger.With("service", "spotify"),
	}
	a.tokens = &adapters.TokenSource{Fetch: a.fetchToken}
	return a
}

func (a *Adapter) fetchToken(ctx context.Context) (string, time.Duration, error) {
	form := url.Values{
		"grant_type": {"client_credentials"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", 0, err
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	req.SetBasicAuth(a.clientID, a.clientSecret)

	resp, err := a.http.Do(req)
	if err != nil {
		return "", 0, fmt.Errorf("spotify: token fetch: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", 0, &adapters.AdapterError{Service: "spotify", Message: fmt.Sprintf("token fetch failed: %d", resp.StatusCode)}
	}

	var body struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", 0, fmt.Errorf("spotify: decode token: %w", err)
	}

	if body.ExpiresIn == 0 {
		body.ExpiresIn = 3600
	}
	return body.AccessToken, time.Duration(body.ExpiresIn) * time.Second, nil
}

func (a *Adapter) ServiceID() string {
	return "spotify"
}

func (a *Adapter) Capabilities() adapters.Capabilities {
	return adapters.Capabilities{
		Track:  true,
		Album:  true,
		Artist: true,
	}
}

func (a *Adapter) get(ctx context.Context, path string, params url.Values, out any) (bool, error) {
	token, err := a.tokens.Token(ctx)
	if err != nil {
		return false, err
	}
	u := a.apiBase + path
	if q := params.Encode(); q != "" {
		u += "?" + q
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := a.http.Do(req)
	if err != nil {
		return false, fmt.Errorf("spotify: GET %s: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if resp.StatusCode == http.StatusUnauthorized {
		a.tokens.Invalidate()
	}
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		a.log.WarnContext(ctx, "request failed", "request", "GET "+path, "status_code", resp.StatusCode, "body", string(body))
		return false, &adapters.AdapterError{Service: "spotify", Message: fmt.Sprintf("GET %s: %d", path, resp.StatusCode)}
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return false, fmt.Errorf("spotify: decode %s: %w", path, err)
	}
	return true, nil
}

func (a *Adapter) resolveTrack(ctx context.Context, id string) (*models.ResolvedContent, error) {
	var track track
	found, err := a.get(ctx, "/tracks/"+url.PathEscape(id), nil, &track)
	if err != nil || !found {
		return nil, err
	}
	return &models.ResolvedContent{
		Service:     a.ServiceID(),
		ContentType: models.ContentTypeTrack,
		ID:          track.ID,
		URL:         track.ExternalURLs.Spotify,
		Title:       track.Name,
		Artists:     artistNames(track.Artists),
		Album:       adapters.NonEmpty(track.Album.Name),
		DurationMS:  &track.DurationMS,
		ISRC:        adapters.NonEmpty(track.ExternalIDs.ISRC),
		Artwork:     firstImage(track.Album.Images),
		AlbumURL:    albumURL(track.Album.ID),
	}, nil
}

func (a *Adapter) resolveAlbum(ctx context.Context, id string) (*models.ResolvedContent, error) {
	var album album
	found, err := a.get(ctx, "/albums/"+url.PathEscape(id), nil, &album)
	if err != nil || !found {
		return nil, err
	}
	return &models.ResolvedContent{
		Service:     a.ServiceID(),
		ContentType: models.ContentTypeAlbum,
		ID:          album.ID,
		URL:         album.ExternalURLs.Spotify,
		Title:       album.Name,
		Artists:     artistNames(album.Artists),
		UPC:         adapters.NonEmpty(album.ExternalIDs.UPC),
		Artwork:     firstImage(album.Images),
	}, nil
}
func (a *Adapter) resolveArtist(ctx context.Context, id string) (*models.ResolvedContent, error) {
	var artist artist
	found, err := a.get(ctx, "/artists/"+url.PathEscape(id), nil, &artist)
	if err != nil || !found {
		return nil, err
	}
	return &models.ResolvedContent{
		Service:     a.ServiceID(),
		ContentType: models.ContentTypeArtist,
		ID:          artist.ID,
		URL:         artist.ExternalURLs.Spotify,
		Title:       artist.Name,
		Artists:     append(make([]string, 0), artist.Name),
		Artwork:     firstImage(artist.Images),
	}, nil
}

func artistNames(artists []artist) []string {
	names := make([]string, 0, len(artists))
	for _, artist := range artists {
		names = append(names, artist.Name)
	}
	return names
}

func firstImage(images []image) string {
	if len(images) == 0 {
		return ""
	}
	return images[0].URL
}

func albumURL(id string) *string {
	if id == "" {
		return nil
	}
	u := "https://open.spotify.com/album/" + id
	return &u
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

type searchItem struct {
	ID           string `json:"id"`
	ExternalURLs struct {
		Spotify string `json:"spotify"`
	} `json:"external_urls"`
}

type searchPage struct {
	Items []searchItem `json:"items"`
}

func (a *Adapter) Search(ctx context.Context, meta models.ResolvedContent, target models.ContentType) ([]models.SearchHit, error) {
	if target == models.ContentTypeTrack && meta.ISRC != nil {
		hits, err := a.search(ctx, "isrc:"+*meta.ISRC, "track", models.MatchISRC)
		if err != nil || len(hits) > 0 {
			return hits, err
		}
	}
	if target == models.ContentTypeAlbum && meta.UPC != nil {
		hits, err := a.search(ctx, "upc:"+*meta.UPC, "album", models.MatchUPC)
		if err != nil || len(hits) > 0 {
			return hits, err
		}
	}

	title := stripQuotes(meta.Title)
	artistClause := ""
	if len(meta.Artists) > 0 {
		artistClause = ` artist:"` + stripQuotes(meta.Artists[0]) + `"`
	}

	switch target {
	case models.ContentTypeTrack:
		return a.search(ctx, `track:"`+title+`"`+artistClause, "track", models.MatchMetadata)
	case models.ContentTypeAlbum:
		return a.search(ctx, `album:"`+title+`"`+artistClause, "album", models.MatchMetadata)
	case models.ContentTypeArtist:
		return a.search(ctx, `artist:"`+title+`"`, "artist", models.MatchMetadata)
	}
	return nil, nil
}

func (a *Adapter) search(ctx context.Context, q, kind string, match models.MatchType) ([]models.SearchHit, error) {
	params := url.Values{
		"q":     {q},
		"type":  {kind},
		"limit": {strconv.Itoa(searchLimit)},
	}
	var resp map[string]searchPage
	found, err := a.get(ctx, "/search", params, &resp)
	if err != nil || !found {
		return nil, err
	}

	confidence := 0.0
	if match == models.MatchISRC || match == models.MatchUPC {
		confidence = 1.0
	}

	items := resp[kind+"s"].Items
	hits := make([]models.SearchHit, 0, len(items))
	for _, it := range items {
		if it.ID == "" {
			continue
		}
		hits = append(hits, models.SearchHit{
			Service:    a.ServiceID(),
			ID:         it.ID,
			URL:        it.ExternalURLs.Spotify,
			Confidence: confidence,
			Match:      match,
		})
	}
	return hits, nil
}

func stripQuotes(s string) string {
	return strings.ReplaceAll(s, `"`, "")
}
