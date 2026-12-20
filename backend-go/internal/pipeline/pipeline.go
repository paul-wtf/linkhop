package pipeline

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/apperr"
	"github.com/paul-wtf/linkhop/backend-go/internal/matching"
	"github.com/paul-wtf/linkhop/backend-go/internal/metrics"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const maxAlternatives = 2

type Outcome struct {
	Status       models.Status
	URL          *string
	Confidence   *float64
	Match        *models.MatchType
	Message      *string
	Title        *string
	Artists      []string
	PreviewURL   *string
	Alternatives []Outcome
}

type Named struct {
	ID      string
	Outcome Outcome
}

type Result struct {
	Source     models.ResolvedContent
	Targets    []Named
	PreviewURL *string
}

type Pipeline struct {
	reg     *adapters.Registry
	metrics *metrics.Registry
}

func New(reg *adapters.Registry, m *metrics.Registry) *Pipeline {
	return &Pipeline{reg: reg, metrics: m}
}

func (p *Pipeline) ResolveSource(ctx context.Context, parsed adapters.ParsedURL) (models.ResolvedContent, error) {
	adapter, ok := p.reg.Get(parsed.Service)
	if !ok {
		return models.ResolvedContent{}, apperr.SourceNotFound("no adapter for source service: %s", parsed.Service)
	}
	start := time.Now()
	source, err := safeResolve(ctx, adapter, parsed)
	p.observeAdapter(parsed.Service, "resolve", start, err == nil)
	if pe, ok := errors.AsType[*panicError](err); ok {
		return models.ResolvedContent{}, fmt.Errorf("resolve %s: unexpected: %w", parsed.Service, pe)
	}
	if err != nil {
		return models.ResolvedContent{}, err
	}
	if source == nil {
		return models.ResolvedContent{}, apperr.SourceNotFound("source not found: %s/%s/%s", parsed.Service, parsed.Type, parsed.ID)
	}
	return *source, nil
}

func (p *Pipeline) TargetIDs(parsed adapters.ParsedURL) []string {
	return slices.DeleteFunc(p.reg.IDs(), func(id string) bool { return id == parsed.Service })
}

func (p *Pipeline) SearchTargets(ctx context.Context, source models.ResolvedContent, parsed adapters.ParsedURL) <-chan Named {
	ids := p.TargetIDs(parsed)
	out := make(chan Named)
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Go(func() {
			named := Named{ID: id, Outcome: p.searchOne(ctx, id, source, parsed.Type)}
			select {
			case out <- named:
			case <-ctx.Done():
			}
		})
	}
	go func() {
		wg.Wait()
		close(out)
	}()
	return out
}

