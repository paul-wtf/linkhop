package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/apperr"
	"github.com/paul-wtf/linkhop/backend-go/internal/cache"
	"github.com/paul-wtf/linkhop/backend-go/internal/db"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
	"github.com/paul-wtf/linkhop/backend-go/internal/pipeline"
	"github.com/paul-wtf/linkhop/backend-go/internal/shortlinks"
	"github.com/paul-wtf/linkhop/backend-go/internal/urlparser"
)

var identifierLookupOrder = []string{"deezer", "spotify", "tidal", "qobuz", "apple_music"}

type cachedConversion struct {
	Source  *models.SourceContent `json:"source"`
	Targets models.TargetMap      `json:"targets"`
}

type sourceEvent struct {
	Source  models.SourceContent `json:"source"`
	Pending []string             `json:"pending"`
}

type targetEvent struct {
	Service string              `json:"service"`
	Result  models.TargetResult `json:"result"`
}

func (s *Server) convertRoute(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	rawURL, err := requiredString(q, "url", 0, 0)
	if err != nil {
		return err
	}
	targetsParam, err := optionalString(q, "targets", 0, 0)
	if err != nil {
		return err
	}
	share, err := boolParam(q, "share")
	if err != nil {
		return err
	}
	var targets []string
	if targetsParam != nil {
		targets = splitTargets(*targetsParam)
	}
	resp, err := s.convert(r.Context(), r, rawURL, targets, share)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, resp)
}

// An empty parameter means no filter, as Python's "if targets:" did; " , " filters out every target.
func splitTargets(csv string) []string {
	if csv == "" {
		return nil
	}
	return strings.Split(csv, ",")
}

// A nil targets keeps every target; a non-nil one keeps only the services it names, possibly none.
func (s *Server) convert(ctx context.Context, r *http.Request, rawURL string, targets []string, share bool) (*models.ConvertResponse, error) {
	parsed, sourceURL, err := s.parse(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	key := s.convertKey(parsed)
	resp, err := s.cachedConversion(ctx, key)
	if err != nil {
		return nil, err
	}
	s.Metrics.ObserveCache(resp != nil)
	if resp == nil {
		result, err := pipeline.New(s.Adapters, s.Metrics).Convert(ctx, parsed)
		if err != nil {
			return nil, err
		}
		resp = &models.ConvertResponse{
			Source:  sourceModel(result.Source, result.PreviewURL),
			Targets: targetModels(result.Targets),
			Cache:   s.freshCacheInfo(),
		}
		if err := s.storeConversion(ctx, key, resp); err != nil {
			return nil, err
		}
	}

	if targets != nil {
		wanted := map[string]bool{}
		for _, t := range targets {
			if t = strings.TrimSpace(t); t != "" {
				wanted[t] = true
			}
		}
		resp.Targets = resp.Targets.Filter(func(id string) bool { return wanted[id] })
	}

	if share {
		id, err := s.Shares.GetOrCreateShortID(ctx, db.ConversionSource{
			Service: parsed.Service,
			Type:    string(parsed.Type),
			ID:      parsed.ID,
			URL:     sourceURL,
		})
		if err != nil {
			return nil, err
		}
		resp.Share = &models.ShareInfo{ID: id, URL: requestOrigin(r) + "/c/" + id}
	}
	return resp, nil
}

func (s *Server) parse(ctx context.Context, raw string) (adapters.ParsedURL, string, error) {
	if kind, value, ok := urlparser.ParseIdentifier(raw); ok {
		resolved, err := s.resolveIdentifier(ctx, kind, value)
		if err != nil {
			return adapters.ParsedURL{}, "", err
		}
		parsed, err := urlparser.Parse(resolved)
		return parsed, resolved, err
	}

	if shortlinks.IsShortLink(raw) {
		key := "short:" + raw
		var expanded *string
		if _, err := s.Cache.Get(ctx, key, &expanded); err != nil {
			return adapters.ParsedURL{}, "", err
		}
		if expanded == nil {
			fresh, err := shortlinks.Expand(ctx, s.HTTP, raw)
			if err != nil {
				return adapters.ParsedURL{}, "", err
			}
			if err := s.Cache.Set(ctx, key, fresh, 0); err != nil {
				return adapters.ParsedURL{}, "", err
			}
			expanded = &fresh
		}
		raw = *expanded
	}
	parsed, err := urlparser.Parse(raw)
	return parsed, raw, err
}

func (s *Server) resolveIdentifier(ctx context.Context, kind models.MatchType, value string) (string, error) {
	key := "id:" + string(kind) + ":" + value
	var cached any
	if _, err := s.Cache.Get(ctx, key, &cached); err != nil {
		return "", err
	}
	if u, ok := cached.(string); ok {
		return u, nil
	}

	contentType := models.ContentTypeAlbum
	probe := models.ResolvedContent{}
	if kind == models.MatchISRC {
		contentType = models.ContentTypeTrack
		probe.ISRC = &value
	} else {
		probe.UPC = &value
	}
	probe.ContentType = contentType

	for _, id := range s.identifierOrder() {
		adapter, _ := s.Adapters.Get(id)
		if !adapter.Capabilities().Supports(contentType) {
			continue
		}
		hits, err := searchRecovering(ctx, adapter, probe, contentType)
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			continue
		}
		for _, hit := range hits {
			if hit.Match == kind && hit.URL != "" {
				if err := s.Cache.Set(ctx, key, hit.URL, 0); err != nil {
					return "", err
				}
				return hit.URL, nil
			}
		}
	}
	return "", apperr.SourceNotFound("no match found for %s: %s", kind, value)
}

