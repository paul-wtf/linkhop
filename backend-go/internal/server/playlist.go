package server

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"runtime/debug"
	"slices"
	"sync"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/apperr"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
	"github.com/paul-wtf/linkhop/backend-go/internal/playlists"
)

const (
	playlistDefaultLimit = 50
	playlistMaxLimit     = 100
	playlistConcurrency  = 4
)

type playlistRequest struct {
	limit   int
	targets []string
}

type trackEvent struct {
	Index int                        `json:"index"`
	Total int                        `json:"total"`
	Item  models.PlaylistTrackResult `json:"item"`
}

func (s *Server) fetchPlaylist(r *http.Request) (*adapters.Playlist, playlistRequest, error) {
	q := r.URL.Query()
	rawURL, err := requiredString(q, "url", 0, 0)
	if err != nil {
		return nil, playlistRequest{}, err
	}
	limit, err := intRange(q, "limit", playlistDefaultLimit, 1, playlistMaxLimit)
	if err != nil {
		return nil, playlistRequest{}, err
	}
	targetsParam, err := optionalString(q, "targets", 0, 0)
	if err != nil {
		return nil, playlistRequest{}, err
	}
	req := playlistRequest{limit: limit}
	if targetsParam != nil {
		req.targets = splitTargets(*targetsParam)
	}

	parsed, err := playlists.ParseURL(rawURL)
	if err != nil {
		return nil, req, err
	}
	pl, err := playlists.Fetch(r.Context(), s.Adapters, parsed, limit)
	return pl, req, err
}

func playlistMeta(pl *adapters.Playlist, limit int) models.PlaylistMeta {
	return models.PlaylistMeta{
		Service:     pl.Service,
		ID:          pl.ID,
		URL:         pl.URL,
		Title:       pl.Title,
		Owner:       pl.Owner,
		Artwork:     pl.Artwork,
		TotalTracks: pl.TotalTracks,
		Limit:       limit,
		Truncated:   pl.TotalTracks > len(pl.Tracks),
	}
}

func (s *Server) playlistRoute(w http.ResponseWriter, r *http.Request) error {
	pl, req, err := s.fetchPlaylist(r)
	if err != nil {
		return err
	}
	tracks := make([]models.PlaylistTrackResult, len(pl.Tracks))
	err = s.convertTracks(r.Context(), r, pl.Tracks, req.targets, func(item models.PlaylistTrackResult) error {
		tracks[item.Index] = item
		return nil
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, models.PlaylistResponse{Playlist: playlistMeta(pl, req.limit), Tracks: tracks})
}

func (s *Server) playlistStream(w http.ResponseWriter, r *http.Request) error {
	pl, req, err := s.fetchPlaylist(r)
	if err != nil {
		return err
	}
	meta := playlistMeta(pl, req.limit)
	sse, err := newSSE(w)
	if err != nil {
		return err
	}
	if err := sse.send("meta", meta); err != nil {
		return err
	}

	total := len(pl.Tracks)
	results := make([]*models.PlaylistTrackResult, total)
	err = s.convertTracks(r.Context(), r, pl.Tracks, req.targets, func(item models.PlaylistTrackResult) error {
		results[item.Index] = &item
		return sse.send("track", trackEvent{Index: item.Index, Total: total, Item: item})
	})
	if err != nil {
		return err
	}
	tracks := make([]models.PlaylistTrackResult, 0, total)
	for _, item := range results {
		if item != nil {
			tracks = append(tracks, *item)
		}
	}
	return sse.send("done", models.PlaylistResponse{Playlist: meta, Tracks: tracks})
}

// convertTracks hands each finished item to emit on the calling goroutine, in the order the conversions finish; once emit fails, it cancels the rest and returns that error.
func (s *Server) convertTracks(ctx context.Context, r *http.Request, tracks []adapters.PlaylistTrack, targets []string, emit func(models.PlaylistTrackResult) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan int)
	results := make(chan models.PlaylistTrackResult, len(tracks))
	var workers sync.WaitGroup
	for range min(playlistConcurrency, len(tracks)) {
		workers.Go(func() {
			for i := range jobs {
				results <- s.convertTrack(ctx, r, i, tracks[i], targets)
			}
		})
	}
	go func() {
		defer close(jobs)
		for i := range tracks {
			select {
			case jobs <- i:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		workers.Wait()
		close(results)
	}()

	var emitErr error
	for item := range results {
		if emitErr != nil {
			continue
		}
		if emitErr = emit(item); emitErr != nil {
			cancel()
		}
	}
	if emitErr != nil {
		return emitErr
	}
	return ctx.Err()
}

// A panic here would end the process: net/http only recovers panics on the handler goroutine.
func (s *Server) convertTrack(ctx context.Context, r *http.Request, index int, track adapters.PlaylistTrack, targets []string) (item models.PlaylistTrackResult) {
	defer func() {
		if p := recover(); p != nil {
			s.Logger.ErrorContext(ctx, "playlist track conversion panicked", "url", track.URL, "panic", p, "stack", string(debug.Stack()))
			item = trackError(index, track, models.ErrorBody{Code: "server_error", Message: fmt.Sprintf("unexpected: %v", p)})
		}
	}()
	if err := ctx.Err(); err != nil {
		return classifiedTrack(index, track, err)
	}
	resp, err := s.convert(ctx, r, track.URL, targets, false)
	if err != nil {
		return classifiedTrack(index, track, err)
	}
	src := resp.Source
	artists := src.Artists
	if len(artists) == 0 {
		artists = slices.Clone(track.Artists)
	}
	album := src.Album
	if album == nil || *album == "" {
		album = track.Album
	}
	duration := src.DurationMS
	if duration == nil || *duration == 0 {
		duration = track.DurationMS
	}
	return models.PlaylistTrackResult{
		Index:      index,
		URL:        track.URL,
		Title:      cmp.Or(src.Title, track.Title),
		Artists:    artists,
		Album:      album,
		DurationMS: duration,
		Artwork:    cmp.Or(src.Artwork, track.Artwork),
		Status:     models.ConversionStatusOK,
		Result:     resp,
	}
}

func classifiedTrack(index int, track adapters.PlaylistTrack, err error) models.PlaylistTrackResult {
	_, body, _ := apperr.Classify(err)
	return trackError(index, track, body)
}

func trackError(index int, track adapters.PlaylistTrack, body models.ErrorBody) models.PlaylistTrackResult {
	return models.PlaylistTrackResult{
		Index:      index,
		URL:        track.URL,
		Title:      track.Title,
		Artists:    slices.Clone(track.Artists),
		Album:      track.Album,
		DurationMS: track.DurationMS,
		Artwork:    track.Artwork,
		Status:     models.ConversionStatusError,
		Error:      &body,
	}
}
