package tidal

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const searchLimit = 3

var durationRegex = regexp.MustCompile(`^PT(?:(\d+)H)?(?:(\d+)M)?(?:(\d+(?:\.\d+)?)S)?$`)

type Adapter struct {
	http         *http.Client
	apiBase      string
	tokenURL     string
	clientID     string
	clientSecret string
	country      string
	mu           sync.Mutex
	tokens       *adapters.TokenSource
}

var _ adapters.ServiceAdapter = (*Adapter)(nil)

func New(client *http.Client, clientId, clientSecret, country string) *Adapter {
	country = strings.ToUpper(strings.TrimSpace(country))
	if country == "" {
		country = "DE"
	}
	a := &Adapter{
		http:         client,
		apiBase:      "https://openapi.tidal.com/v2",
		tokenURL:     "https://auth.tidal.com/v1/oauth2/token",
		clientID:     clientId,
		clientSecret: clientSecret,
		country:      country,
	}
	a.tokens = &adapters.TokenSource{Fetch: a.fetchToken}
	return a
}

func (a *Adapter) fetchToken(ctx context.Context) (string, time.Duration, error) {
	form := url.Values{
		"client_id":     {a.clientID},
		"client_secret": {a.clientSecret},
		"grant_type":    {"client_credentials"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := a.http.Do(req)
	if err != nil {
		return "", 0, fmt.Errorf("tidal: token fetch: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", 0, &adapters.AdapterError{Service: "tidal", Message: fmt.Sprintf("token fetch failed: %d", resp.StatusCode)}
	}
	var body struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", 0, fmt.Errorf("tidal: decode token: %w", err)
	}
	if body.ExpiresIn == 0 {
		body.ExpiresIn = 3600
	}
	return body.AccessToken, time.Duration(body.ExpiresIn) * time.Second, nil
}

func (a *Adapter) ServiceID() string { return "tidal" }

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

	query := url.Values{"countryCode": {a.country}}
	maps.Copy(query, params)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.apiBase+"?"+query.Encode(), nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := a.http.Do(req)
	if err != nil {
		return false, fmt.Errorf("tidal: GET %s: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if resp.StatusCode == http.StatusUnauthorized {
		a.tokens.Invalidate()
	}
	if resp.StatusCode >= 400 {
		return false, &adapters.AdapterError{Service: "tidal", Message: fmt.Sprintf("GET %s: %d", path, resp.StatusCode)}
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return false, fmt.Errorf("tidal: decode %s: %w", path, err)
	}
	return true, nil
}

type tidalArtworkFile struct {
	Href string `json:"href"`
	Meta struct {
		Width int `json:"width"`
	} `json:"meta"`
}

type tidalAttributes struct {
	Title     string             `json:"title"`
	Name      string             `json:"name"`
	ISRC      string             `json:"isrc"`
	BarcodeID string             `json:"barcode_id"`
	Duration  string             `json:"duration"`
	Files     []tidalArtworkFile `json:"files"`
}
type tidalResource struct {
	jsonAPIRef
	Attributes    tidalAttributes `json:"attributes"`
	Relationships relationships   `json:"relationships"`
}

type tidalSingleDoc struct {
	Data     *tidalResource  `json:"data"`
	Included []tidalResource `json:"included"`
}

type tidalListDoc struct {
	Data []tidalResource `json:"data"`
}
type resourceKey struct {
	typ string
	id  string
}

type includedIndex map[resourceKey]tidalResource

func indexIncluded(included []tidalResource) includedIndex {
	idx := make(includedIndex, len(included))
	for _, r := range included {
		idx[resourceKey{r.Type, r.ID}] = r
	}
	return idx
}

type jsonAPIRef struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type jsonAPIRelationship struct {
	Data []jsonAPIRef `json:"data"`
}

type relationships map[string]jsonAPIRelationship

func metadataQuery(meta models.ResolvedContent) string {
	artists := ""
	if len(meta.Artists) > 0 {
		artists = meta.Artists[0]
	}
	return strings.TrimSpace(artists + " " + meta.Title)
}

func joinArtists(rels relationships, included includedIndex) []string {
	var names []string
	for _, ref := range rels["artists"].Data {
		artists, ok := included[resourceKey{"artists", ref.ID}]
		if !ok || artists.Attributes.Name == "" {
			continue
		}
		names = append(names, artists.Attributes.Name)
	}
	return names
}

func firstAlbumTitle(rels relationships, included includedIndex) *string {
	refs := rels["albums"].Data
	if len(refs) == 0 {
		return nil
	}
	album, ok := included[resourceKey{"albums", refs[0].ID}]
	if !ok {
		return nil
	}
	return adapters.NonEmpty(album.Attributes.Title)
}

func firstAlbumURL(rels relationships) *string {
	refs := rels["albums"].Data
	if len(refs) == 0 {
		return nil
	}
	u := "https://tidal.com/album/" + refs[0].ID
	return &u
}

func trackCoverArt(rels relationships, included includedIndex) string {
	for _, ref := range rels["albums"].Data {
		album, ok := included[resourceKey{"albums", ref.ID}]
		if !ok {
			continue
		}
		if href := pickCoverArt(album.Relationships, included); href != "" {
			return href
		}
	}
	return ""
}

func pickCoverArt(rels relationships, included includedIndex) string {
	for _, ref := range rels["coverArt"].Data {
		artwork, ok := included[resourceKey{"artworks", ref.ID}]
		if !ok || len(artwork.Attributes.Files) == 0 {
			continue
		}
		target := artwork.Attributes.Files[0]
		for _, f := range artwork.Attributes.Files {
			if f.Meta.Width == 640 || f.Meta.Width == 750 {
				target = f
				break
			}
		}
		if target.Href != "" {
			return target.Href
		}
	}
	return ""
}

func (a *Adapter) getResource(ctx context.Context, path, include string) (*tidalSingleDoc, error) {
	var params url.Values
	if include != "" {
		params = url.Values{"include": {include}}
	}
	var doc tidalSingleDoc
	found, err := a.get(ctx, path, params, &doc)
	if err != nil {
		return nil, err
	}
	if !found || doc.Data == nil {
		return nil, nil
	}
	return &doc, nil
}

func (a *Adapter) resolveTrack(ctx context.Context, id string) (*models.ResolvedContent, error) {
	doc, err := a.getResource(ctx, "/tracks/"+url.PathEscape(id), "artists,albums.coverArt")
	if err != nil || doc == nil {
		return nil, err
	}
	obj := doc.Data
	included := indexIncluded(doc.Included)
	return &models.ResolvedContent{
		Service:     a.ServiceID(),
		ContentType: models.ContentTypeTrack,
		ID:          obj.ID,
		URL:         "https://tidal.com/track/" + obj.ID,
		Title:       obj.Attributes.Title,
		Artists:     joinArtists(obj.Relationships, included),
		Album:       firstAlbumTitle(obj.Relationships, included),
		DurationMS:  iso8601ToMS(obj.Attributes.Duration),
		ISRC:        adapters.NonEmpty(obj.Attributes.ISRC),
		Artwork:     trackCoverArt(obj.Relationships, included),
		AlbumURL:    firstAlbumURL(obj.Relationships),
	}, nil
}

func (a *Adapter) resolveAlbum(ctx context.Context, id string) (*models.ResolvedContent, error) {
	doc, err := a.getResource(ctx, "/albums/"+url.PathEscape(id), "artists,coverArt")
	if err != nil || doc == nil {
		return nil, err
	}
	obj := doc.Data
	included := indexIncluded(doc.Included)
	return &models.ResolvedContent{
		Service:     a.ServiceID(),
		ContentType: models.ContentTypeAlbum,
		ID:          obj.ID,
		URL:         "https://tidal.com/album/" + obj.ID,
		Title:       obj.Attributes.Title,
		Artists:     joinArtists(obj.Relationships, included),
		UPC:         adapters.NonEmpty(obj.Attributes.BarcodeID),
		Artwork:     pickCoverArt(obj.Relationships, included),
	}, nil
}

func (a *Adapter) resolveArtists(ctx context.Context, id string) (*models.ResolvedContent, error) {
	doc, err := a.getResource(ctx, "/artists/"+url.PathEscape(id), "")
	if err != nil || doc == nil {
		return nil, err
	}
	obj := doc.Data
	name := obj.Attributes.Name
	artists := []string{}
	if name != "" {
		artists = append(artists, name)
	}
	return &models.ResolvedContent{
		Service:     a.ServiceID(),
		ContentType: models.ContentTypeArtist,
		ID:          obj.ID,
		URL:         "https://tidal.com/artists/" + obj.ID,
		Title:       name,
		Artists:     artists,
	}, nil
}

func (a *Adapter) Resolve(ctx context.Context, parsed adapters.ParsedURL) (*models.ResolvedContent, error) {
	switch parsed.Type {
	case models.ContentTypeTrack:
		return a.resolveTrack(ctx, parsed.ID)
	case models.ContentTypeAlbum:
		return a.resolveAlbum(ctx, parsed.ID)
	case models.ContentTypeArtist:
		return a.resolveArtists(ctx, parsed.ID)
	}
	return nil, nil
}

func (a *Adapter) Search(ctx context.Context, meta models.ResolvedContent, target models.ContentType) ([]models.SearchHit, error) {
	if target == models.ContentTypeTrack && meta.ISRC != nil {
		hits, err := a.searchByCode(ctx, "/tracks", "filter[isrc]", *meta.ISRC, "track", models.MatchISRC)
		if err != nil {
			return nil, err
		}
		if len(hits) > 0 {
			return hits, nil
		}
	}
	if target == models.ContentTypeAlbum && meta.UPC != nil {
		hits, err := a.searchByCode(ctx, "/albums", "filter[barcodeID]", *meta.UPC, "album", models.MatchUPC)
		if err != nil {
			return nil, err
		}
		if len(hits) > 0 {
			return hits, nil
		}
	}

	switch target {
	case models.ContentTypeTrack:
		return a.searchMetadata(ctx, metadataQuery(meta), "tracks")
	case models.ContentTypeAlbum:
		return a.searchMetadata(ctx, metadataQuery(meta), "albums")
	case models.ContentTypeArtist:
		return a.searchMetadata(ctx, metadataQuery(meta), "artists")
	}
	return nil, nil
}

func (a *Adapter) searchByCode(ctx context.Context, path, filter, code, urlKind string, match models.MatchType) ([]models.SearchHit, error) {
	var doc tidalListDoc
	found, err := a.get(ctx, path, url.Values{filter: {code}}, &doc)
	if err != nil || !found {
		return nil, err
	}
	return a.hits(doc.Data, urlKind, 1.0, match), nil
}

func (a *Adapter) searchMetadata(ctx context.Context, query, kind string) ([]models.SearchHit, error) {
	if query == "" {
		return nil, nil
	}
	var doc tidalListDoc
	found, err := a.get(ctx, "/searchResults/"+url.PathEscape(query)+"/relationships/"+kind, nil, &doc)
	if err != nil || !found {
		return nil, err
	}
	return a.hits(doc.Data, strings.TrimSuffix(kind, "s"), 0, models.MatchMetadata), nil
}

func (a *Adapter) hits(items []tidalResource, urlKind string, confidence float64, match models.MatchType) []models.SearchHit {
	items = items[:min(len(items), searchLimit)]
	hits := make([]models.SearchHit, 0, len(items))
	for _, item := range items {
		hits = append(hits, models.SearchHit{
			Service:    a.ServiceID(),
			ID:         item.ID,
			URL:        "https://tidal.com/" + urlKind + "/" + item.ID,
			Confidence: confidence,
			Match:      match,
		})
	}
	return hits
}

func iso8601ToMS(duration string) *int {
	m := durationRegex.FindStringSubmatch(duration)
	if m == nil || (m[1] == "" && m[2] == "" && m[3] == "") {
		return nil
	}
	hours, _ := strconv.Atoi(m[1])
	minutes, _ := strconv.Atoi(m[2])
	seconds, _ := strconv.ParseFloat(m[3], 64)
	ms := int((float64(hours*3600+minutes*60) + seconds) * 1000)
	return &ms
}
