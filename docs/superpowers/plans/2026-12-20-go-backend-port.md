# Go Backend Port Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Port everything in `backend/src/linkhop` that is not an adapter or the URL parser to `backend-go`, so the Go binary serves the same HTTP API, the same CLI and the same OpenAPI document as the Python backend.

**Architecture:** One `net/http` server (Go 1.22+ `ServeMux` patterns, no web framework) on top of small packages that each mirror one Python module: config, apperr, matching, metrics, pipeline, cache, ratelimit, apikeys, shortlinks, playlists, ogimage, discord. Handlers live in `internal/server` and reach Postgres and Redis only through interfaces, so they are tested with in-memory fakes and miniredis. The OpenAPI document comes from the Go request and response types through `swaggest/openapi-go`.

**Tech Stack:** Go 1.27.4, pgx v5 + sqlc + goose (present), `github.com/redis/go-redis/v9`, `github.com/alicebob/miniredis/v2` (tests only), `golang.org/x/crypto/argon2`, `github.com/swaggest/openapi-go` + `github.com/swaggest/jsonschema-go`, stdlib `crypto/ed25519`, `log/slog` through `internal/logging`.

**Spec:** There is no separate spec. The Python backend is the spec: `backend/src/linkhop/**` for behaviour and `backend/tests/**` for the cases that pin it. Each task names the Python module it ports and the Python tests it carries over.

## Global Constraints

- Module `github.com/paul-wtf/linkhop/backend-go`, Go 1.27.4; use current idioms already in the tree (`new(expr)`, `errors.AsType`, `strings.SplitSeq`, errgroup).
- Allowed new dependencies: go-redis v9, miniredis v2 (test), golang.org/x/crypto, swaggest/openapi-go, swaggest/jsonschema-go. Nothing else without asking.
- Wire compatibility with the Python backend is the acceptance bar:
  - JSON field names, nullability and shapes as in `backend/src/linkhop/models/api.py`.
  - Error body `{"error":{"code":"…","message":"…"}}` with Python's codes and statuses.
  - Env var names as in `config.py`, including the aliases.
  - Redis keys byte-identical, so both backends can share one Redis during cutover: `cache:<sorted services joined by +>:<service>:<type>:<id>`, `id:<isrc|upc>:<value>`, `short:<url>`, `search:<service>:<lowercased query>`, `match:<fingerprint>:<type>:<artist>:<title>:<album>`, `rl:<identifier>:<unix minute>`.
  - Values stored as JSON in the same shapes Python stores.
