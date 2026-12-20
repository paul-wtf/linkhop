package cache

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/models"
	"github.com/redis/go-redis/v9"
)

type Cache struct {
	rdb        redis.UniversalClient
	defaultTTL time.Duration
}

func New(rdb redis.UniversalClient, defaultTTL time.Duration) *Cache {
	return &Cache{rdb: rdb, defaultTTL: defaultTTL}
}

func (c *Cache) Get(ctx context.Context, key string, out any) (bool, error) {
	raw, err := c.rdb.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := models.Unmarshal(raw, out); err != nil {
		return false, err
	}
	return true, nil
}

func (c *Cache) Set(ctx context.Context, key string, v any, ttl time.Duration) error {
	if ttl == 0 {
		ttl = c.defaultTTL
	}
	raw, err := models.Marshal(v)
	if err != nil {
		return err
	}
	return c.rdb.Set(ctx, key, raw, ttl).Err()
}

func (c *Cache) TTL(ctx context.Context, key string) (int, error) {
	d, err := c.rdb.TTL(ctx, key).Result()
	if err != nil {
		return 0, err
	}
	if d < 0 {
		// go-redis returns the -1 and -2 sentinels as raw durations, not seconds.
		return int(d), nil
	}
	return int(d / time.Second), nil
}

func (c *Cache) Ping(ctx context.Context) bool {
	return c.rdb.Ping(ctx).Err() == nil
}

func ConvertKey(services []string, service, typ, id string) string {
	sorted := slices.Sorted(slices.Values(services))
	return "cache:" + strings.Join(sorted, "+") + ":" + service + ":" + typ + ":" + id
}
