package server

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/cache"
	"github.com/paul-wtf/linkhop/backend-go/internal/config"
	"github.com/paul-wtf/linkhop/backend-go/internal/db"
	"github.com/paul-wtf/linkhop/backend-go/internal/logging"
	"github.com/paul-wtf/linkhop/backend-go/internal/metrics"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
	"github.com/paul-wtf/linkhop/backend-go/internal/ratelimit"
)

type silentRedisLogger struct{}

func (silentRedisLogger) Printf(context.Context, string, ...any) {}

func TestMain(m *testing.M) {
	redis.SetLogger(silentRedisLogger{})
	os.Exit(m.Run())
}

type fakeAdapter struct {
	id      string
	caps    adapters.Capabilities
	resolve func(ctx context.Context, parsed adapters.ParsedURL) (*models.ResolvedContent, error)
	search  func(ctx context.Context, meta models.ResolvedContent, target models.ContentType) ([]models.SearchHit, error)
}

func newFakeAdapter(id string) *fakeAdapter {
	return &fakeAdapter{id: id, caps: adapters.Capabilities{Track: true, Album: true, Artist: true}}
}

func (f *fakeAdapter) ServiceID() string { return f.id }

func (f *fakeAdapter) Capabilities() adapters.Capabilities { return f.caps }

func (f *fakeAdapter) Resolve(ctx context.Context, parsed adapters.ParsedURL) (*models.ResolvedContent, error) {
	if f.resolve == nil {
		return nil, nil
	}
	return f.resolve(ctx, parsed)
}

func (f *fakeAdapter) Search(ctx context.Context, meta models.ResolvedContent, target models.ContentType) ([]models.SearchHit, error) {
	if f.search == nil {
		return nil, nil
	}
	return f.search(ctx, meta, target)
}

type fakeKeys struct {
	mu    sync.Mutex
	keys  map[string]*db.APIKey
	err   error
	calls int
}

func (f *fakeKeys) Verify(_ context.Context, presented string) (*db.APIKey, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.keys[presented], nil
}

type memShares struct {
	mu    sync.Mutex
	rows  map[string]db.Conversion
	newID func() string
}

var _ ShareStore = (*memShares)(nil)

func newMemShares() *memShares {
	n := 0
	return &memShares{
		rows: map[string]db.Conversion{},
		newID: func() string {
			n++
			return fmt.Sprintf("s%05d", n)
		},
	}
}

func (m *memShares) GetOrCreateShortID(_ context.Context, src db.ConversionSource) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, c := range m.rows {
		if c.SourceService == src.Service && c.SourceType == src.Type && c.SourceID == src.ID {
			return id, nil
		}
	}
	id := m.newID()
	m.rows[id] = db.Conversion{
		ShortID: id, SourceURL: src.URL, SourceService: src.Service,
		SourceType: src.Type, SourceID: src.ID, CreatedAt: time.Now(),
	}
	return id, nil
}

func (m *memShares) LookupConversion(_ context.Context, shortID string) (db.Conversion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.rows[shortID]
	if !ok {
		return db.Conversion{}, pgx.ErrNoRows
	}
	c.AccessCount++
	c.LastAccessAt = new(time.Now())
	m.rows[shortID] = c
	return c, nil
}

func (m *memShares) PeekConversion(_ context.Context, shortID string) (db.Conversion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.rows[shortID]
	if !ok {
		return db.Conversion{}, pgx.ErrNoRows
	}
	return c, nil
}

type testEnv struct {
	srv  *Server
	mr   *miniredis.Miniredis
	keys *fakeKeys
	logs *syncWriter
}

func testSettings(t *testing.T) config.Settings {
	t.Helper()
	s, err := config.LoadFrom(nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func newTestServer(t *testing.T, mutate ...func(*Deps)) *testEnv {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1})
	t.Cleanup(func() { rdb.Close() })

	settings := testSettings(t)
	logs := &syncWriter{}
	logger, err := logging.New(logs, "DEBUG")
	if err != nil {
		t.Fatal(err)
	}
	keys := &fakeKeys{keys: map[string]*db.APIKey{}}
	d := Deps{
		Settings: settings,
		Adapters: adapters.NewRegistry(newFakeAdapter("spotify"), newFakeAdapter("deezer"), newFakeAdapter("tidal")),
		Cache:    cache.New(rdb, settings.CacheTTL),
		Keys:     keys,
		Shares:   newMemShares(),
		PingDB:   func(context.Context) error { return nil },
		HTTP:     &http.Client{Timeout: 15 * time.Second},
		Metrics:  metrics.New(),
		Logger:   logger,
		Version:  "test",
	}
	for _, f := range mutate {
		f(&d)
	}
	if d.Limiter == nil {
		d.Limiter = ratelimit.New(rdb, d.Settings.RateAnonymousPerMinute, d.Settings.RateWithKeyPerMinute)
	}
	return &testEnv{srv: New(d), mr: mr, keys: keys, logs: logs}
}

func (e *testEnv) do(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	return rec
}

func (e *testEnv) get(target string, header ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	return e.do(req)
}

type syncWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncWriter) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := models.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}
