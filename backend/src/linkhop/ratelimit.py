from __future__ import annotations

import time
from dataclasses import dataclass

import redis.asyncio as redis


@dataclass(frozen=True, slots=True)
class RateLimitDecision:
    allowed: bool
    limit: int
    remaining: int
    retry_after: int


class RateLimiter:
    """Fixed-window per-minute limiter backed by Redis INCR + EXPIRE."""

    def __init__(
        self,
        client: redis.Redis,
        *,
        anonymous_per_minute: int,
        with_key_per_minute: int,
    ) -> None:
        self._r = client
        self._anon = anonymous_per_minute
        self._auth = with_key_per_minute

    async def check_with_info(
        self,
        *,
        identifier: str,
        is_authenticated: bool,
        override: int | None = None,
    ) -> RateLimitDecision:
        base = self._auth if is_authenticated else self._anon
        limit = override if override is not None else base
        now = time.time()
        bucket = int(now // 60)
        key = f"rl:{identifier}:{bucket}"
        pipe = self._r.pipeline()
        pipe.incr(key)
        pipe.expire(key, 90)  # 60s window + 30s grace
        count, _ = await pipe.execute()
        used = int(count)
        remaining = max(0, limit - used)
        retry_after = max(1, 60 - int(now % 60))
        return RateLimitDecision(
            allowed=used <= limit,
            limit=limit,
            remaining=remaining,
            retry_after=retry_after,
        )

    async def check(
        self,
        *,
        identifier: str,
        is_authenticated: bool,
        override: int | None = None,
    ) -> bool:
        decision = await self.check_with_info(
            identifier=identifier,
            is_authenticated=is_authenticated,
            override=override,
        )
        return decision.allowed
