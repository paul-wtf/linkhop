package metrics

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

type bucket struct {
	upper float64
	label string
}

var latencyBuckets = []bucket{
	{0.05, "0.05"},
	{0.1, "0.1"},
	{0.25, "0.25"},
	{0.5, "0.5"},
	{1, "1.0"},
	{2.5, "2.5"},
	{5, "5.0"},
	{10, "10.0"},
}

var labelEscaper = strings.NewReplacer(`\`, `\\`, "\n", `\n`, `"`, `\"`)

type adapterKey struct{ adapter, operation, status string }

type pairKey struct{ first, second string }

type histogram struct {
	counts [9]uint64
	sum    float64
	count  uint64
}

func (h *histogram) observe(seconds float64) {
	h.sum += seconds
	h.count++
	for i, b := range latencyBuckets {
		if seconds <= b.upper {
			h.counts[i]++
		}
	}
	h.counts[len(latencyBuckets)]++
}

type Registry struct {
	mu       sync.Mutex
	requests map[adapterKey]uint64
	latency  map[pairKey]*histogram
	matches  map[pairKey]uint64
	hits     uint64
	misses   uint64
	discord  map[pairKey]uint64
}

func New() *Registry {
	return &Registry{
		requests: map[adapterKey]uint64{},
		latency:  map[pairKey]*histogram{},
		matches:  map[pairKey]uint64{},
		discord:  map[pairKey]uint64{},
	}
}

func (r *Registry) ObserveAdapter(adapter, operation string, d time.Duration, ok bool) {
	status := "error"
	if ok {
		status = "ok"
	}
	key := pairKey{adapter, operation}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests[adapterKey{adapter, operation, status}]++
	h := r.latency[key]
	if h == nil {
		h = &histogram{}
		r.latency[key] = h
	}
	h.observe(max(0, d.Seconds()))
}

func (r *Registry) ObserveMatch(service, outcome string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.matches[pairKey{service, outcome}]++
}

func (r *Registry) ObserveCache(hit bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if hit {
		r.hits++
	} else {
		r.misses++
	}
}

func (r *Registry) ObserveDiscord(command, status string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.discord[pairKey{command, status}]++
}

func (r *Registry) Render() string {
	r.mu.Lock()
	defer r.mu.Unlock()

	var b strings.Builder

	b.WriteString("# HELP linkhop_adapter_requests_total Adapter calls by outcome.\n")
	b.WriteString("# TYPE linkhop_adapter_requests_total counter\n")
	for _, k := range sortedKeys(r.requests, func(a, b adapterKey) int {
		return cmp.Or(cmp.Compare(a.adapter, b.adapter), cmp.Compare(a.operation, b.operation), cmp.Compare(a.status, b.status))
	}) {
		fmt.Fprintf(&b, "linkhop_adapter_requests_total%s %d\n",
			labels("adapter", k.adapter, "operation", k.operation, "status", k.status), r.requests[k])
	}

	b.WriteString("# HELP linkhop_adapter_duration_seconds Adapter request latency in seconds.\n")
	b.WriteString("# TYPE linkhop_adapter_duration_seconds histogram\n")
	for _, k := range sortedKeys(r.latency, comparePairs) {
		h := r.latency[k]
		for i, bk := range latencyBuckets {
			fmt.Fprintf(&b, "linkhop_adapter_duration_seconds_bucket%s %d\n",
				labels("adapter", k.first, "operation", k.second, "le", bk.label), h.counts[i])
		}
		fmt.Fprintf(&b, "linkhop_adapter_duration_seconds_bucket%s %d\n",
			labels("adapter", k.first, "operation", k.second, "le", "+Inf"), h.counts[len(latencyBuckets)])
		base := labels("adapter", k.first, "operation", k.second)
		fmt.Fprintf(&b, "linkhop_adapter_duration_seconds_sum%s %.6f\n", base, h.sum)
		fmt.Fprintf(&b, "linkhop_adapter_duration_seconds_count%s %d\n", base, h.count)
	}

	b.WriteString("# HELP linkhop_matches_total Target conversion outcomes by service and match type.\n")
	b.WriteString("# TYPE linkhop_matches_total counter\n")
	for _, k := range sortedKeys(r.matches, comparePairs) {
		fmt.Fprintf(&b, "linkhop_matches_total%s %d\n", labels("service", k.first, "outcome", k.second), r.matches[k])
	}

	b.WriteString("# HELP linkhop_cache_total Conversion cache lookups by result.\n")
	b.WriteString("# TYPE linkhop_cache_total counter\n")
	if r.hits > 0 {
		fmt.Fprintf(&b, "linkhop_cache_total%s %d\n", labels("result", "hit"), r.hits)
	}
	if r.misses > 0 {
		fmt.Fprintf(&b, "linkhop_cache_total%s %d\n", labels("result", "miss"), r.misses)
	}

	b.WriteString("# HELP linkhop_discord_commands_total Discord commands handled by outcome.\n")
	b.WriteString("# TYPE linkhop_discord_commands_total counter\n")
	for _, k := range sortedKeys(r.discord, comparePairs) {
		fmt.Fprintf(&b, "linkhop_discord_commands_total%s %d\n", labels("command", k.first, "status", k.second), r.discord[k])
	}

	return b.String()
}

func comparePairs(a, b pairKey) int {
	return cmp.Or(cmp.Compare(a.first, b.first), cmp.Compare(a.second, b.second))
}

func sortedKeys[K comparable, V any](m map[K]V, compare func(a, b K) int) []K {
	return slices.SortedFunc(maps.Keys(m), compare)
}

func labels(kv ...string) string {
	parts := make([]string, 0, len(kv)/2)
	for i := 0; i < len(kv); i += 2 {
		parts = append(parts, kv[i]+`="`+labelEscaper.Replace(kv[i+1])+`"`)
	}
	return "{" + strings.Join(parts, ",") + "}"
}