func (p *Pipeline) Convert(ctx context.Context, parsed adapters.ParsedURL) (Result, error) {
	source, err := p.ResolveSource(ctx, parsed)
	if err != nil {
		return Result{}, err
	}
	ids := p.TargetIDs(parsed)
	found := make(map[string]Outcome, len(ids))
	for named := range p.SearchTargets(ctx, source, parsed) {
		found[named.ID] = named.Outcome
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return Assemble(source, ids, found), nil
}

func Assemble(source models.ResolvedContent, ids []string, found map[string]Outcome) Result {
	targets := make([]Named, len(ids))
	outcomes := make([]Outcome, len(ids))
	for i, id := range ids {
		targets[i] = Named{ID: id, Outcome: found[id]}
		outcomes[i] = found[id]
	}
	return Result{Source: source, Targets: targets, PreviewURL: PreviewURL(source, outcomes)}
}

func PreviewURL(source models.ResolvedContent, targets []Outcome) *string {
	if present(source.PreviewURL) {
		return source.PreviewURL
	}
	for _, t := range targets {
		if t.Status == models.StatusOK && present(t.PreviewURL) {
			return t.PreviewURL
		}
	}
	return nil
}

func (o Outcome) ToModel() models.TargetResult {
	var alternatives []models.TargetResult
	if len(o.Alternatives) > 0 {
		alternatives = make([]models.TargetResult, len(o.Alternatives))
		for i, alt := range o.Alternatives {
			alternatives[i] = alt.ToModel()
		}
	}
	return models.TargetResult{
		Status:       o.Status,
		URL:          o.URL,
		Confidence:   o.Confidence,
		Match:        o.Match,
		Message:      o.Message,
		Title:        o.Title,
		Artists:      slices.Clone(o.Artists),
		Alternatives: alternatives,
	}
}

func (p *Pipeline) searchOne(ctx context.Context, id string, source models.ResolvedContent, contentType models.ContentType) Outcome {
	outcome := p.searchOneInner(ctx, id, source, contentType)
	if p.metrics != nil {
		label := string(outcome.Status)
		if (outcome.Status == models.StatusOK || outcome.Status == models.StatusOKLow) && outcome.Match != nil {
			label = string(*outcome.Match)
		}
		p.metrics.ObserveMatch(id, label)
	}
	return outcome
}

type candidate struct {
	score float64
	hit   models.SearchHit
	meta  models.ResolvedContent
}

func (p *Pipeline) searchOneInner(ctx context.Context, id string, source models.ResolvedContent, contentType models.ContentType) Outcome {
	adapter, _ := p.reg.Get(id)
	start := time.Now()
	hits, err := SafeSearch(ctx, adapter, source, contentType)
	p.observeAdapter(id, "search", start, err == nil)
	if err != nil {
		if ae, ok := errors.AsType[*adapters.AdapterError](err); ok {
			return Outcome{Status: models.StatusError, Message: new(ae.Message)}
		}
		return Outcome{Status: models.StatusError, Message: new("unexpected: " + err.Error())}
	}
	if len(hits) == 0 {
		return Outcome{Status: models.StatusNotFound}
	}

	for _, h := range hits {
		if h.Match == models.MatchISRC || h.Match == models.MatchUPC {
			return Outcome{
				Status:     models.StatusOK,
				URL:        new(h.URL),
				Confidence: new(1.0),
				Match:      new(h.Match),
				PreviewURL: h.PreviewURL,
			}
		}
	}

	resolved := make([]*models.ResolvedContent, len(hits))
	var wg sync.WaitGroup
	for i, h := range hits {
		wg.Go(func() { resolved[i] = p.resolveHit(ctx, id, h, contentType) })
	}
	wg.Wait()

	var scored []candidate
	for i, h := range hits {
		if resolved[i] == nil {
			continue
		}
		scored = append(scored, candidate{
			score: matching.ScoreCandidate(source, *resolved[i], models.MatchMetadata),
			hit:   h,
			meta:  *resolved[i],
		})
	}
	if len(scored) == 0 {
		return Outcome{Status: models.StatusNotFound}
	}
	slices.SortStableFunc(scored, func(a, b candidate) int { return cmp.Compare(b.score, a.score) })

	best := scored[0]
	status := matching.ThresholdStatus(best.score)
	if status == models.StatusNotFound {
		return Outcome{Status: models.StatusNotFound}
	}

	seen := map[string]bool{best.hit.URL: true}
	var alternatives []Outcome
	for _, alt := range scored[1:] {
		if seen[alt.hit.URL] {
			continue
		}
		altStatus := matching.ThresholdStatus(alt.score)
		if altStatus == models.StatusNotFound {
			continue
		}
		seen[alt.hit.URL] = true
		alternatives = append(alternatives, metadataOutcome(altStatus, alt))
		if len(alternatives) >= maxAlternatives {
			break
		}
	}

	outcome := metadataOutcome(status, best)
	outcome.Alternatives = alternatives
	return outcome
}

func metadataOutcome(status models.Status, c candidate) Outcome {
	preview := c.hit.PreviewURL
	if !present(preview) {
		preview = c.meta.PreviewURL
	}
	artists := slices.Clone(c.meta.Artists)
	if artists == nil {
		artists = []string{}
	}
	return Outcome{
		Status:     status,
		URL:        new(c.hit.URL),
		Confidence: new(c.score),
		Match:      new(models.MatchMetadata),
		Title:      new(c.meta.Title),
		Artists:    artists,
		PreviewURL: preview,
	}
}

func (p *Pipeline) resolveHit(ctx context.Context, id string, hit models.SearchHit, contentType models.ContentType) *models.ResolvedContent {
	adapter, _ := p.reg.Get(id)
	start := time.Now()
	res, err := safeResolve(ctx, adapter, adapters.ParsedURL{Service: id, Type: contentType, ID: hit.ID})
	p.observeAdapter(id, "resolve", start, err == nil)
	if err != nil {
		return nil
	}
	return res
}

func (p *Pipeline) observeAdapter(id, operation string, start time.Time, ok bool) {
	if p.metrics != nil {
		p.metrics.ObserveAdapter(id, operation, time.Since(start), ok)
	}
}

// SafeSearch turns a panic in the adapter into an error; callers run it from goroutines where a panic would end the process.
func SafeSearch(ctx context.Context, adapter adapters.ServiceAdapter, source models.ResolvedContent, contentType models.ContentType) (hits []models.SearchHit, err error) {
	defer func() {
		if r := recover(); r != nil {
			hits, err = nil, &panicError{value: r}
		}
	}()
	return adapter.Search(ctx, source, contentType)
}

type panicError struct{ value any }

func (e *panicError) Error() string {
	return fmt.Sprint(e.value)
}

func safeResolve(ctx context.Context, adapter adapters.ServiceAdapter, parsed adapters.ParsedURL) (res *models.ResolvedContent, err error) {
	defer func() {
		if r := recover(); r != nil {
			res, err = nil, &panicError{value: r}
		}
	}()
	return adapter.Resolve(ctx, parsed)
}

func present(s *string) bool {
	return s != nil && *s != ""
}
