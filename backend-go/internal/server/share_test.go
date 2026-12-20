package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paul-wtf/linkhop/backend-go/internal/db"
)

func shareSource(t *testing.T, env *testEnv) string {
	t.Helper()
	resp := mustOK(t, env.get(convertPath("url", nightcallURL, "share", "true")))
	if resp.Share == nil {
		t.Fatal("share is null")
	}
	return resp.Share.ID
}

func TestShare404ForUnknown(t *testing.T) {
	env := newConvertServer(t)
	assertError(t, env.get("/api/v1/c/notthere"), http.StatusNotFound, "share_not_found", "short id not found: notthere")
}

func TestShare200AfterCreate(t *testing.T) {
	env := newConvertServer(t)
	sid := shareSource(t, env)
	resp := mustOK(t, env.get("/api/v1/c/"+sid))
	if resp.Source.Title != "Nightcall" {
		t.Errorf("source title = %q", resp.Source.Title)
	}
	if resp.Share != nil {
		t.Errorf("share = %+v, want null", resp.Share)
	}
	if !resp.Cache.Hit {
		t.Error("share lookup did not reuse the cached conversion")
	}
}

func TestShareLookupCountsHowOftenItWasOpened(t *testing.T) {
	env := newConvertServer(t)
	sid := shareSource(t, env)
	for want := 1; want <= 2; want++ {
		resp := mustOK(t, env.get("/api/v1/c/"+sid))
		if resp.Opens == nil || *resp.Opens != want {
			t.Errorf("opens = %v, want %d", resp.Opens, want)
		}
	}
}

func TestShareLookupIsRateLimited(t *testing.T) {
	env := newConvertServer(t)
	rec := env.get("/api/v1/c/notthere")
	if rec.Header().Get("X-RateLimit-Limit") != "1000" {
		t.Errorf("X-RateLimit-Limit = %q", rec.Header().Get("X-RateLimit-Limit"))
	}
}

func TestConvertReportsNoOpenCount(t *testing.T) {
	env := newConvertServer(t)
	rec := env.get(convertPath("url", nightcallURL))
	if resp := mustOK(t, rec); resp.Opens != nil {
		t.Errorf("opens = %d, want null", *resp.Opens)
	}
}

type failingShares struct {
	ShareStore
	err error
}

func (f failingShares) LookupConversion(context.Context, string) (db.Conversion, error) {
	return db.Conversion{}, f.err
}

func TestShareLookupFailureIs500(t *testing.T) {
	env := newConvertServer(t, func(d *Deps) { d.Shares = failingShares{err: errors.New("connection refused")} })
	assertError(t, env.get("/api/v1/c/abc123"), http.StatusInternalServerError, "server_error", "internal server error")
}

func TestShareURLUsesForwardedProto(t *testing.T) {
	env := newConvertServer(t, func(d *Deps) { d.Settings.ForwardedAllowIPs = []string{"192.0.2.1"} })
	req := convertRequest(convertPath("url", nightcallURL, "share", "true"))
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Host = "linkhop.example"
	resp := mustOK(t, env.do(req))
	if resp.Share == nil {
		t.Fatal("share is null")
	}
	if want := "https://linkhop.example/c/" + resp.Share.ID; resp.Share.URL != want {
		t.Errorf("share url = %q, want %q", resp.Share.URL, want)
	}

	untrusted := convertRequest(convertPath("url", nightcallURL, "share", "true"))
	untrusted.RemoteAddr = "198.51.100.7:4000"
	untrusted.Header.Set("X-Forwarded-Proto", "https")
	if resp := mustOK(t, env.do(untrusted)); resp.Share == nil || resp.Share.URL != "http://example.com/c/"+resp.Share.ID {
		t.Errorf("untrusted peer share = %+v, want http://", resp.Share)
	}
}

func convertRequest(target string) *http.Request {
	req, _ := http.NewRequest(http.MethodGet, "http://example.com"+target, nil)
	req.RemoteAddr = "192.0.2.1:1234"
	return req
}

func postgresShares(t *testing.T) *db.Queries {
	t.Helper()
	dsn := os.Getenv("LINKHOP_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("LINKHOP_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	schema := "test_server_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		conn, err := pgx.Connect(context.Background(), dsn)
		if err != nil {
			t.Errorf("cleanup connect: %v", err)
			return
		}
		defer conn.Close(context.Background())
		if _, err := conn.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop schema: %v", err)
		}
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db.New(pool)
}

func TestShareAgainstPostgres(t *testing.T) {
	queries := postgresShares(t)
	env := newConvertServer(t, func(d *Deps) { d.Shares = queries })

	sid := shareSource(t, env)
	if !regexp.MustCompile(`^[A-Za-z0-9]{6}$`).MatchString(sid) {
		t.Errorf("short id = %q", sid)
	}
	if again := shareSource(t, env); again != sid {
		t.Errorf("same source got %q, then %q", sid, again)
	}

	other := mustOK(t, env.get(convertPath("url", "https://tidal.com/album/2", "share", "true")))
	if other.Share == nil || other.Share.ID == sid {
		t.Errorf("different source share = %+v, want a new id", other.Share)
	}

	for want := 1; want <= 2; want++ {
		resp := mustOK(t, env.get("/api/v1/c/"+sid))
		if resp.Opens == nil || *resp.Opens != want {
			t.Errorf("opens = %v, want %d", resp.Opens, want)
		}
	}
	row, err := queries.PeekConversion(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	if row.AccessCount != 2 || row.SourceService != "tidal" || row.SourceID != "1" || row.SourceURL != nightcallURL {
		t.Errorf("row = %+v", row)
	}
	assertError(t, env.get("/api/v1/c/zzzzzz"), http.StatusNotFound, "share_not_found", "short id not found: zzzzzz")
}