- Adapter order is registration order everywhere (services list, `pending`, `targets` keys): spotify, deezer, tidal, youtube_music, apple_music, bandcamp, soundcloud, qobuz, minus disabled ones.
- Outbound HTTP client timeout 15 s (Python's `httpx.AsyncClient(timeout=15)`).
- Comments: default none (see `~/.claude/CLAUDE.md`). No package doc comments either; gopls ST1000 warnings already exist for every package.
- English for code, identifiers, commit messages. Conventional Commits with scope `backend-go`. Commit messages go through the `humanizer` skill (embedded mode) before `git commit`. No `Co-Authored-By`, no Claude/Anthropic mention anywhere.
- Commits are gpg-signed; on `paul-desktop` pinentry opens as its own window, so commit directly. Never disable signing.
- While `CLAUDE_CODE_SSE_PORT` is set, every file change goes through Edit/Write, not sed or heredocs.
- Verification commands, run from the worktree root:
  - `go -C backend-go test -race -count=1 ./...`
  - `go -C backend-go vet ./...`
  - `gofmt -l backend-go` (must print nothing)
- Postgres-backed tests skip unless `LINKHOP_TEST_DATABASE_URL` is set, like `internal/db/db_test.go`. Start one with `podman run -d --rm -p 127.0.0.1:55432:5432 -e POSTGRES_PASSWORD=linkhop -e POSTGRES_USER=linkhop -e POSTGRES_DB=linkhop docker.io/postgres:16-alpine` and set `LINKHOP_TEST_DATABASE_URL=postgres://linkhop:linkhop@127.0.0.1:55432/linkhop`.
- Bugs that predate this branch get named in the task report, not fixed, except the ones this plan fixes on purpose (Task 1).
- Out of scope, left to Paul as the cutover decision: switching the Helm chart image and migration job, switching the frontend CI's `openapi.json` export to Go, deleting `backend/`. The plan ends with a Go backend verified side by side.
- Large scratch output goes to `~/.cache/scratch/<topic>`, not `/tmp`.

## Review Focus

1. **Behind the ingress, the rate limit keys on the real client and share URLs say `https`.** Python runs uvicorn with `--proxy-headers --forwarded-allow-ips=$LINKHOP_FORWARDED_ALLOW_IPS` (default `127.0.0.1`). Go must honour `X-Forwarded-For`/`X-Forwarded-Proto` only from those peers. Test in Task 9.
2. **API keys created by the Python CLI keep working.** Their hashes are argon2-cffi PHC strings. Test with a real argon2-cffi hash in Task 7.
3. **Targets come out in adapter order, not alphabetical.** `encoding/json` sorts map keys, and the frontend renders `Object.entries(targets)`. Test in Task 1 and again on the wire in Task 10.
4. **The deployed secret `LINKHOP_DATABASE_URL=postgresql+asyncpg://…` still connects.** pgx does not know the `+asyncpg` dialect suffix. Test in Task 2.
5. **A client that closes an SSE stream mid-way stops the work.** Adapter calls see a cancelled context, the handler returns, nothing panics or leaks a goroutine. Test in Task 10 (convert stream) and Task 13 (playlist stream).

---

## File Structure

```
backend-go/
  main.go                       CLI entry: serve (default), migrate, key, discord, openapi   (Task 16)
  Dockerfile                    multi-stage, distroless, port 8080                          (Task 16)
  internal/
    models/api.go               fix JSON names, ordered TargetMap                           (Task 1)
    adapters/registry.go        ordered adapter set                                         (Task 1)
    adapters/playlist.go        Playlist types + PlaylistFetcher interface                  (Task 13)
    adapters/{deezer,spotify,tidal,youtubemusic}/playlist.go                                (Task 13)
    apperr/apperr.go            AppError, SourceNotFound, Classify                          (Task 1)
    config/config.go            Settings from env and .env                                  (Task 2)
    matching/matching.go        title/artist scoring                                        (Task 3)
    metrics/metrics.go          Prometheus text registry                                    (Task 4)
    pipeline/pipeline.go        resolve source, search targets, alternatives                (Task 5)
    cache/cache.go              Redis JSON cache                                            (Task 6)
    ratelimit/ratelimit.go      fixed-window limiter                                        (Task 6)
    apikeys/apikeys.go          create/verify/revoke/list, argon2 PHC                       (Task 7)
    shortlinks/shortlinks.go    short-link expansion with hop allowlists                    (Task 8)
    playlists/playlists.go      playlist URL parsing and dispatch                           (Task 13)
    ogimage/ogimage.go          1200x630 PNG card                                           (Task 14)
    discord/discord.go          signature check, commands, embeds                           (Task 15)
    server/
      server.go                 Deps, New, route table, error writing                       (Task 9)
      middleware.go             proxy headers, CORS, request id, access log, rate limit     (Task 9)
      params.go                 query validation helpers                                    (Task 9)
      openapi.go                spec builder                                                (Task 9, grown per route)
      ops.go                    health, services, metrics, opensearch                       (Task 9)
      convert.go                convert, convert/stream, api/v1/c/{id}                      (Task 10)
      sse.go                    SSE writer                                                  (Task 10)
      search.go match.go batch.go                                                           (Task 11)
      redirect.go                                                                           (Task 12)
      playlist.go                                                                           (Task 13)
      sharepage.go                                                                          (Task 14)
      discord.go                                                                            (Task 15)
.github/workflows/backend-go.yml                                                            (Task 16)
```

---

### Task 1: Foundation: API model fixes, ordered targets, adapter registry, app errors

Ports: `models/api.py`, `errors.py`, the ordering half of `deps.py`.

**Files:**
- Modify: `backend-go/internal/models/api.go`
- Create: `backend-go/internal/models/targetmap.go`, `backend-go/internal/models/targetmap_test.go`
- Create: `backend-go/internal/adapters/registry.go`, `backend-go/internal/adapters/registry_test.go`
- Create: `backend-go/internal/apperr/apperr.go`, `backend-go/internal/apperr/apperr_test.go`

**Interfaces:**
- Produces:
  - `models.TargetMap` is an ordered map with `Set(id string, r TargetResult)`, `Get(id string) (TargetResult, bool)`, `Keys() []string`, `Len() int`, `All() iter.Seq2[string, TargetResult]`, `Filter(keep func(string) bool) TargetMap`. `MarshalJSON` writes keys in insertion order; `UnmarshalJSON` keeps document order.
  - `models.ConvertResponse.Targets` becomes `TargetMap`.
  - `models.SearchResponse{Results []SearchResult "json:results"}`.
  - `models.ServicesResponse{Services []ServiceInfo "json:services"}` replaces the self-referencing `ServiceResponse`.
  - `models.BatchConvertRequest.Share` becomes `bool`.
  - `adapters.Registry` with `NewRegistry(list ...ServiceAdapter) *Registry`, `Get(id string) (ServiceAdapter, bool)`, `IDs() []string` (registration order), `Len() int`, `Fingerprint() string` (sorted IDs joined by `+`).
  - `apperr.Error{Code string; Status int; Message string; Headers map[string]string}` implementing `error`. `apperr.New(code string, status int, message string) *Error`.
  - `apperr.SourceNotFound(format string, args ...any) error` returns a `*apperr.NotFoundError`.
  - `apperr.Classify(err error) (status int, body models.ErrorBody, headers map[string]string)`. It maps `*apperr.Error` to its own fields, anything wrapping `urlparser.ErrUnsupportedURL` to 400 `unsupported_service`, `*apperr.NotFoundError` to 404 `source_unavailable`, and everything else to 500 `server_error`. For the 500 case the message is the error text, as Python's batch does.

- [ ] **Step 1: Write the failing tests**

```go
func TestTargetMapMarshalKeepsInsertionOrder(t *testing.T) {
	var m models.TargetMap
	m.Set("tidal", models.TargetResult{Status: models.StatusOK})
	m.Set("deezer", models.TargetResult{Status: models.StatusNotFound})
	m.Set("apple_music", models.TargetResult{Status: models.StatusError})
	b, _ := json.Marshal(m)
	// keys must appear as tidal, deezer, apple_music
	if !regexp.MustCompile(`^\{"tidal":.*"deezer":.*"apple_music":`).Match(b) { t.Fatalf("order lost: %s", b) }
}
func TestTargetMapRoundTripKeepsDocumentOrder(t *testing.T) { /* unmarshal {"b":…,"a":…} then Keys() == [b a] */ }
func TestTargetMapFilter(t *testing.T) { /* Filter keeps order, drops others */ }
func TestSearchAndServicesResponseFieldNames(t *testing.T) {
	// json.Marshal(models.SearchResponse{}) contains `"results":`
	// json.Marshal(models.ServicesResponse{}) contains `"services":`
}
func TestRegistryKeepsRegistrationOrder(t *testing.T) { /* IDs() == [spotify deezer tidal]; Fingerprint() == "deezer+spotify+tidal" */ }
func TestClassify(t *testing.T) {
	// apperr.New("rate_limited", 429, "rate limit exceeded") -> 429, rate_limited, headers passed through
	// fmt.Errorf("x: %w", urlparser.ErrUnsupportedURL)       -> 400, unsupported_service
	// apperr.SourceNotFound("source not found: a/b/c")       -> 404, source_unavailable, "source not found: a/b/c"
	// errors.New("boom")                                      -> 500, server_error, "boom"
}
```

- [ ] **Step 2: Run and confirm failure**

Run: `go -C backend-go test ./internal/models/ ./internal/adapters/ ./internal/apperr/`
Expected: build failure. TargetMap, Registry and apperr are undefined.

- [ ] **Step 3: Implement**

`TargetMap` is a slice of keys plus a map. An empty map marshals as `{}`, never `null`, because Python always sends an object. `TargetResult.Artists` and `Alternatives` keep their `null`-when-absent behaviour. Also check `ConvertResponse`, `SourceContent` and `PlaylistTrackResult` against `api.py` field by field (`artwork` defaults to `""`, `truncated` to `false`).

- [ ] **Step 4: Run and confirm pass**

Run: `go -C backend-go test -race ./internal/models/ ./internal/adapters/ ./internal/apperr/`
Expected: PASS.

- [ ] **Step 5: Commit**

`fix(backend-go): match the API models to the Python wire format`. The body says why `targets` needs an ordered map.

---

### Task 2: Config

Ports: `config.py`, plus uvicorn's `--forwarded-allow-ips`.

**Files:**
- Create: `backend-go/internal/config/config.go`, `backend-go/internal/config/config_test.go`

**Interfaces:**
- Produces:
  - `config.Settings` has these fields, with defaults copied from `config.py`:
    - `DatabaseURL, RedisURL string`
    - `RateAnonymousPerMinute, RateWithKeyPerMinute int`
    - `CacheTTL time.Duration`
    - `EnableSpotify … EnableQobuz bool`
    - `SpotifyClientID, SpotifyClientSecret, TidalClientID, TidalClientSecret, TidalCountry, SoundCloudClientID, QobuzAppID, AppleMusicStorefront string`
    - `FrontendURL, DiscordPublicKey string`
    - `CORSAllowOrigins []string`
    - `LogLevel string`
    - `ForwardedAllowIPs []string` (env `LINKHOP_FORWARDED_ALLOW_IPS`, default `127.0.0.1`, comma-separated, `*` allowed)
    - `Addr string` (env `LINKHOP_ADDR`, default `:8080`)
  - `config.Load(getenv func(string) string) (Settings, error)`
  - `config.LoadDotEnv(path string) error` reads `KEY=VALUE` lines (with `#` comments and optional quotes) and sets only variables that are not already set. A missing file is not an error.
  - `(Settings) PgxURL() string` strips a `+<driver>` suffix from the scheme: `postgresql+asyncpg://` becomes `postgresql://`.

- [ ] **Step 1: Write the failing tests**

```go
func TestLoadDefaults(t *testing.T)              // empty env: RateAnonymousPerMinute 20, RateWithKeyPerMinute 300, CacheTTL 604800s, TidalCountry "DE", AppleMusicStorefront "de", CORSAllowOrigins ["*"], ForwardedAllowIPs ["127.0.0.1"], Addr ":8080", all Enable* true
func TestLoadAliases(t *testing.T)               // LINKHOP_RATE_ANONYMOUS=5 and LINKHOP_RATE_ANONYMOUS_PER_MINUTE=7 each work alone; same for RATE_WITH_KEY and CACHE_TTL(_SECONDS)
func TestLoadIsCaseInsensitive(t *testing.T)     // pydantic-settings case_sensitive=False: linkhop_tidal_country=se is read
func TestLoadBools(t *testing.T)                 // LINKHOP_ENABLE_QOBUZ accepts false/0/no/off and true/1/yes/on (pydantic's set); "maybe" is an error naming the variable
func TestLoadCORSCSV(t *testing.T)               // " https://a.example , ,https://b.example" -> [https://a.example https://b.example]
func TestPgxURLStripsDriverSuffix(t *testing.T)  // postgresql+asyncpg://u:p@h:5432/d -> postgresql://u:p@h:5432/d; postgres://… unchanged
func TestLoadDotEnvDoesNotOverride(t *testing.T) // file sets A=1 and B="2"; env already has A=9 -> A stays 9, B becomes 2
```

Case-insensitive lookup means `Load` scans `os.Environ()`-style pairs. Give it `getenv` for the simple path, plus `config.LoadFrom(environ []string)`, and have both share the parsing.

- [ ] **Step 2: Run and confirm failure**

Run: `go -C backend-go test ./internal/config/`. Expected: build failure.

- [ ] **Step 3: Implement**, stdlib only.
- [ ] **Step 4: Run and confirm pass.**
- [ ] **Step 5: Commit** `feat(backend-go): read settings from the environment`.

---

### Task 3: Matching

Ports: `matching.py`. Carries over: every case in `backend/tests/test_matching.py`.

**Files:**
- Create: `backend-go/internal/matching/matching.go`, `backend-go/internal/matching/matching_test.go`, `backend-go/internal/matching/sequencematcher.go`

**Interfaces:**
- Produces:
  - `matching.TitleSimilarity(a, b string) float64`
  - `matching.ArtistOverlap(a, b []string) float64`
  - `matching.DurationScore(a, b *int) float64`
  - `matching.ScoreCandidate(source, candidate models.ResolvedContent, match models.MatchType) float64`, rounded to 3 places like Python
  - `matching.ThresholdStatus(confidence float64) models.Status` returns `StatusOK` at ≥ 0.7, `StatusOKLow` at ≥ 0.4, otherwise `StatusNotFound`

The scores must equal Python's to three decimals. That needs two pieces of work:

1. **difflib.** `sequencematcher.go` is a port of `difflib.SequenceMatcher(None, a, b).ratio()`, autojunk included. Python enables autojunk for sequences of 200+ elements. Compare by rune, because Python strings index by code point.
2. **Normalisation.** `_normalize` does NFKD, drops combining marks, replaces `[^\w\s]` with spaces under Unicode semantics, collapses whitespace and lowercases. Use `golang.org/x/text/unicode/norm` (already an indirect dependency; promote it to direct) and `unicode.IsLetter/IsDigit/IsMark` plus `_` for `\w`.

- [ ] **Step 1: Write the failing tests.** Port each `test_matching.py` case as a table row with the expected float. Then add a parity table generated from Python. With system python3 and `PYTHONPATH=backend/src` (matching.py needs only the stdlib), print `title_similarity`, `score_candidate` and `artist_overlap` for at least these inputs:
   - `"Café del Mar"` vs `"Cafe Del Mar"`
   - `"Song (feat. X)"` vs `"Song"`
   - `"Song - Live"` vs `"Song"`
   - `"Song (Remastered 2011)"` vs `"Song"`
   - `"A feat. B"` artists vs `["A","B"]`
   - `"Nightcall"` vs `"Nightcall (Live)"`
   - a 250-character title vs itself with one char changed (exercises autojunk)
   - `"Ça plane pour moi"` vs `"Ca plane pour moi"`
   - an empty title
   - track durations 0 / 4 / 11 s apart
   - album versus album with no durations

   Paste the printed values as the expected column. Comparisons use `math.Abs(got-want) < 1e-9` on the rounded value.
- [ ] **Step 2: Run and confirm failure.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run and confirm pass.**
- [ ] **Step 5: Commit** `feat(backend-go): port title and artist matching`.

---

### Task 4: Metrics

Ports: `metrics.py`.

**Files:**
- Create: `backend-go/internal/metrics/metrics.go`, `backend-go/internal/metrics/metrics_test.go`

**Interfaces:**
- Produces:
  - `metrics.Registry`, safe for concurrent use; `metrics.New() *Registry`
  - `(r) ObserveAdapter(adapter, operation string, d time.Duration, ok bool)`
  - `(r) ObserveMatch(service, outcome string)`
  - `(r) ObserveCache(hit bool)`
  - `(r) ObserveDiscord(command, status string)`
  - `(r) Render() string`

- [ ] **Step 1: Write the failing test.** `TestRenderMatchesPythonFormat` makes a fixed sequence of observations and compares against a golden string printed by `MetricsRegistry().render()` in Python for the same sequence. The sequence is: adapter deezer/search 0.07 s ok, deezer/search 3 s error, spotify/resolve 0.2 s ok; match deezer isrc; cache hit, miss, miss; discord slash ok. The golden pins bucket labels (`0.05`, `0.1`, `0.25`, `0.5`, `1.0`, `2.5`, `5.0`, `10.0`, `+Inf`; note Python prints `1.0`, not `1`), `%.6f` sums, sorted label order and label escaping. Add `TestRenderEscapesLabels` for a value containing `"`, `\` and a newline.
- [ ] **Step 2–4:** fail, implement, pass.
- [ ] **Step 5: Commit** `feat(backend-go): add Prometheus metrics registry`.

---

### Task 5: Pipeline

Ports: `pipeline.py`. Carries over: `backend/tests/test_pipeline.py` and `test_pipeline_exposes_alternatives` from `test_l2_features.py`.

**Files:**
- Create: `backend-go/internal/pipeline/pipeline.go`, `backend-go/internal/pipeline/pipeline_test.go`

**Interfaces:**
- Consumes: `adapters.Registry`, `matching.ScoreCandidate`, `matching.ThresholdStatus`, `metrics.Registry` (may be nil), `apperr.SourceNotFound`.
- Produces:
  - `pipeline.Outcome` is the Go `TargetOutcome`, with fields `Status models.Status; URL *string; Confidence *float64; Match *models.MatchType; Message, Title *string; Artists []string; PreviewURL *string; Alternatives []Outcome`.
  - `pipeline.Result{Source models.ResolvedContent; Targets []Named; PreviewURL *string}` with `Named{ID string; Outcome Outcome}`, in registration order.
  - `pipeline.New(reg *adapters.Registry, m *metrics.Registry) *Pipeline`
  - `(p) ResolveSource(ctx, parsed adapters.ParsedURL) (models.ResolvedContent, error)`. A nil result or unknown service is `apperr.SourceNotFound` with Python's exact messages.
  - `(p) TargetIDs(parsed adapters.ParsedURL) []string`
  - `(p) SearchTargets(ctx, source models.ResolvedContent, parsed adapters.ParsedURL) <-chan Named`. One goroutine per target sends in completion order and closes the channel when all are done or ctx is cancelled. No goroutine may block forever on send after cancellation.
  - `(p) Convert(ctx, parsed) (Result, error)`
  - `pipeline.PreviewURL(source models.ResolvedContent, targets []Outcome) *string`
  - `(o Outcome) ToModel() models.TargetResult`, which is `_target_model`: `Alternatives` stays nil when empty.

- [ ] **Step 1: Write the failing tests.** Port every `test_pipeline.py` case with fake adapters that implement `adapters.ServiceAdapter`. Add:
  - `TestSearchTargetsStopsOnCancel`: two adapters block until ctx is done. Cancel, drain the channel, then assert it closed within 1 s and both adapters saw `ctx.Err() != nil`.
  - `TestAdapterPanicIsAnErrorOutcome`: Python's `except Exception` catches every adapter bug, so a panicking adapter yields `status: error` and `message: "unexpected: …"` instead of crashing the process.
  - `TestMetricsObserved`: label `isrc` for an ISRC hit, `not_found` for none, `error` for AdapterError.
- [ ] **Step 2–4:** fail, implement, pass. The hit resolution in `_search_one_inner` runs concurrently, as `asyncio.gather` does; a failed resolve drops that hit.
- [ ] **Step 5: Commit** `feat(backend-go): port the conversion pipeline`.

---

### Task 6: Cache and rate limiter

Ports: `cache.py`, `ratelimit.py`.

**Files:**
- Create: `backend-go/internal/cache/cache.go`, `cache_test.go`, `backend-go/internal/ratelimit/ratelimit.go`, `ratelimit_test.go`

**Interfaces:**
- Produces:
  - `cache.New(rdb redis.UniversalClient, defaultTTL time.Duration) *Cache`
  - `(c) Get(ctx, key string, out any) (bool, error)`, which decodes JSON into `out`; a missing key returns false
  - `(c) Set(ctx, key string, v any, ttl time.Duration) error`, where ttl 0 means the default
  - `(c) TTL(ctx, key string) (int, error)` returns Redis's raw seconds, including -1 and -2
  - `(c) Ping(ctx) bool`
  - `cache.ConvertKey(services []string, service, typ, id string) string`
  - `ratelimit.Decision{Allowed bool; Limit, Remaining, RetryAfter int}`
  - `ratelimit.New(rdb redis.UniversalClient, anonymous, withKey int) *Limiter` with an unexported `now func() time.Time` for tests
  - `(l) Check(ctx, identifier string, authenticated bool, override *int) (Decision, error)` runs INCR plus EXPIRE 90 in one pipeline on key `rl:<identifier>:<unix/60>`. `RetryAfter = max(1, 60 - unix%60)`.

- [ ] **Step 1: Write the failing tests** against miniredis:
  - `TestConvertKeyMatchesPython`: `ConvertKey([]string{"tidal","deezer"}, "spotify", "track", "x") == "cache:deezer+tidal:spotify:track:x"`.
  - `TestSetUsesDefaultTTL` and `TestSetHonoursTTL`.
  - `TestGetReadsPythonJSON`: the value is `json.dumps({"a": [1, 2], "b": None})`, written raw into miniredis.
  - `TestPingFalseWhenDown`: close miniredis.
  - `TestLimiterWindow`: the 21st anonymous call in one minute is not allowed, Remaining is 0 and RetryAfter equals the seconds left. Advancing `now` past the minute opens a new window, the key carries a TTL of 90, and an override replaces the base limit.
- [ ] **Step 2–4:** fail, implement, pass.
- [ ] **Step 5: Commit** `feat(backend-go): add Redis cache and rate limiter`.

---

### Task 7: API keys

Ports: `api_keys.py`. Carries over: `backend/tests/test_api_keys.py`.

**Files:**
- Create: `backend-go/internal/apikeys/apikeys.go`, `apikeys_test.go`, `argon2.go`, `argon2_test.go`

**Interfaces:**
- Consumes: `db.Queries` methods `CreateAPIKey`, `GetActiveAPIKeyByPrefix`, `RevokeAPIKey` and `ListAPIKeys`, through `apikeys.Store` (an interface with exactly those four signatures).
- Produces:
  - `apikeys.New(s Store) *Service`
  - `(s) Create(ctx, note *string, override *int32) (plain string, key db.APIKey, err error)`. The key is `lhk_` plus 32 characters drawn from `[A-Za-z0-9]` with `crypto/rand`, the prefix is the first 12 characters, the ID is a UUIDv4 string (from `crypto/rand`; no uuid dependency).
  - `(s) Verify(ctx, presented string) (*db.APIKey, error)` returns nil for a length outside 12–128, an unknown prefix, a revoked key or a mismatch. On a prefix miss it still verifies against a dummy hash. A missing row (`pgx.ErrNoRows`) is not an error.
  - `(s) Revoke(ctx, id string) (int64, error)`
  - `(s) List(ctx) ([]db.APIKey, error)`
  - `hashKey(plain string) (string, error)` writes `$argon2id$v=19$m=65536,t=3,p=4$<salt b64 raw std>$<hash b64 raw std>` with a 16-byte salt and a 32-byte key, which are argon2-cffi's defaults.
  - `verifyKey(encoded, plain string) (bool, error)` parses any argon2id PHC string, using its m, t, p and key length, and compares in constant time.

- [ ] **Step 1: Write the failing tests**
  - `TestVerifyAcceptsArgon2CffiHash`: `verifyKey("$argon2id$v=19$m=65536,t=3,p=4$wJhLMZy1vtSB/lbTC5g7ww$haxEkXHsj2Z2mb6dkWMP25g84lVzP989NYzbYOomT4s", "lhk_abcdefghABCDEFGH0123456789abcdef")` is true, and false for the same string with the last character changed. This fixture came from argon2-cffi 25.1 `PasswordHasher().hash(...)` on 2026-12-20.
  - `TestHashRoundTrip` and `TestHashFormat` check the prefix `$argon2id$v=19$m=65536,t=3,p=4$`.
  - The cases from `test_api_keys.py`, run with an in-memory `Store` fake: create then verify, a wrong suffix, revoked, too short, 10 000 characters, revoking an unknown ID returns 0.
  - One check in the other direction, run once and recorded in the commit body, not kept as a test: take a hash produced by `hashKey` and verify it with argon2-cffi from a scratch venv (`python3 -m venv ~/.cache/scratch/argon2/venv && …/pip install 'argon2-cffi==25.1.*'`), then delete the venv.
- [ ] **Step 2–4:** fail, implement, pass.
- [ ] **Step 5: Commit** `feat(backend-go): add API key service compatible with existing hashes`.

---

### Task 8: Short links

Ports: `short_links.py`. Carries over: `backend/tests/test_short_links.py` and `test_short_links_expand_aggregators_and_new_shorteners`.

**Files:**
- Create: `backend-go/internal/shortlinks/shortlinks.go`, `shortlinks_test.go`

**Interfaces:**
- Produces:
  - `shortlinks.IsShortLink(raw string) bool`
  - `shortlinks.Expand(ctx, client *http.Client, raw string) (string, error)`. Errors wrap `urlparser.ErrUnsupportedURL` with Python's three messages. Expand must not follow redirects itself: it clones the client with `CheckRedirect` returning `http.ErrUseLastResponse` and checks every hop against the allowlist for the starting host. It reads at most 1 MiB of a landing page.

- [ ] **Step 1: Write the failing tests** with an `httptest.Server` and a transport that maps real hostnames to it. Port every Python case. Add:
  - A redirect to `http://` is refused.
  - A relative `Location` resolves against the current URL.
  - Six hops end with "short link redirects too often".
  - `apple.co` redirecting to `open.spotify.com` is refused, since each shortener has its own allowlist.
- [ ] **Step 2–4:** fail, implement, pass.
- [ ] **Step 5: Commit** `feat(backend-go): expand short links`.

---

### Task 9: Server skeleton, middleware, ops routes, OpenAPI builder

Ports: `main.py` (app wiring), `middleware.py`, `errors.py` handlers, `routes/health.py`, `routes/services.py`, `routes/metrics.py` and `routes/opensearch.py`. Carries over: `test_middleware.py`, `test_errors.py`, `test_metrics_and_headers.py`, `routes/test_health.py`, `routes/test_services.py` and `routes/test_opensearch.py`.

**Files:**
- Create: `backend-go/internal/server/{server.go,middleware.go,params.go,ops.go,openapi.go}` and tests `{server_test.go,middleware_test.go,ops_test.go,openapi_test.go}`, plus `backend-go/internal/server/fakes_test.go` (shared fakes)

**Interfaces:**
- Consumes: everything from Tasks 1–8.
- Produces:
  - `server.ShareStore` interface: `GetOrCreateShortID(ctx, db.ConversionSource) (string, error)`, `LookupConversion(ctx, shortID string) (db.Conversion, error)`, `PeekConversion(ctx, shortID string) (db.Conversion, error)`. `*db.Queries` satisfies it, and `pgx.ErrNoRows` means not found.
  - `server.KeyVerifier` interface: `Verify(ctx, presented string) (*db.APIKey, error)`.
  - `server.Deps` fields:
    - `Settings config.Settings`
    - `Adapters *adapters.Registry`
    - `Cache *cache.Cache`
    - `Limiter *ratelimit.Limiter`
    - `Keys KeyVerifier`
    - `Shares ShareStore`
    - `PingDB func(context.Context) error`
    - `HTTP *http.Client`
    - `Metrics *metrics.Registry`
    - `Logger *slog.Logger`
    - `Version string`
  - `server.New(d Deps) *Server`. `*Server` implements `http.Handler` and has `Wait()`, which blocks until background work (Discord follow-ups) has finished.
  - `server.Spec(version string) ([]byte, error)` returns the OpenAPI 3.1 JSON. Each route task registers its operation in `openapi.go`.
  - Internal conventions every later task uses:
    - `type handler func(w http.ResponseWriter, r *http.Request) error`.
    - `s.handle(pattern string, h handler, opts ...routeOpt)` wraps the handler. A returned error goes through `apperr.Classify` into the error body with its headers; a 500 is logged with the request ID.
    - `withRateLimit()` is a route option.
    - `writeJSON(w, status, v)`.
    - `requestOrigin(r) string` returns `scheme://host`. The scheme comes from `X-Forwarded-Proto` when the peer is trusted, otherwise from TLS. The host comes from the Host header, as uvicorn does.
    - `clientIP(r) string` reads `X-Forwarded-For` right to left and takes the first address that is not trusted, but only when the peer is in `ForwardedAllowIPs` (`*` trusts every peer). Otherwise it is the `RemoteAddr` host.
    - `params.go` holds query helpers: `requiredString(q, name, min, max)`, `optionalString(q, name, min, max)`, `enum(q, name, def, allowed...)`, `intRange(q, name, def, min, max)` and `boolParam(q, name)`. `boolParam` uses FastAPI's truthy set: `1,true,on,yes` / `0,false,off,no`, case-insensitive.
  - A validation failure returns 422 `{"error":{"code":"invalid_request","message":"<param>: <reason>"}}`. Python returns 422 with FastAPI's `detail` list; the frontend reads `error.message ?? detail`, so the new shape keeps working there. Say this in the commit body.
  - Rate-limit behaviour as in `middleware.py`:
    - An `X-API-Key` that fails verification is 401 `invalid_api_key`.
    - A valid key uses identifier `key:<id>` and its override; otherwise the identifier is `ip:<clientIP>`.
    - `X-RateLimit-Limit` and `X-RateLimit-Remaining` go on every response of a rate-limited route, streams included.
    - 429 `rate_limited` carries the same headers plus `Retry-After`.
  - Middleware chain: request ID (from `X-Request-ID`, else 16 random hex characters, into `logging.WithRequestID`), access log line (method, path, status, duration_ms), CORS, mux.
  - CORS as Starlette does it:
    - With origins `["*"]`: `Access-Control-Allow-Origin: *`.
    - With a list: echo the request Origin when listed, and add `Vary: Origin`.
    - Preflight (`OPTIONS` with `Access-Control-Request-Method`) answers 200 with `Access-Control-Allow-Methods: GET, POST`, `Access-Control-Allow-Headers: X-API-Key, Content-Type` and `Access-Control-Max-Age: 600`.
    - Simple responses expose `X-RateLimit-Limit, X-RateLimit-Remaining, Retry-After`.
  - Routes in this task:
    - `GET /api/v1/health`: 200 or 503 with `HealthResponse`.
    - `GET /api/v1/services`: in registry order, with names from `_NAMES`. Export `server.ServiceName(id string) string` and `server.KnownServices`.
    - `GET /api/v1/metrics`: `text/plain; version=0.0.4; charset=utf-8`.
    - `GET /api/v1/opensearch.xml`: same template, origin from `requestOrigin`.
    - `GET /api/v1/openapi.json`.
    - No Swagger UI. FastAPI's `/api/v1/docs` pulls its assets from a CDN, and nothing in the repo links to it. Name this in the report.

- [ ] **Step 1: Write the failing tests**
  - Port the cases from the Python test files listed above.
  - `TestClientIPTrustsOnlyConfiguredProxies`:
    - Peer `10.0.0.5` with `X-Forwarded-For: 1.2.3.4` and `ForwardedAllowIPs=["127.0.0.1"]` gives `10.0.0.5`.
    - The same request with `["10.0.0.0/8"]` gives `1.2.3.4`.
    - `X-Forwarded-For: 6.6.6.6, 1.2.3.4` with peer `10.0.0.5` trusted gives `1.2.3.4`.
    - `["*"]` trusts any peer.
  - `TestRequestOriginUsesForwardedProto`: from a trusted peer the origin is `https://linkhop.example`; from an untrusted peer it is `http://…`.
  - `TestRateLimitKeysOnForwardedClient`: two different `X-Forwarded-For` clients behind one trusted proxy get separate budgets.
  - `TestCORSStarletteBehaviour` covers the cases above.
  - `TestValidationError422`.
  - `TestSpecSchemaNames`: decode `Spec("test")` and check that `components.schemas` contains at least ConvertResponse, ServicesResponse, ServiceInfo, TargetResult, SearchResponse, SearchResult, BatchConvertItem, BatchConvertResponse, BatchConvertRequest, PlaylistMeta, PlaylistTrackResult, PlaylistResponse, SourceContent, CacheInfo, ShareInfo, ErrorBody and HealthResponse. Those are the names `frontend/src/lib/api/types.ts` imports. Also check that `TargetResult.alternatives` and `ConvertResponse.targets` are an object with `additionalProperties` → TargetResult.
- [ ] **Step 2: Run and confirm failure.**
- [ ] **Step 3: Implement.**
  - Schema names come out unprefixed through `jsonschema.InterceptDefName`. `TargetMap` implements `jsonschema.Exposer` (or `PrepareJSONSchema`) to describe itself as `object` with `additionalProperties: TargetResult`.
  - Required, optional and nullable follow pydantic: a field with a default is not in `required`, and `X | None` is nullable.
  - Use struct tags (`required:"true"`, `nullable:"true"`, `enum:"…"`) on the models instead of hand-written schema.
- [ ] **Step 4: Run and confirm pass.**
- [ ] **Step 5: Commit** `feat(backend-go): add HTTP server with middleware and ops routes`.

---

### Task 10: Convert, convert stream, share lookup

Ports: `routes/convert.py`, `routes/share.py`, `short_id.py` (lookup and peek semantics). Carries over: `routes/test_convert.py`, `routes/test_convert_stream.py`, `routes/test_share.py` and `test_short_id.py` (the parts that are not already covered by `internal/db/db_test.go`).

**Files:**
- Create: `backend-go/internal/server/{convert.go,sse.go,convert_test.go,share_test.go}`

**Interfaces:**
- Produces, for Tasks 11–15:
  - `(s *Server) convert(ctx context.Context, r *http.Request, rawURL string, targets []string, share bool) (*models.ConvertResponse, error)`. This is `convert_view`. It covers identifier lookup (`_resolve_identifier`, in the order deezer, spotify, tidal, qobuz, apple_music, then the rest), short-link expansion through the cache key `short:<url>`, the cache read and write, the pipeline, target filtering and share creation (URL `<origin>/c/<id>`).
  - `(s *Server) parse(ctx, raw string) (adapters.ParsedURL, string, error)`, which is `_parse`.
  - `sse.go`: `newSSE(w http.ResponseWriter) (*sseWriter, error)` sets `Content-Type: text/event-stream`, `Cache-Control: no-cache` and `X-Accel-Buffering: no`. `(e *sseWriter) send(event string, data any) error` writes `event: <e>\ndata: <json>\n\n` and flushes.
  - Routes:
    - `GET /api/v1/convert` (rate-limited) with query `url` (required), `targets`, `share`.
    - `GET /api/v1/convert/stream` (rate-limited).
    - `GET /api/v1/c/{short_id}` (rate-limited): `LookupConversion` increments `access_count`, then the handler converts and sets `opens`. A missing short ID is 404 `share_not_found`.
  - The cache stores `{"source": SourceContent, "targets": TargetMap}`, the shape Python writes. A Python-written entry must decode.
  - `cache.ttl_seconds` is `max(0, TTL)` on a hit and `CacheTTL` seconds on a miss.
  - The stream resolves the source before writing the first byte, so an unknown source is still a plain 404. Then it sends `source` (`{"source", "pending"}`), one `target` per service (`{"service", "result"}`) and finally `done` (the full ConvertResponse). A cached stream replays the same three events.
  - Register both operations in `openapi.go`. The stream is documented as `text/event-stream` with no schema, as FastAPI did.

- [ ] **Step 1: Write the failing tests.** Port the Python test cases. Use fake adapters in a registry, miniredis, and an in-memory `ShareStore`. Add:
  - `TestConvertTargetsInRegistryOrder`: with adapters registered as spotify, deezer, tidal, apple_music and the source on Deezer, the raw response body has the `targets` keys in the order spotify, tidal, apple_music.
  - `TestConvertReadsPythonCacheEntry`: a cache value captured from Python's `_store` is written into miniredis; the response is `cache.hit=true` with the same source and targets, in the same order.
  - `TestConvertStreamStopsWhenClientLeaves`: fake target adapters block on ctx. Start the request with a cancellable context, read the `source` event, cancel, and assert that the handler returns within 1 s, every adapter saw cancellation and nothing was cached.
  - `TestShareURLUsesForwardedProto`: from a trusted proxy with `X-Forwarded-Proto: https`, `share.url` starts with `https://`.
- [ ] **Step 2–4:** fail, implement, pass.
- [ ] **Step 5: Commit** `feat(backend-go): serve convert, convert stream and share lookups`.

---

### Task 11: Search, match, batch

Ports: `routes/search.py`, `routes/match.py`, `routes/batch.py`. Carries over: `routes/test_search.py`, `routes/test_match.py` and `routes/test_batch.py`.

**Files:**
- Create: `backend-go/internal/server/{search.go,match.go,batch.go}` plus their `_test.go`

**Interfaces:**
- Consumes: `s.convert`, `matching`, `adapters.TextSearcher`.
- Produces:
  - `(s *Server) resolveMetadataURL(ctx, contentType models.ContentType, title, artist, album *string) (string, error)`, used by Task 12.
  - `server.ExtractMusicLinks(text string) []string`, used by nothing else but exported for its own table test.
  - Routes:
    - `GET /api/v1/search` (rate-limited): `q` with 2–100 characters, whitespace collapsed. Cache key `search:<service>:<lower q>` with a TTL of 3600 s. 503 `search_unavailable` and 502 `search_failed` as in Python.
    - `GET /api/v1/match` (rate-limited): `type` defaults to `track`; `title` and `artist` take 1–200 characters; `album` ≤ 200.
    - `POST /api/v1/convert/batch` (rate-limited): body `BatchConvertRequest`. A decode failure is 422.
  - Batch rules:
    - At most 20 URLs, 4 at a time.
    - `urls` takes precedence over `text`; duplicates and blanks are dropped.
    - More than 20 `urls` is 400 `batch_too_large`. More than 20 links found in `text` are truncated with `truncated: true`.
    - An empty result is 400 `empty_batch`.
    - A failing item becomes `status: "error"` with `apperr.Classify`'s code and message.

  Port `_TOKEN_RE` to RE2. It has no lookaround, so `regexp` with `(?i)` works as written. `\b` in RE2 is ASCII-only, like Python's on these ASCII tokens.

- [ ] **Step 1: Write the failing tests** (the ported cases). Add `TestBatchItemsKeepInputOrder` with deliberately slow first items.
- [ ] **Step 2–4:** fail, implement, pass. Register the three operations in `openapi.go`.
- [ ] **Step 5: Commit** `feat(backend-go): serve search, metadata match and batch convert`.

---

### Task 12: Redirect routes

Ports: `routes/redirect.py`. Carries over: `routes/test_redirect.py`.

**Files:**
- Create: `backend-go/internal/server/{redirect.go,redirect_test.go}`

**Interfaces:**
- Consumes: `s.convert`, `s.resolveMetadataURL`, `ShareStore`, `KnownServices`.
- Produces three routes, all rate-limited, all answering 302, none in the OpenAPI document:
  - `GET /go/{service}`
  - `GET /c/{short_id}/{service}`
  - `GET /match`

  Python's behaviour carries over, including the fallbacks to `/c/<id>`, `/?q=…` and `/?url=…`. Build the query with `url.Values{}.Encode()`, which matches `urlencode` for these values.

- [ ] **Step 1–4:** port the tests, watch them fail, implement, watch them pass. Add `TestMuxRoutesOGBeforeService`: `GET /c/abc/og.png` must not reach the redirect handler. Until Task 14 adds the route, assert only that the redirect handler is not called. Task 14 extends this test.
- [ ] **Step 5: Commit** `feat(backend-go): serve redirect routes`.

---

### Task 13: Playlists

Ports: `playlists.py`, `routes/playlist.py`. Carries over: `routes/test_playlist.py` and any playlist cases in the adapter tests.

**Files:**
- Create: `backend-go/internal/adapters/playlist.go`
- Create: `backend-go/internal/adapters/deezer/playlist.go`, `spotify/playlist.go`, `tidal/playlist.go`, `youtubemusic/playlist.go`, each with `_test.go`
- Create: `backend-go/internal/playlists/{playlists.go,playlists_test.go}`
- Create: `backend-go/internal/server/{playlist.go,playlist_test.go}`

**Interfaces:**
- Produces:
  - `adapters.Playlist{Service, ID, URL, Title string; Owner *string; Artwork string; TotalTracks int; Tracks []PlaylistTrack}`
  - `adapters.PlaylistTrack{URL, Title string; Artists []string; Album *string; DurationMS *int; Artwork string}`
  - `adapters.PlaylistFetcher` interface: `Playlist(ctx context.Context, id string, limit int) (*Playlist, error)`. A nil playlist with a nil error means not found.
  - A `Playlist` method on the Deezer, Spotify, Tidal and YouTube Music adapters. Each uses the adapter's own `get`/`post` helper and base URL, so the existing httptest overrides keep working. Fields and fallbacks come from `_fetch_deezer`, `_fetch_spotify`, `_fetch_tidal` and `_fetch_youtube_music`.
  - YouTube Music has no ytmusicapi in Go. The `Playlist` method calls InnerTube `browse` with `browseId: "VL"+id`. Tracks come from `musicPlaylistShelfRenderer.contents[].musicResponsiveListItemRenderer`, read the way `resolveAlbum` already reads album tracks. The header comes from `musicResponsiveHeaderRenderer` or `musicDetailHeaderRenderer`. It follows `continuations` until `limit` tracks are collected. Record a fixture from a live call into `testdata/` and check it live once (report the playlist ID used).
  - `playlists.Parsed{Service, ID string}` and `playlists.ParseURL(raw string) (Parsed, error)`. Errors wrap `urlparser.ErrUnsupportedURL` with Python's messages.
  - `playlists.Fetch(ctx, reg *adapters.Registry, p Parsed, limit int) (*adapters.Playlist, error)`. If the adapter is missing or is not a `PlaylistFetcher`, the result is `apperr.SourceNotFound("<service> adapter is not configured")`. A nil playlist becomes `apperr.SourceNotFound("playlist not found: <service>/<id>")`.
  - This is a deliberate difference from Python. Python fetches Deezer playlists through the bare HTTP client even when the Deezer adapter is disabled; Go requires the adapter. Say so in the commit body.
  - Routes:
    - `GET /api/v1/playlist` (rate-limited): `url` required, `limit` 1–100 (default 50), `targets`.
    - `GET /api/v1/playlist/stream` (rate-limited): events `meta`, then `track` (`{"index","total","item"}`), then `done`.
    - Concurrency is 4. Item fallbacks follow `_convert_track`, and `truncated` is `total_tracks > len(tracks)`.

- [ ] **Step 1: Write the failing tests.**
  - The ported cases.
  - A `ParseURL` table copied from the Python regexes:
    - The `intl-de` Spotify path, the `spotify:playlist:` URI.
    - A Deezer path with a language prefix.
    - Tidal `browse` paths and UUIDs.
    - YouTube `OLAK5uy_` IDs, which are rejected because they are albums.
  - One fake-server test per adapter's `Playlist`.
  - `TestPlaylistStreamStopsWhenClientLeaves`, with the same shape as Task 10's test.
- [ ] **Step 2–4:** fail, implement, pass. Register both operations in `openapi.go`.
- [ ] **Step 5: Commit**, in two commits:
  - `feat(backend-go): fetch playlists from Deezer, Spotify, Tidal and YouTube Music`
  - `feat(backend-go): serve playlist conversion`

---

### Task 14: Share page, OG image, oEmbed

Ports: `routes/share_page.py`, `og_image.py`. Carries over: `routes/test_share_page.py`.

**Files:**
- Create: `backend-go/internal/ogimage/{ogimage.go,ogimage_test.go}`
- Create: `backend-go/internal/server/{sharepage.go,sharepage_test.go}`

**Interfaces:**
- Produces:
  - `ogimage.Render(title, subtitle string, services []string) []byte` encodes a 1200×630 RGB PNG.
  - Use `image/png` on an `image.RGBA`, or write the chunks by hand as Python does. Either is fine, but the pixels must equal Python's: same palette, same 5×7 font table, same layout constants, same truncation (title 38 characters, subtitle 48, at most 5 badges of 14 characters each).
  - Routes, none of them rate-limited:
    - `GET /c/{short_id}/og.png`: `PeekConversion`, then convert, then render, with `Cache-Control: public, max-age=3600`. A missing short ID is 404 `share_not_found`.
    - `GET /api/v1/oembed`: `url` required, `format` defaults to `json`; any other format is 501 `unsupported_format`. A path that is not `/c/<id>` is 400 `invalid_url`. Body fields as in Python. In the OpenAPI document, since Python lists it.
    - `GET /c/{short_id}`: HTML. The frontend shell is cached for 60 s, and a stale shell is kept when the refresh fails. Then the meta tags, the title replacement and the fallback page.
    - A missing short ID returns the shell with status 404.
    - A conversion error returns the shell unchanged, or the fallback page when there is no shell.
  - Escaping uses `html.EscapeString`, which matches `html.escape(quote=True)` on `& < > " '`. Check this in a test with a title containing all five.

- [ ] **Step 1: Write the failing tests**
  - The ported cases.
  - `TestRenderMatchesPythonPixels`: decode the Go PNG and compare its RGB bytes with `render_og_card("Nightcall", "Kavinsky", ["Spotify", "Deezer", "Apple Music"])`. Capture the Python output once into `testdata/og_nightcall.png` with system python3 and `PYTHONPATH=backend/src`; og_image needs only the stdlib. Compare decoded pixels, not file bytes, because the zlib streams may differ.
  - Extend `TestMuxRoutesOGBeforeService` from Task 12 to assert that `GET /c/abc/og.png` reaches the OG handler.
- [ ] **Step 2–4:** fail, implement, pass.
- [ ] **Step 5: Commit** `feat(backend-go): serve share page previews, OG image and oEmbed`.

---

### Task 15: Discord interactions

Ports: `routes/discord.py` and the Discord half of `cli.py`. Carries over: `routes/test_discord.py`.

**Files:**
- Create: `backend-go/internal/discord/{discord.go,discord_test.go}`
- Create: `backend-go/internal/server/{discord.go,discord_test.go}`

**Interfaces:**
- Produces:
  - `discord.Verify(publicKeyHex, signatureHex, timestamp string, body []byte) bool` uses `crypto/ed25519`. A malformed hex value or a wrong key length is false, never a panic.
  - `discord.Commands` is the command list as `[]map[string]any`, with values equal to Python's `COMMANDS` when compared as JSON.
  - `discord.LinkOf(data map[string]any, isMusicLink func(string) bool) (string, bool)`
  - `discord.Embed(c *models.ConvertResponse, serviceName func(string) string) map[string]any` and `discord.Components(c *models.ConvertResponse, shareLabel string, serviceName func(string) string) []map[string]any`
  - `discord.Texts(locale string) map[string]string`
  - `discord.PutCommands(ctx, client *http.Client, apiBase, appID, token, guildID string, commands []map[string]any) error`, used by Task 16's CLI. `apiBase` defaults to `https://discord.com/api/v10`; tests point it at an httptest server.
  - Route `POST /api/v1/discord/interactions`, not in the OpenAPI document and not rate-limited.
    - An empty public key is 404 `not_found`.
    - A bad signature is 401 `invalid_signature`. Read at most 1 MiB of the body.
    - PING answers `{"type":1}`.
    - APPLICATION_COMMAND answers `{"type":5}` and starts the follow-up in a goroutine tracked by the server's WaitGroup. The goroutine runs on `context.WithoutCancel(r.Context())` with a 5-minute timeout, because Discord's interaction token lives 15 minutes. It PATCHes `<apiBase>/webhooks/<app>/<token>/messages/@original` and records `metrics.ObserveDiscord`.
    - Anything else is 400 `unsupported_interaction`.
    - `Deps` gains `DiscordAPI string` (empty means the default) for tests.

- [ ] **Step 1: Write the failing tests**
  - The ported cases.
  - `TestVerifyRejectsGarbage` covers odd-length hex, a 31-byte key and an empty signature.
  - `TestCommandsMatchPython` compares against a JSON golden printed from Python's `COMMANDS`. Importing that module needs fastapi; if it is not installed, copy the literal from the source file and say so in the commit body.
  - `TestFollowUpSurvivesRequestEnd`: the PATCH arrives after the 200 response has been written and the request context is done.
  - `TestWaitBlocksUntilFollowUpDone`.
- [ ] **Step 2–4:** fail, implement, pass.
- [ ] **Step 5: Commit** `feat(backend-go): answer Discord commands`.

---

### Task 16: Binary, CLI, container, CI, frontend check

Ports: `main.py` lifespan, `cli.py`, `deps.py` (adapter construction), `backend/Dockerfile`.

**Files:**
- Modify: `backend-go/main.go`
- Create: `backend-go/internal/app/{app.go,app_test.go}`
- Create: `backend-go/Dockerfile`, `backend-go/.dockerignore`
- Create: `.github/workflows/backend-go.yml`
- Modify: `backend-go/README.md` (create it if missing), covering how to run, the env vars and the CLI

**Interfaces:**
- Consumes: every package above.
- Produces:
  - `app.BuildRegistry(s config.Settings, client *http.Client, logger *slog.Logger) *adapters.Registry` mirrors `build_adapter_map`. It uses the same order and the same skip rules (Spotify and Tidal need both credentials, Qobuz needs an app ID) and logs one warning per skipped adapter.
  - `main.go` subcommands, stdlib `flag` with one FlagSet each:
    - `linkhop serve` (also the default when no argument is given): load `.env` from the working directory, then settings, logger, pgx pool (`PgxURL()`), go-redis client and HTTP client (15 s). Then `server.New`, listen on `Addr`. SIGINT and SIGTERM trigger `http.Server.Shutdown` with a 20 s timeout, then `Server.Wait()`, then the pool and Redis close. It does not run migrations, matching Python, where Helm runs them as a job.
    - `linkhop migrate` runs `db.Migrate`. It replaces `linkhop-admin init-db` and `alembic upgrade head`.
    - `linkhop key create [--note s] [--override n>=1]`, `linkhop key list` and `linkhop key revoke <id>`, with the same output lines as `cli.py`. Revoking an unknown ID writes `no such key: <id>` to stderr and exits 1.
    - `linkhop discord register --app-id … [--token …|$DISCORD_BOT_TOKEN] [--guild-id …]` and `linkhop discord unregister --app-id … --guild-id …`, with the same output.
    - `linkhop openapi [-o file]` writes `server.Spec(version)`.
    - Version comes from `debug.ReadBuildInfo()` (main module version), falling back to `0.0.0`.
  - `Dockerfile`:
    - Build stage on `golang:1.27-bookworm` with `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"`.
    - Runtime stage on `gcr.io/distroless/static-debian12:nonroot`, `EXPOSE 8080`, `ENTRYPOINT ["/linkhop"]`, default `CMD ["serve"]`.
    - A healthcheck through `linkhop healthcheck`, a tiny subcommand that GETs `http://127.0.0.1:8080/api/v1/health` and exits 0 or 1, because distroless has no shell or curl.
  - The CI workflow runs on `backend-go/**` with Postgres 16 and Redis 7 services and Go from `backend-go/go.mod`. Steps: `go vet ./...`, check that `gofmt -l .` prints nothing, `go test -race -count=1 ./...` with `LINKHOP_TEST_DATABASE_URL` set, then `docker build`.

- [ ] **Step 1: Write the failing tests**
  - `TestBuildRegistryOrderAndSkips` covers all credentials present, missing Spotify secret, missing Qobuz app ID and `EnableDeezer=false`.
  - CLI tests that run `run(args []string, stdout, stderr io.Writer, env []string) int` (main delegates to it) against Postgres when `LINKHOP_TEST_DATABASE_URL` is set: create, list (contains the prefix), revoke, revoke again (exit 1 and the message).
- [ ] **Step 2–4:** fail, implement, pass.
- [ ] **Step 5: Check against real services.** Postgres and Redis run in podman as in Global Constraints.
  1. `go -C backend-go run . migrate` succeeds, and running it again is a no-op.
  2. `LINKHOP_ENABLE_SPOTIFY=false LINKHOP_ENABLE_TIDAL=false go -C backend-go run . serve` starts.
  3. `curl -s localhost:8080/api/v1/health` gives `{"status":"ok","redis":true,"postgres":true}`.
  4. `curl -s 'localhost:8080/api/v1/convert?url=https://www.deezer.com/track/3135556&share=true'` returns targets for youtube_music, apple_music, bandcamp and soundcloud in that order. The second call has `cache.hit=true`.
  5. `curl -sN 'localhost:8080/api/v1/convert/stream?url=https://www.deezer.com/album/302127'` shows `source`, then `target` events, then `done`.
  6. `curl -s localhost:8080/api/v1/search?q=nightcall` returns results.
  7. `curl -sI localhost:8080/c/<id from step 4>/og.png` gives 200 `image/png`.
  8. `linkhop key create --note test`, then a request with that `X-API-Key` shows `X-RateLimit-Limit: 300`.
  9. 21 anonymous convert calls in a minute: the 21st is 429 with `Retry-After`.
  10. SIGTERM: the process exits within 20 s and logs the shutdown.

  Paste the outputs into the task report.
- [ ] **Step 6: Frontend check.**
  1. `go -C backend-go run . openapi -o ../frontend/openapi.go.json`.
  2. In `frontend/`, generate into a temporary path: `npx openapi-typescript openapi.go.json -o src/lib/api/schema.go.d.ts`.
  3. Copy it over `schema.d.ts` in a scratch worktree (`git worktree add --detach ~/.cache/scratch/linkhop-fe`) and run `npm ci && npm run check && npm test` there.
  4. Both must pass. Diff the two `schema.d.ts` files and list every difference in the report as expected (path ordering, the missing HTTPValidationError, the 422 shape) or unexpected (fix those).
  5. Remove the scratch worktree and the two generated files; nothing from this step is committed.
- [ ] **Step 7: Commit**, in two commits:
  - `feat(backend-go): run the server and admin commands from one binary`
  - `chore(backend-go): add container image and CI workflow`

---

## Execution order and dependencies

The order is 1 → 2 → (3, 4, 6, 7, 8 independent) → 5 (needs 3 and 4) → 9 → 10 → (11, 13, 14 independent) → 12 (needs 11) → 15 → 16. The final whole-branch review checks the Review Focus list above against the code, not only the tests.
