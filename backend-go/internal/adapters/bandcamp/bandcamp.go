package bandcamp

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
	"github.com/paul-wtf/linkhop/backend-go/internal/urlparser"
)

const (
	searchEndpoint = "https://bandcamp.com/api/fuzzysearch/2/app_autocomplete"
	searchLimit    = 3
	maxPageBytes   = 4 << 20
)

var (
	ldJSONRegex = regexp.MustCompile(`(?is)<script[^>]+type=["']application/ld\+json["'][^>]*>(.*?)</script>`)
	// The digit caps keep the millisecond total inside int64.
	durationRegex = regexp.MustCompile(`^P(?:T)?(?:(\d{1,6})H)?(?:(\d{1,6})M)?(?:(\d{1,6})S)?$`)
	bandDataRegex = regexp.MustCompile(`data-band="([^"]*)"`)
	ogImageRegex  = regexp.MustCompile(`<meta\s+property="og:image"\s+content="([^"]*)"`)
)

var typeCode = map[models.ContentType]string{
	models.ContentTypeTrack:  "t",
	models.ContentTypeAlbum:  "a",
	models.ContentTypeArtist: "b",
}

type Adapter struct {
	http     *http.Client
	pageHTTP *http.Client
	log      *slog.Logger
}

type linkedData struct {
	Type     json.RawMessage `json:"@type"`
	Name     json.RawMessage `json:"name"`
	Image    json.RawMessage `json:"image"`
	Duration json.RawMessage `json:"duration"`
	ByArtist json.RawMessage `json:"byArtist"`
	InAlbum  json.RawMessage `json:"inAlbum"`
}

var _ adapters.ServiceAdapter = (*Adapter)(nil)

func New(client *http.Client, logger *slog.Logger) *Adapter {
	pageClient := *client
	// Custom-domain pages answer with a redirect; the redirect response itself is used, not its target.
	pageClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Adapter{
		http:     client,
		pageHTTP: &pageClient,
		log:      logger.With("service", "bandcamp"),
	}
}

func (a *Adapter) ServiceID() string {
	return "bandcamp"
}

func (a *Adapter) Capabilities() adapters.Capabilities {
	return adapters.Capabilities{
		Track:  true,
		Album:  true,
		Artist: true,
	}
}

func (a *Adapter) Resolve(ctx context.Context, parsed adapters.ParsedURL) (*models.ResolvedContent, error) {
	pageURL, ok := bandcampURL(parsed)
	if !ok {
		return nil, nil
	}

	doc, found, err := a.fetchPage(ctx, pageURL)
	if err != nil || !found {
		return nil, err
	}

	ld := extractLinkedData(doc)
	if ld == nil {
		if parsed.Type == models.ContentTypeArtist {
			return a.artistFromBandData(parsed, pageURL, doc), nil
		}
		return nil, nil
	}

	title := strings.TrimSpace(text(ld.Name))
	if title == "" {
		return nil, nil
	}

	content := &models.ResolvedContent{
		Service:     a.ServiceID(),
		ContentType: parsed.Type,
		ID:          parsed.ID,
		URL:         pageURL,
		Title:       title,
		Artwork:     text(ld.Image),
	}

	if parsed.Type == models.ContentTypeArtist {
		content.Artists = []string{title}
		return content, nil
	}

	if name := strings.TrimSpace(text(field(ld.ByArtist, "name"))); name != "" {
		content.Artists = []string{name}
	}

	if parsed.Type == models.ContentTypeTrack {
		content.Album = adapters.NonEmpty(strings.TrimSpace(text(field(ld.InAlbum, "name"))))
		content.AlbumURL = adapters.NonEmpty(text(field(ld.InAlbum, "@id")))
		content.DurationMS = parseDurationMS(text(ld.Duration))
	}
	return content, nil
}

// Artist pages carry no ld+json; og:title can read "Merch from <name>", so the name comes from data-band.
func (a *Adapter) artistFromBandData(parsed adapters.ParsedURL, pageURL, doc string) *models.ResolvedContent {
	m := bandDataRegex.FindStringSubmatch(doc)
	if m == nil {
		return nil
	}
	var band struct {
		Name string `json:"name"`
	}
	if json.Unmarshal([]byte(html.UnescapeString(m[1])), &band) != nil {
		return nil
	}
	name := strings.TrimSpace(band.Name)
	if name == "" {
		return nil
	}
	artwork := ""
	if m := ogImageRegex.FindStringSubmatch(doc); m != nil {
		artwork = html.UnescapeString(m[1])
	}
	return &models.ResolvedContent{
		Service:     a.ServiceID(),
		ContentType: models.ContentTypeArtist,
		ID:          parsed.ID,
		URL:         pageURL,
		Title:       name,
		Artists:     []string{name},
		Artwork:     artwork,
	}
}

