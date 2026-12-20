package cache

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

type silentLogger struct{}

func (silentLogger) Printf(context.Context, string, ...any) {}

func TestMain(m *testing.M) {
	redis.SetLogger(silentLogger{})
	os.Exit(m.Run())
}

func newTestCache(t *testing.T) (*Cache, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1})
	t.Cleanup(func() { rdb.Close() })
	return New(rdb, time.Hour), mr
}

func TestConvertKeyMatchesPython(t *testing.T) {
	got := ConvertKey([]string{"tidal", "deezer"}, "spotify", "track", "x")
	if want := "cache:deezer+tidal:spotify:track:x"; got != want {
		t.Fatalf("ConvertKey = %q, want %q", got, want)
	}
}

func TestConvertKeyDoesNotReorderInput(t *testing.T) {
	services := []string{"tidal", "deezer"}
	ConvertKey(services, "spotify", "track", "x")
	if services[0] != "tidal" || services[1] != "deezer" {
		t.Fatalf("input mutated: %v", services)
	}
}

func TestSetUsesDefaultTTL(t *testing.T) {
	c, mr := newTestCache(t)
	if err := c.Set(context.Background(), "k", map[string]int{"a": 1}, 0); err != nil {
		t.Fatal(err)
	}
	if got := mr.TTL("k"); got != time.Hour {
		t.Fatalf("TTL = %v, want 1h", got)
	}
}

func TestSetHonoursTTL(t *testing.T) {
	c, mr := newTestCache(t)
	if err := c.Set(context.Background(), "k", map[string]int{"a": 1}, 60*time.Second); err != nil {
		t.Fatal(err)
	}
	if got := mr.TTL("k"); got != 60*time.Second {
		t.Fatalf("TTL = %v, want 60s", got)
	}
	secs, err := c.TTL(context.Background(), "k")
	if err != nil {
		t.Fatal(err)
	}
	if secs != 60 {
		t.Fatalf("TTL() = %d, want 60", secs)
	}
}

func TestTTLReportsRedisSentinels(t *testing.T) {
	c, mr := newTestCache(t)
	ctx := context.Background()
	if got, err := c.TTL(ctx, "missing"); err != nil || got != -2 {
		t.Fatalf("missing key: TTL = %d, err = %v, want -2", got, err)
	}
	if err := mr.Set("persistent", "1"); err != nil {
		t.Fatal(err)
	}
	if got, err := c.TTL(ctx, "persistent"); err != nil || got != -1 {
		t.Fatalf("persistent key: TTL = %d, err = %v, want -1", got, err)
	}
}

func TestGetMissingKey(t *testing.T) {
	c, _ := newTestCache(t)
	var out map[string]any
	ok, err := c.Get(context.Background(), "missing", &out)
	if err != nil || ok {
		t.Fatalf("Get = %v, %v; want false, nil", ok, err)
	}
}

func TestSetGetRoundTrip(t *testing.T) {
	c, _ := newTestCache(t)
	ctx := context.Background()
	type payload struct {
		Items []string `json:"items"`
	}
	if err := c.Set(ctx, "k", payload{Items: []string{}}, 0); err != nil {
		t.Fatal(err)
	}
	raw, err := c.rdb.Get(ctx, "k").Result()
	if err != nil {
		t.Fatal(err)
	}
	if raw != `{"items":[]}` {
		t.Fatalf("stored %q", raw)
	}
	var out payload
	ok, err := c.Get(ctx, "k", &out)
	if err != nil || !ok {
		t.Fatalf("Get = %v, %v", ok, err)
	}
	if out.Items == nil || len(out.Items) != 0 {
		t.Fatalf("items = %#v, want empty non-nil", out.Items)
	}
}

func TestGetReadsPythonJSON(t *testing.T) {
	c, mr := newTestCache(t)
	if err := mr.Set("py", `{"a": [1, 2], "b": null}`); err != nil {
		t.Fatal(err)
	}
	var out struct {
		A []int   `json:"a"`
		B *string `json:"b"`
	}
	ok, err := c.Get(context.Background(), "py", &out)
	if err != nil || !ok {
		t.Fatalf("Get = %v, %v", ok, err)
	}
	if len(out.A) != 2 || out.A[0] != 1 || out.A[1] != 2 || out.B != nil {
		t.Fatalf("out = %+v", out)
	}
}

func TestGetInvalidJSON(t *testing.T) {
	c, mr := newTestCache(t)
	if err := mr.Set("bad", "{not json"); err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	ok, err := c.Get(context.Background(), "bad", &out)
	if err == nil || ok {
		t.Fatalf("Get = %v, %v; want false and an error", ok, err)
	}
}

func TestPing(t *testing.T) {
	c, _ := newTestCache(t)
	if !c.Ping(context.Background()) {
		t.Fatal("Ping = false with miniredis up")
	}
}

func TestPingFalseWhenDown(t *testing.T) {
	c, mr := newTestCache(t)
	mr.Close()
	if c.Ping(context.Background()) {
		t.Fatal("Ping = true with miniredis closed")
	}
}

func TestRedisErrorsPropagate(t *testing.T) {
	c, mr := newTestCache(t)
	mr.Close()
	ctx := context.Background()
	var out map[string]any
	if _, err := c.Get(ctx, "k", &out); err == nil {
		t.Error("Get: want error")
	}
	if err := c.Set(ctx, "k", 1, 0); err == nil {
		t.Error("Set: want error")
	}
	if _, err := c.TTL(ctx, "k"); err == nil {
		t.Error("TTL: want error")
	}
}