func (s *Server) identifierOrder() []string {
	var ordered []string
	for _, id := range identifierLookupOrder {
		if _, ok := s.Adapters.Get(id); ok {
			ordered = append(ordered, id)
		}
	}
	for _, id := range s.Adapters.IDs() {
		if !slices.Contains(identifierLookupOrder, id) {
			ordered = append(ordered, id)
		}
	}
	return ordered
}

// searchRecovering turns a panic into an error because Python skipped an adapter on any exception, and batch calls convert from its own goroutines.
func searchRecovering(ctx context.Context, a adapters.ServiceAdapter, probe models.ResolvedContent, t models.ContentType) (hits []models.SearchHit, err error) {
	defer func() {
		if v := recover(); v != nil {
			hits, err = nil, fmt.Errorf("%s search panicked: %v", a.ServiceID(), v)
		}
	}()
	return a.Search(ctx, probe, t)
}

func (s *Server) convertKey(parsed adapters.ParsedURL) string {
	return cache.ConvertKey(s.Adapters.IDs(), parsed.Service, string(parsed.Type), parsed.ID)
}

func (s *Server) freshCacheInfo() models.CacheInfo {
	return models.CacheInfo{Hit: false, TTLSeconds: int(s.Settings.CacheTTL / time.Second)}
}

func (s *Server) cachedConversion(ctx context.Context, key string) (*models.ConvertResponse, error) {
	var entry *cachedConversion
	if _, err := s.Cache.Get(ctx, key, &entry); err != nil {
		return nil, err
	}
	if entry == nil || entry.Source == nil {
		return nil, nil
	}
	ttl, err := s.Cache.TTL(ctx, key)
	if err != nil {
		return nil, err
	}
	return &models.ConvertResponse{
		Source:  *entry.Source,
		Targets: entry.Targets,
		Cache:   models.CacheInfo{Hit: true, TTLSeconds: max(0, ttl)},
	}, nil
}

func (s *Server) storeConversion(ctx context.Context, key string, resp *models.ConvertResponse) error {
	return s.Cache.Set(ctx, key, cachedConversion{Source: &resp.Source, Targets: resp.Targets}, 0)
}

func sourceModel(c models.ResolvedContent, previewURL *string) models.SourceContent {
	return models.SourceContent{
		Service:     c.Service,
		ContentType: c.ContentType,
		ID:          c.ID,
		URL:         c.URL,
		Title:       c.Title,
		Artists:     slices.Clone(c.Artists),
		Album:       c.Album,
		DurationMS:  c.DurationMS,
		ISRC:        c.ISRC,
		UPC:         c.UPC,
		Artwork:     c.Artwork,
		PreviewURL:  previewURL,
		AlbumURL:    c.AlbumURL,
	}
}

func targetModels(named []pipeline.Named) models.TargetMap {
	var m models.TargetMap
	for _, n := range named {
		m.Set(n.ID, n.Outcome.ToModel())
	}
	return m
}

func (s *Server) convertStream(w http.ResponseWriter, r *http.Request) error {
	rawURL, err := requiredString(r.URL.Query(), "url", 0, 0)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	parsed, _, err := s.parse(ctx, rawURL)
	if err != nil {
		return err
	}
	key := s.convertKey(parsed)
	cached, err := s.cachedConversion(ctx, key)
	if err != nil {
		return err
	}
	s.Metrics.ObserveCache(cached != nil)
	p := pipeline.New(s.Adapters, s.Metrics)
	var source models.ResolvedContent
	if cached == nil {
		// Resolved before the response starts, so an unknown source is still a plain 404 and not an event inside a 200.
		if source, err = p.ResolveSource(ctx, parsed); err != nil {
			return err
		}
	}

	sse, err := newSSE(w)
	if err != nil {
		return err
	}
	send := func(event string, data any) error {
		if err := sse.send(event, data); err != nil {
			return cmp.Or(ctx.Err(), err)
		}
		return nil
	}

	if cached != nil {
		if err := send("source", sourceEvent{Source: cached.Source, Pending: cached.Targets.Keys()}); err != nil {
			return err
		}
		for id, result := range cached.Targets.All() {
			if err := send("target", targetEvent{Service: id, Result: result}); err != nil {
				return err
			}
		}
		return send("done", cached)
	}

	pending := p.TargetIDs(parsed)
	if err := send("source", sourceEvent{Source: sourceModel(source, source.PreviewURL), Pending: pending}); err != nil {
		return err
	}
	found := make(map[string]pipeline.Outcome, len(pending))
	for named := range p.SearchTargets(ctx, source, parsed) {
		found[named.ID] = named.Outcome
		if err := send("target", targetEvent{Service: named.ID, Result: named.Outcome.ToModel()}); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	ordered := make([]pipeline.Named, len(pending))
	outcomes := make([]pipeline.Outcome, len(pending))
	for i, id := range pending {
		ordered[i] = pipeline.Named{ID: id, Outcome: found[id]}
		outcomes[i] = found[id]
	}
	resp := &models.ConvertResponse{
		Source:  sourceModel(source, pipeline.PreviewURL(source, outcomes)),
		Targets: targetModels(ordered),
		Cache:   s.freshCacheInfo(),
	}
	if err := s.storeConversion(ctx, key, resp); err != nil {
		return err
	}
	return send("done", resp)
}

func (s *Server) openShare(w http.ResponseWriter, r *http.Request) error {
	shortID := r.PathValue("short_id")
	row, err := s.Shares.LookupConversion(r.Context(), shortID)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.New("share_not_found", http.StatusNotFound, "short id not found: "+shortID)
	}
	if err != nil {
		return err
	}
	resp, err := s.convert(r.Context(), r, row.SourceURL, nil, false)
	if err != nil {
		return err
	}
	resp.Opens = new(int(row.AccessCount))
	return writeJSON(w, http.StatusOK, resp)
}
