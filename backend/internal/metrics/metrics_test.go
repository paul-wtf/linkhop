package metrics

import (
	"strings"
	"sync"
	"testing"
	"time"
)

const goldenRender = `# HELP linkhop_adapter_requests_total Adapter calls by outcome.
# TYPE linkhop_adapter_requests_total counter
linkhop_adapter_requests_total{adapter="deezer",operation="search",status="error"} 1
linkhop_adapter_requests_total{adapter="deezer",operation="search",status="ok"} 1
linkhop_adapter_requests_total{adapter="spotify",operation="resolve",status="ok"} 1
# HELP linkhop_adapter_duration_seconds Adapter request latency in seconds.
# TYPE linkhop_adapter_duration_seconds histogram
linkhop_adapter_duration_seconds_bucket{adapter="deezer",operation="search",le="0.05"} 0
linkhop_adapter_duration_seconds_bucket{adapter="deezer",operation="search",le="0.1"} 1
linkhop_adapter_duration_seconds_bucket{adapter="deezer",operation="search",le="0.25"} 1
linkhop_adapter_duration_seconds_bucket{adapter="deezer",operation="search",le="0.5"} 1
linkhop_adapter_duration_seconds_bucket{adapter="deezer",operation="search",le="1.0"} 1
linkhop_adapter_duration_seconds_bucket{adapter="deezer",operation="search",le="2.5"} 1
linkhop_adapter_duration_seconds_bucket{adapter="deezer",operation="search",le="5.0"} 2
linkhop_adapter_duration_seconds_bucket{adapter="deezer",operation="search",le="10.0"} 2
linkhop_adapter_duration_seconds_bucket{adapter="deezer",operation="search",le="+Inf"} 2
linkhop_adapter_duration_seconds_sum{adapter="deezer",operation="search"} 3.070000
linkhop_adapter_duration_seconds_count{adapter="deezer",operation="search"} 2
linkhop_adapter_duration_seconds_bucket{adapter="spotify",operation="resolve",le="0.05"} 0
linkhop_adapter_duration_seconds_bucket{adapter="spotify",operation="resolve",le="0.1"} 0
linkhop_adapter_duration_seconds_bucket{adapter="spotify",operation="resolve",le="0.25"} 1
linkhop_adapter_duration_seconds_bucket{adapter="spotify",operation="resolve",le="0.5"} 1
linkhop_adapter_duration_seconds_bucket{adapter="spotify",operation="resolve",le="1.0"} 1
linkhop_adapter_duration_seconds_bucket{adapter="spotify",operation="resolve",le="2.5"} 1
linkhop_adapter_duration_seconds_bucket{adapter="spotify",operation="resolve",le="5.0"} 1
linkhop_adapter_duration_seconds_bucket{adapter="spotify",operation="resolve",le="10.0"} 1
linkhop_adapter_duration_seconds_bucket{adapter="spotify",operation="resolve",le="+Inf"} 1
linkhop_adapter_duration_seconds_sum{adapter="spotify",operation="resolve"} 0.200000
linkhop_adapter_duration_seconds_count{adapter="spotify",operation="resolve"} 1
# HELP linkhop_matches_total Target conversion outcomes by service and match type.
# TYPE linkhop_matches_total counter
linkhop_matches_total{service="deezer",outcome="isrc"} 1
# HELP linkhop_cache_total Conversion cache lookups by result.
# TYPE linkhop_cache_total counter
linkhop_cache_total{result="hit"} 1
linkhop_cache_total{result="miss"} 2
# HELP linkhop_discord_commands_total Discord commands handled by outcome.
# TYPE linkhop_discord_commands_total counter
linkhop_discord_commands_total{command="slash",status="ok"} 1
`

const emptyRender = `# HELP linkhop_adapter_requests_total Adapter calls by outcome.
# TYPE linkhop_adapter_requests_total counter
# HELP linkhop_adapter_duration_seconds Adapter request latency in seconds.
# TYPE linkhop_adapter_duration_seconds histogram
# HELP linkhop_matches_total Target conversion outcomes by service and match type.
# TYPE linkhop_matches_total counter
# HELP linkhop_cache_total Conversion cache lookups by result.
# TYPE linkhop_cache_total counter
# HELP linkhop_discord_commands_total Discord commands handled by outcome.
# TYPE linkhop_discord_commands_total counter
`

func TestRenderMatchesPythonFormat(t *testing.T) {
	r := New()
	r.ObserveAdapter("spotify", "resolve", 200*time.Millisecond, true)
	r.ObserveAdapter("deezer", "search", 70*time.Millisecond, true)
	r.ObserveAdapter("deezer", "search", 3*time.Second, false)
	r.ObserveMatch("deezer", "isrc")
	r.ObserveCache(true)
	r.ObserveCache(false)
	r.ObserveCache(false)
	r.ObserveDiscord("slash", "ok")

	if got := r.Render(); got != goldenRender {
		t.Errorf("Render() mismatch\n got:\n%s\nwant:\n%s", got, goldenRender)
	}
}

func TestRenderEmpty(t *testing.T) {
	if got := New().Render(); got != emptyRender {
		t.Errorf("Render() mismatch\n got:\n%s\nwant:\n%s", got, emptyRender)
	}
}

func TestRenderEscapesLabels(t *testing.T) {
	r := New()
	r.ObserveMatch("a\"b\\c\nd", "x")

	want := `linkhop_matches_total{service="a\"b\\c\nd",outcome="x"} 1` + "\n"
	if got := r.Render(); !strings.Contains(got, want) {
		t.Errorf("Render() lacks %q in\n%s", want, got)
	}
}

func TestBucketBoundaryIsInclusive(t *testing.T) {
	r := New()
	r.ObserveAdapter("a", "o", 250*time.Millisecond, true)

	got := r.Render()
	for _, want := range []string{
		`le="0.1"} 0`,
		`le="0.25"} 1`,
		`le="+Inf"} 1`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Render() lacks %q in\n%s", want, got)
		}
	}
}

func TestNegativeDurationCountsAsZero(t *testing.T) {
	r := New()
	r.ObserveAdapter("a", "o", -time.Second, true)

	got := r.Render()
	for _, want := range []string{
		`le="0.05"} 1`,
		`_sum{adapter="a",operation="o"} 0.000000`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Render() lacks %q in\n%s", want, got)
		}
	}
}

func TestConcurrentUse(t *testing.T) {
	r := New()
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			r.ObserveAdapter("a", "o", time.Millisecond, true)
			r.ObserveMatch("a", "isrc")
			r.ObserveCache(true)
			r.ObserveDiscord("slash", "ok")
			r.Render()
		})
	}
	wg.Wait()

	got := r.Render()
	for _, want := range []string{
		`linkhop_adapter_requests_total{adapter="a",operation="o",status="ok"} 50`,
		`linkhop_matches_total{service="a",outcome="isrc"} 50`,
		`linkhop_cache_total{result="hit"} 50`,
		`linkhop_discord_commands_total{command="slash",status="ok"} 50`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Render() lacks %q in\n%s", want, got)
		}
	}
}
