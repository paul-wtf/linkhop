package deezer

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

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const codeNoData = 800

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

var _ adapters.ServiceAdapter = (*Adapter)(nil)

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
		return false, &adapters.AdapterError{Service: "deezer", Message: fmt.Sprintf("GET %s: %d", path, resp.StatusCode)}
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
		msg := strings.TrimSpace(fmt.Sprintf("GET %s: error %d %s", path, e.Code, e.Message))
		return false, &adapters.AdapterError{Service: "deezer", Message: msg}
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
		Artists:     append(make([]string, 0), track.Artist.Name),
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
		Artists:     append(make([]string, 0), album.Artist.Name),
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
		Artists:     append(make([]string, 0), artist.Name),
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
