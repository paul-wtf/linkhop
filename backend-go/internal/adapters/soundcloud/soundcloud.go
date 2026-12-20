package soundcloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
	"github.com/paul-wtf/linkhop/backend-go/internal/urlparser"
)

const (
	searchLimit  = 3
	logBodyLimit = 500
)

var searchPath = map[models.ContentType]string{
	models.ContentTypeTrack:  "/search/tracks",
	models.ContentTypeAlbum:  "/search/playlists",
	models.ContentTypeArtist: "/search/users",
}

type Adapter struct {
	http      *http.Client
	clientID  string
	oembedURL string
	apiBase   string
	log       *slog.Logger
}

type oembed struct {
	Title        string `json:"title"`
	AuthorName   string `json:"author_name"`
	ThumbnailURL string `json:"thumbnail_url"`
}

var _ adapters.ServiceAdapter = (*Adapter)(nil)

func New(client *http.Client, clientID string, logger *slog.Logger) *Adapter {
	return &Adapter{
		http:      client,
		clientID:  clientID,
		oembedURL: "https://soundcloud.com/oembed",
		apiBase:   "https://api-v2.soundcloud.com",
		log:       logger.With("service", "soundcloud"),
	}
}

func (a *Adapter) ServiceID() string {
	return "soundcloud"
}

func (a *Adapter) Capabilities() adapters.Capabilities {
	return adapters.Capabilities{
		Track:  true,
		Album:  true,
		Artist: true,
	}
}

func (a *Adapter) fetch(ctx context.Context, op, endpoint string, params url.Values) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return 0, nil, a.transportError(op, err)
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return 0, nil, a.transportError(op, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, a.transportError(op, err)
	}

	return resp.StatusCode, body, nil
}

func (a *Adapter) logFailure(ctx context.Context, path string, status int, body []byte) {
	a.log.WarnContext(ctx, "request failed",
		"request", "GET "+path,
		"status_code", status,
		"body", a.redact(string(body[:min(len(body), logBodyLimit)])))
}

// url.Error embeds the full request URL, which carries client_id.
func (a *Adapter) transportError(op string, err error) error {
	if ue, ok := errors.AsType[*url.Error](err); ok {
		err = ue.Err
	}
	return &adapters.AdapterError{Service: "soundcloud", Message: fmt.Sprintf("%s failed: %s", op, a.redact(err.Error()))}
}

func (a *Adapter) redact(s string) string {
	if a.clientID == "" {
		return s
	}
	return strings.ReplaceAll(s, a.clientID, "[redacted]")
}

func (a *Adapter) Resolve(ctx context.Context, parsed adapters.ParsedURL) (*models.ResolvedContent, error) {
	pageURL := "https://soundcloud.com/" + parsed.ID
	status, body, err := a.fetch(ctx, "oembed", a.oembedURL, url.Values{"format": {"json"}, "url": {pageURL}})
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil
	}
	if status >= 400 {
		a.logFailure(ctx, "/oembed", status, body)
		return nil, &adapters.AdapterError{Service: "soundcloud", Message: fmt.Sprintf("oembed HTTP %d", status)}
	}
	var data oembed
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, &adapters.AdapterError{Service: "soundcloud", Message: "oembed returned non-JSON"}
	}

	rawTitle := strings.TrimSpace(data.Title)
	author := strings.TrimSpace(data.AuthorName)
	if rawTitle == "" && author == "" {
		return nil, nil
	}

	resolved := &models.ResolvedContent{
		Service:     a.ServiceID(),
		ContentType: parsed.Type,
		ID:          parsed.ID,
		URL:         pageURL,
		Artwork:     data.ThumbnailURL,
	}
	if parsed.Type == models.ContentTypeArtist {
		name := author
		if name == "" {
			name = rawTitle
		}
		resolved.Title = name
		resolved.Artists = []string{name}
		return resolved, nil
	}

	resolved.Title = stripAuthorSuffix(rawTitle, author)
	if author != "" {
		resolved.Artists = []string{author}
	}
	return resolved, nil
}

// oEmbed titles for tracks and sets end in " by <author>".
func stripAuthorSuffix(title, author string) string {
	suffix := " by " + author
	if author != "" && len(title) >= len(suffix) && strings.EqualFold(title[len(title)-len(suffix):], suffix) {
		if head := strings.TrimSpace(title[:len(title)-len(suffix)]); head != "" {
			return head
		}
	}
	return title
}

func (a *Adapter) Search(ctx context.Context, meta models.ResolvedContent, target models.ContentType) ([]models.SearchHit, error) {
	// The v2 API rejects requests without a client ID; skipping is not a failure.
	path, ok := searchPath[target]
	if a.clientID == "" || !ok {
		return nil, nil
	}

	query := meta.Title
	if target != models.ContentTypeArtist && len(meta.Artists) > 0 {
		query += " " + meta.Artists[0]
	}
	status, body, err := a.fetch(ctx, "search", a.apiBase+path, url.Values{
		"q":         {query},
		"client_id": {a.clientID},
		"limit":     {fmt.Sprint(searchLimit)},
	})
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		a.logFailure(ctx, path, status, body)
		return nil, &adapters.AdapterError{Service: "soundcloud", Message: fmt.Sprintf("search HTTP %d", status)}
	}
	var data any
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, &adapters.AdapterError{Service: "soundcloud", Message: "search returned non-JSON"}
	}

	root, _ := data.(map[string]any)
	collection, _ := root["collection"].([]any)
	hits := make([]models.SearchHit, 0, searchLimit)
	for _, raw := range collection {
		item, _ := raw.(map[string]any)
		permalink, ok := item["permalink_url"].(string)
		if !ok {
			continue
		}
		parsed, err := urlparser.Parse(permalink)
		if err != nil || parsed.Service != a.ServiceID() || parsed.Type != target {
			continue
		}
		hits = append(hits, models.SearchHit{
			Service:    a.ServiceID(),
			ID:         parsed.ID,
			URL:        permalink,
			Confidence: 0.0,
			Match:      models.MatchMetadata,
		})
		if len(hits) >= searchLimit {
			break
		}
	}
	return hits, nil
}