func (a *Adapter) fetchPage(ctx context.Context, pageURL string) (string, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return "", false, err
	}

	resp, err := a.pageHTTP.Do(req)
	if err != nil {
		return "", false, &adapters.AdapterError{Service: a.ServiceID(), Message: fmt.Sprintf("GET %s: %v", pageURL, err)}
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return "", false, nil
	}
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		a.log.WarnContext(ctx, "request failed", "request", "GET "+pageURL, "status_code", resp.StatusCode, "body", string(body))
		return "", false, &adapters.AdapterError{Service: a.ServiceID(), Message: fmt.Sprintf("GET %s: %d", pageURL, resp.StatusCode)}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes+1))
	if err != nil {
		return "", false, &adapters.AdapterError{Service: a.ServiceID(), Message: fmt.Sprintf("GET %s: %v", pageURL, err)}
	}
	if len(body) > maxPageBytes {
		return "", false, &adapters.AdapterError{Service: a.ServiceID(), Message: fmt.Sprintf("GET %s: page larger than %d bytes", pageURL, maxPageBytes)}
	}
	return string(body), true, nil
}

func (a *Adapter) Search(ctx context.Context, meta models.ResolvedContent, target models.ContentType) ([]models.SearchHit, error) {
	code, ok := typeCode[target]
	if !ok {
		return nil, nil
	}

	query := meta.Title
	if target != models.ContentTypeArtist && len(meta.Artists) > 0 {
		query += " " + meta.Artists[0]
	}

	results, err := a.searchResults(ctx, query)
	if err != nil {
		return nil, err
	}

	hits := make([]models.SearchHit, 0, searchLimit)
	for _, raw := range results {
		item, _ := raw.(map[string]any)
		if item["type"] != code {
			continue
		}
		itemURL, ok := item["url"].(string)
		if !ok {
			continue
		}
		// Fuzzysearch prefixes track and album URLs with their host a second time.
		if i := strings.LastIndex(itemURL, "https://"); i > 0 {
			itemURL = itemURL[i:]
		}
		u, err := url.Parse(itemURL)
		if err != nil {
			continue
		}
		if host, ok := urlparser.ASCIIHostname(u); !ok || !strings.HasSuffix(host, ".bandcamp.com") {
			continue
		}
		parsed, err := urlparser.Parse(itemURL)
		if err != nil || parsed.Service != a.ServiceID() || parsed.Type != target {
			continue
		}
		hits = append(hits, models.SearchHit{
			Service:    a.ServiceID(),
			ID:         parsed.ID,
			URL:        itemURL,
			Confidence: 0.0,
			Match:      models.MatchMetadata,
		})
		if len(hits) >= searchLimit {
			break
		}
	}
	return hits, nil
}

func (a *Adapter) searchResults(ctx context.Context, query string) ([]any, error) {
	params := url.Values{"q": {query}, "param_with_locations": {"true"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, searchEndpoint+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}

	resp, err := a.http.Do(req)
	if err != nil {
		return nil, &adapters.AdapterError{Service: a.ServiceID(), Message: fmt.Sprintf("search failed: %v", err)}
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		a.log.WarnContext(ctx, "request failed", "request", "GET "+searchEndpoint, "status_code", resp.StatusCode, "body", string(body))
		return nil, &adapters.AdapterError{Service: a.ServiceID(), Message: fmt.Sprintf("search HTTP %d", resp.StatusCode)}
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, &adapters.AdapterError{Service: a.ServiceID(), Message: fmt.Sprintf("search failed: %v", err)}
	}
	var data any
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, &adapters.AdapterError{Service: a.ServiceID(), Message: "search returned non-JSON"}
	}
	obj, _ := data.(map[string]any)
	results, _ := obj["results"].([]any)
	return results, nil
}

func bandcampURL(parsed adapters.ParsedURL) (string, bool) {
	parts := strings.Split(parsed.ID, "/")
	if slices.Contains(parts, "") {
		return "", false
	}
	switch {
	case parsed.Type == models.ContentTypeArtist && len(parts) == 1:
		return "https://" + parts[0] + ".bandcamp.com", true
	case (parsed.Type == models.ContentTypeTrack || parsed.Type == models.ContentTypeAlbum) &&
		len(parts) == 3 && parts[1] == string(parsed.Type):
		return "https://" + parts[0] + ".bandcamp.com/" + parts[1] + "/" + parts[2], true
	}
	return "", false
}

func extractLinkedData(html string) *linkedData {
	for _, m := range ldJSONRegex.FindAllStringSubmatch(html, -1) {
		var ld linkedData
		if err := json.Unmarshal([]byte(m[1]), &ld); err != nil {
			continue
		}
		switch text(ld.Type) {
		case "MusicRecording", "MusicAlbum", "MusicGroup":
			return &ld
		}
	}
	return nil
}

func parseDurationMS(raw string) *int {
	m := durationRegex.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return nil
	}
	var seconds int
	for i, unit := range []int{3600, 60, 1} {
		if m[i+1] == "" {
			continue
		}
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return nil
		}
		seconds += n * unit
	}
	if seconds <= 0 {
		return nil
	}
	return new(seconds * 1000)
}

func text(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

func field(raw json.RawMessage, key string) json.RawMessage {
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return nil
	}
	return obj[key]
}
