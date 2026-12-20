package ratelimit

import (
	"context"
	"os"
	"strconv"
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

func newTestLimiter(t *testing.T, anonymous, withKey int, at time.Time) (*Limiter, *miniredis.Miniredis, *time.Time) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1})
	t.Cleanup(func() { rdb.Close() })
	l := New(rdb, anonymous, withKey)
	clock := at
	l.now = func() time.Time { return clock }
	return l, mr, &clock
}

func TestLimiterWindow(t *testing.T) {
	ctx := context.Background()
	start := time.Unix(1_800_000_000+25, 0)
	l, mr, clock := newTestLimiter(t, 20, 100, start)
	minute := start.Unix() / 60

	for i := 1; i <= 20; i++ {
		d, err := l.Check(ctx, "1.2.3.4", false, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !d.Allowed || d.Limit != 20 || d.Remaining != 20-i {
			t.Fatalf("call %d: %+v", i, d)
		}
	}

	d, err := l.Check(ctx, "1.2.3.4", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantRetry := int(60 - start.Unix()%60)
	if d.Allowed || d.Remaining != 0 || d.RetryAfter != wantRetry {
		t.Fatalf("21st call: %+v, want blocked, remaining 0, retry %d", d, wantRetry)
	}

	key := "rl:1.2.3.4:" + itoa(minute)
	if got := mr.TTL(key); got != 90*time.Second {
		t.Fatalf("TTL(%s) = %v, want 90s", key, got)
	}

	*clock = clock.Add(time.Duration(wantRetry) * time.Second)
	d, err = l.Check(ctx, "1.2.3.4", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Allowed || d.Remaining != 19 || d.RetryAfter != 60 {
		t.Fatalf("new window: %+v", d)
	}
	if !mr.Exists("rl:1.2.3.4:" + itoa(minute+1)) {
		t.Fatal("new window key missing")
	}
}

func TestRetryAfterIsAtLeastOne(t *testing.T) {
	l, _, _ := newTestLimiter(t, 20, 100, time.Unix(1_800_000_000+59, 0))
	d, err := l.Check(context.Background(), "x", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.RetryAfter != 1 {
		t.Fatalf("RetryAfter = %d, want 1", d.RetryAfter)
	}
}

func TestAuthenticatedUsesHigherLimit(t *testing.T) {
	ctx := context.Background()
	l, _, _ := newTestLimiter(t, 2, 5, time.Unix(1_800_000_000, 0))
	for i := range 5 {
		d, err := l.Check(ctx, "key:xyz", true, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !d.Allowed || d.Limit != 5 {
			t.Fatalf("call %d: %+v", i+1, d)
		}
	}
	d, err := l.Check(ctx, "key:xyz", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.Allowed {
		t.Fatalf("6th call allowed: %+v", d)
	}
}

func TestOverrideReplacesBaseLimit(t *testing.T) {
	ctx := context.Background()
	l, _, _ := newTestLimiter(t, 2, 5, time.Unix(1_800_000_000, 0))
	override := 9
	for i := range 9 {
		d, err := l.Check(ctx, "key:k", true, &override)
		if err != nil {
			t.Fatal(err)
		}
		if !d.Allowed || d.Limit != 9 {
			t.Fatalf("call %d: %+v", i+1, d)
		}
	}
	d, err := l.Check(ctx, "key:k", true, &override)
	if err != nil {
		t.Fatal(err)
	}
	if d.Allowed || d.Remaining != 0 {
		t.Fatalf("10th call: %+v", d)
	}
}

func TestSeparateCountersPerIdentifier(t *testing.T) {
	ctx := context.Background()
	l, _, _ := newTestLimiter(t, 2, 100, time.Unix(1_800_000_000, 0))
	for range 2 {
		if _, err := l.Check(ctx, "a", false, nil); err != nil {
			t.Fatal(err)
		}
	}
	d, err := l.Check(ctx, "b", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Allowed {
		t.Fatalf("b blocked by a's counter: %+v", d)
	}
}

func TestCheckPropagatesRedisError(t *testing.T) {
	l, mr, _ := newTestLimiter(t, 2, 100, time.Unix(1_800_000_000, 0))
	mr.Close()
	if _, err := l.Check(context.Background(), "a", false, nil); err == nil {
		t.Fatal("want error")
	}
}

func itoa(n int64) string {
	return strconv.FormatInt(n, 10)
}
