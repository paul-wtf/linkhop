package youtubemusic

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const (
	serviceID           = "youtube_music"
	webBase             = "https://music.youtube.com"
	albumPlaylistPrefix = "OLAK5uy_"
	searchLimit         = 3
)

// Base64 protobuf filters restricting a search to the songs, albums or artists shelf, built as ytmusicapi builds them.
var searchParams = map[models.ContentType]string{
	models.ContentTypeTrack:  "EgWKAQIIAWoMEA4QChADEAQQCRAF",
	models.ContentTypeAlbum:  "EgWKAQIYAWoMEA4QChADEAQQCRAF",
	models.ContentTypeArtist: "EgWKAQIgAWoMEA4QChADEAQQCRAF",
}

type Adapter struct {
	http    *http.Client
	baseURL string
	log     *slog.Logger
	now     func() time.Time
}

var _ adapters.ServiceAdapter = (*Adapter)(nil)

func New(client *http.Client, logger *slog.Logger) *Adapter {
	return &Adapter{
		http:    client,
		baseURL: webBase,
		log:     logger.With("service", serviceID),
		now:     time.Now,
	}
}

func (a *Adapter) ServiceID() string {
	return serviceID
}

func (a *Adapter) Capabilities() adapters.Capabilities {
	return adapters.Capabilities{
		Track:  true,
		Album:  true,
		Artist: true,
	}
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

func (a *Adapter) resolveTrack(ctx context.Context, videoID string) (*models.ResolvedContent, error) {
	data, err := a.post(ctx, "player", map[string]any{
		"videoId": videoID,
		"playbackContext": map[string]any{
			"contentPlaybackContext": map[string]any{"signatureTimestamp": a.signatureTimestamp()},
		},
	})
	if err != nil {
		return nil, err
	}
	details := nav(data, "videoDetails")
	id, title := navString(details, "videoId"), navString(details, "title")
	if navString(data, "playabilityStatus", "status") != "OK" || id == "" || title == "" {
		return nil, nil
	}
	artists := []string{}
	if author := navString(details, "author"); author != "" {
		artists = append(artists, author)
	}
	return &models.ResolvedContent{
		Service:     serviceID,
		ContentType: models.ContentTypeTrack,
		ID:          id,
		URL:         webBase + "/watch?v=" + id,
		Title:       title,
		Artists:     artists,
		DurationMS:  secondsToMS(navString(details, "lengthSeconds")),
		Artwork:     widestThumbnail(navList(details, "thumbnail", "thumbnails")),
	}, nil
}

func (a *Adapter) resolveAlbum(ctx context.Context, albumID string) (*models.ResolvedContent, error) {
	browseID := albumID
	if strings.HasPrefix(albumID, albumPlaylistPrefix) {
		var err error
		browseID, err = a.albumBrowseID(ctx, albumID)
		if err != nil || browseID == "" {
			return nil, err
		}
	}
	if !strings.HasPrefix(browseID, "MPRE") {
		return nil, nil
	}

	data, err := a.post(ctx, "browse", map[string]any{"browseId": browseID})
	if err != nil {
		return nil, err
	}
	header := nav(data, "contents", "twoColumnBrowseResultsRenderer", "tabs", 0, "tabRenderer", "content",
		"sectionListRenderer", "contents", 0, "musicResponsiveHeaderRenderer")
	title := navString(header, "title", "runs", 0, "text")
	if title == "" {
		return nil, nil
	}

	u := webBase + "/browse/" + browseID
	if playlistID := audioPlaylistID(header); playlistID != "" {
		u = webBase + "/playlist?list=" + playlistID
	}
	artists := []string{}
	runs := navList(header, "straplineTextOne", "runs")
	// Odd runs are the separators between artist names.
	for i := 0; i < len(runs); i += 2 {
		if name := navString(runs[i], "text"); name != "" {
			artists = append(artists, name)
		}
	}
	return &models.ResolvedContent{
		Service:     serviceID,
		ContentType: models.ContentTypeAlbum,
		ID:          browseID,
		URL:         u,
		Title:       title,
		Artists:     artists,
		Artwork:     widestThumbnail(navList(header, "thumbnail", "musicThumbnailRenderer", "thumbnail", "thumbnails")),
	}, nil
}

func audioPlaylistID(header any) string {
	for _, button := range navList(header, "buttons") {
		play := nav(button, "musicPlayButtonRenderer", "playNavigationEndpoint")
		if play == nil {
			continue
		}
		if id := navString(play, "watchPlaylistEndpoint", "playlistId"); id != "" {
			return id
		}
		return navString(play, "watchEndpoint", "playlistId")
	}
	return ""
}

func (a *Adapter) resolveArtist(ctx context.Context, channelID string) (*models.ResolvedContent, error) {
	// Search results may name an artist by its channel ID prefixed with MPLA.
	channelID = strings.TrimPrefix(channelID, "MPLA")
	data, err := a.post(ctx, "browse", map[string]any{"browseId": channelID})
	if err != nil {
		return nil, err
	}
	header := nav(data, "header", "musicImmersiveHeaderRenderer")
	name := navString(header, "title", "runs", 0, "text")
	if name == "" {
		return nil, nil
	}
	id := navString(header, "subscriptionButton", "subscribeButtonRenderer", "channelId")
	if id == "" {
		id = channelID
	}
	return &models.ResolvedContent{
		Service:     serviceID,
		ContentType: models.ContentTypeArtist,
		ID:          id,
		URL:         webBase + "/channel/" + id,
		Title:       name,
		Artists:     []string{name},
		Artwork:     widestThumbnail(navList(header, "thumbnail", "musicThumbnailRenderer", "thumbnail", "thumbnails")),
	}, nil
}

// YouTube Music exposes no ISRC or UPC, so every search is a metadata search.
func (a *Adapter) Search(ctx context.Context, meta models.ResolvedContent, target models.ContentType) ([]models.SearchHit, error) {
	params, ok := searchParams[target]
	if !ok {
		return nil, nil
	}
	query := meta.Title
	if target != models.ContentTypeArtist && len(meta.Artists) > 0 {
		query = meta.Artists[0] + " " + meta.Title
	}

	data, err := a.post(ctx, "search", map[string]any{"query": query, "params": params})
	if err != nil {
		return nil, err
	}
	hits := make([]models.SearchHit, 0, searchLimit)
	for _, item := range searchItems(data) {
		hit, ok := toHit(item, target)
		if !ok {
			continue
		}
		hits = append(hits, hit)
		if len(hits) == searchLimit {
			break
		}
	}
	return hits, nil
}

func searchItems(data map[string]any) []any {
	results := nav(data, "contents")
	if tabbed := nav(results, "tabbedSearchResultsRenderer"); tabbed != nil {
		results = nav(tabbed, "tabs", 0, "tabRenderer", "content")
	}
	var items []any
	for _, section := range navList(results, "sectionListRenderer", "contents") {
		contents := navList(section, "musicShelfRenderer", "contents")
		if contents == nil {
			contents = navList(section, "itemSectionRenderer", "contents")
		}
		for _, c := range contents {
			if item := nav(c, "musicResponsiveListItemRenderer"); item != nil {
				items = append(items, item)
			}
		}
	}
	return items
}

func toHit(item any, target models.ContentType) (models.SearchHit, bool) {
	hit := models.SearchHit{Service: serviceID, Confidence: 0.0, Match: models.MatchMetadata}
	switch target {
	case models.ContentTypeTrack:
		hit.ID = navString(item, "overlay", "musicItemThumbnailOverlayRenderer", "content", "musicPlayButtonRenderer",
			"playNavigationEndpoint", "watchEndpoint", "videoId")
		hit.URL = webBase + "/watch?v=" + hit.ID
	case models.ContentTypeArtist:
		hit.ID = navString(item, "navigationEndpoint", "browseEndpoint", "browseId")
		hit.URL = webBase + "/channel/" + hit.ID
	default:
		hit.ID = navString(item, "navigationEndpoint", "browseEndpoint", "browseId")
		// The /playlist?list= form resolve returns would cost a browse call per candidate.
		hit.URL = webBase + "/browse/" + hit.ID
	}
	return hit, hit.ID != ""
}
