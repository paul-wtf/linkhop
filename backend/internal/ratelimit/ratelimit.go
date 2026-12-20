package ratelimit

import (
	"context"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const windowKeyTTL = 90 * time.Second

type Decision struct {
	Allowed    bool
	Limit      int
	Remaining  int
	RetryAfter int
}

type Limiter struct {
	rdb       redis.UniversalClient
	anonymous int
	withKey   int
	now       func() time.Time
}

func New(rdb redis.UniversalClient, anonymous, withKey int) *Limiter {
	return &Limiter{rdb: rdb, anonymous: anonymous, withKey: withKey, now: time.Now}
}

func (l *Limiter) Check(ctx context.Context, identifier string, authenticated bool, override *int) (Decision, error) {
	limit := l.anonymous
	if authenticated {
		limit = l.withKey
	}
	if override != nil {
		limit = *override
	}

	unix := l.now().Unix()
	key := "rl:" + identifier + ":" + strconv.FormatInt(unix/60, 10)

	pipe := l.rdb.TxPipeline()
	incr := pipe.Incr(ctx, key)
	// 60 s window plus 30 s grace.
	pipe.Expire(ctx, key, windowKeyTTL)
	if _, err := pipe.Exec(ctx); err != nil {
		return Decision{}, err
	}
	used := int(incr.Val())

	return Decision{
		Allowed:    used <= limit,
		Limit:      limit,
		Remaining:  max(0, limit-used),
		RetryAfter: max(1, int(60-unix%60)),
	}, nil
}
