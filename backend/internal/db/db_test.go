package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func newTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("LINKHOP_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("LINKHOP_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()

	schema := "test_" + strings.ToLower(generateShortID()+generateShortID())

	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		conn, err := pgx.Connect(context.Background(), url)
		if err != nil {
			t.Errorf("cleanup connect: %v", err)
			return
		}
		defer conn.Close(context.Background())
		if _, err := conn.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop schema: %v", err)
		}
	})

	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func migratedQueries(t *testing.T) (*Queries, *pgxpool.Pool) {
	t.Helper()
	pool := newTestPool(t)
	if err := Migrate(context.Background(), pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return New(pool), pool
}

var testSource = ConversionSource{
	Service: "spotify",
	Type:    "track",
	ID:      "4uLU6hMCjMI75M1A2tKUQC",
	URL:     "https://open.spotify.com/track/4uLU6hMCjMI75M1A2tKUQC",
}

func countConversions(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM conversions").Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

func TestMigrateAdoptsAlembicSchema(t *testing.T) {
	pool := newTestPool(t)
	ctx := context.Background()
	alembicDDL := `
		CREATE TABLE api_keys (
			id VARCHAR(36) NOT NULL, key_prefix VARCHAR(12) NOT NULL, key_hash TEXT NOT NULL,
			note TEXT, created_at TIMESTAMP WITH TIME ZONE DEFAULT now() NOT NULL,
			revoked_at TIMESTAMP WITH TIME ZONE, rate_limit_override INTEGER,
			PRIMARY KEY (id), UNIQUE (key_prefix));
		CREATE TABLE conversions (
			short_id VARCHAR(12) NOT NULL, source_url TEXT NOT NULL, source_service VARCHAR(32) NOT NULL,
			source_type VARCHAR(16) NOT NULL, source_id VARCHAR(128) NOT NULL,
			created_at TIMESTAMP WITH TIME ZONE DEFAULT now() NOT NULL,
			access_count INTEGER DEFAULT 0 NOT NULL, last_access_at TIMESTAMP WITH TIME ZONE,
			PRIMARY KEY (short_id),
			CONSTRAINT uq_conversion_source UNIQUE (source_service, source_type, source_id));
		INSERT INTO conversions (short_id, source_url, source_service, source_type, source_id)
		VALUES ('legacy', 'https://example.org', 'deezer', 'track', '1');`
	if _, err := pool.Exec(ctx, alembicDDL); err != nil {
		t.Fatalf("alembic schema: %v", err)
	}

	for i := range 2 {
		if err := Migrate(ctx, pool); err != nil {
			t.Fatalf("migrate run %d: %v", i+1, err)
		}
	}

	q := New(pool)
	if _, err := q.PeekConversion(ctx, "legacy"); err != nil {
		t.Fatalf("legacy row lost: %v", err)
	}
	if _, err := q.getOrCreateShortID(ctx, testSource, constantIDs("legacy", "fresh1")); err != nil {
		t.Fatalf("collision on alembic primary key not retried: %v", err)
	}
}

func TestGetOrCreateShortIDReusesExistingID(t *testing.T) {
	q, pool := migratedQueries(t)
	ctx := context.Background()

	first, err := q.GetOrCreateShortID(ctx, testSource)
	if err != nil {
		t.Fatal(err)
	}
	second, err := q.GetOrCreateShortID(ctx, testSource)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("got %q, then %q for the same source", first, second)
	}
	if len(first) != shortIDLength {
		t.Fatalf("short id %q has length %d", first, len(first))
	}
	if n := countConversions(t, pool); n != 1 {
		t.Fatalf("%d rows, want 1", n)
	}
}

func constantIDs(ids ...string) func() string {
	i := 0
	return func() string {
		id := ids[i%len(ids)]
		i++
		return id
	}
}

func TestGetOrCreateShortIDRetriesOnCollision(t *testing.T) {
	q, _ := migratedQueries(t)
	ctx := context.Background()

	other := ConversionSource{Service: "deezer", Type: "track", ID: "3135556", URL: "https://www.deezer.com/track/3135556"}
	if _, err := q.getOrCreateShortID(ctx, other, constantIDs("taken1")); err != nil {
		t.Fatal(err)
	}

	sid, err := q.getOrCreateShortID(ctx, testSource, constantIDs("taken1", "taken1", "free01"))
	if err != nil {
		t.Fatalf("collision not retried: %v", err)
	}
	if sid != "free01" {
		t.Fatalf("got %q, want free01", sid)
	}
}

func TestGetOrCreateShortIDGivesUp(t *testing.T) {
	q, _ := migratedQueries(t)
	ctx := context.Background()

	other := ConversionSource{Service: "deezer", Type: "track", ID: "3135556", URL: "https://www.deezer.com/track/3135556"}
	if _, err := q.getOrCreateShortID(ctx, other, constantIDs("taken1")); err != nil {
		t.Fatal(err)
	}

	_, err := q.getOrCreateShortID(ctx, testSource, constantIDs("taken1"))
	if !errors.Is(err, ErrShortIDExhausted) {
		t.Fatalf("got %v, want ErrShortIDExhausted", err)
	}
}

func TestGetOrCreateShortIDConcurrentSameSource(t *testing.T) {
	q, pool := migratedQueries(t)
	ctx := context.Background()

	const workers = 32
	ids := make([]string, workers)
	errs := make([]error, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			<-start
			ids[i], errs[i] = q.GetOrCreateShortID(ctx, testSource)
		})
	}
	close(start)
	wg.Wait()

	for i := range workers {
		if errs[i] != nil {
			t.Fatalf("worker %d: %v", i, errs[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("worker %d got %q, worker 0 got %q", i, ids[i], ids[0])
		}
	}
	if n := countConversions(t, pool); n != 1 {
		t.Fatalf("%d rows, want 1", n)
	}
}

func TestLookupCountsAccessPeekDoesNot(t *testing.T) {
	q, _ := migratedQueries(t)
	ctx := context.Background()

	sid, err := q.GetOrCreateShortID(ctx, testSource)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := q.LookupConversion(ctx, sid); err != nil {
			t.Fatal(err)
		}
	}
	row, err := q.PeekConversion(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	if row.AccessCount != 2 || row.LastAccessAt == nil {
		t.Fatalf("access_count=%d last_access_at=%v, want 2 and set", row.AccessCount, row.LastAccessAt)
	}
	if row.SourceURL != testSource.URL {
		t.Fatalf("source_url=%q", row.SourceURL)
	}

	if _, err := q.LookupConversion(ctx, "nope00"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("unknown id: got %v, want pgx.ErrNoRows", err)
	}
}

func TestAPIKeyLifecycle(t *testing.T) {
	q, _ := migratedQueries(t)
	ctx := context.Background()

	note := "ci"
	for i, prefix := range []string{"lhk_aaaaaaaa", "lhk_bbbbbbbb"} {
		key, err := q.CreateAPIKey(ctx, CreateAPIKeyParams{
			ID:        fmt.Sprintf("00000000-0000-0000-0000-00000000000%d", i),
			KeyPrefix: prefix,
			KeyHash:   "hash",
			Note:      &note,
		})
		if err != nil {
			t.Fatal(err)
		}
		if key.CreatedAt.IsZero() || key.RevokedAt != nil || key.RateLimitOverride != nil {
			t.Fatalf("unexpected defaults: %+v", key)
		}
	}

	if _, err := q.GetActiveAPIKeyByPrefix(ctx, "lhk_aaaaaaaa"); err != nil {
		t.Fatalf("active key not found: %v", err)
	}
	n, err := q.RevokeAPIKey(ctx, "00000000-0000-0000-0000-000000000000")
	if err != nil || n != 1 {
		t.Fatalf("revoke: n=%d err=%v", n, err)
	}
	if n, _ := q.RevokeAPIKey(ctx, "unknown"); n != 0 {
		t.Fatalf("revoke unknown id affected %d rows", n)
	}
	if _, err := q.GetActiveAPIKeyByPrefix(ctx, "lhk_aaaaaaaa"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("revoked key still active: %v", err)
	}

	keys, err := q.ListAPIKeys(ctx)
	if err != nil || len(keys) != 2 {
		t.Fatalf("list: %d keys, err=%v", len(keys), err)
	}
}
