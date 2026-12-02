from __future__ import annotations

from fastapi import Header, Request, Response

from linkhop.api_keys import ApiKeyService
from linkhop.errors import AppError


async def enforce_rate_limit(
    request: Request,
    response: Response,
    x_api_key: str | None = Header(default=None, alias="X-API-Key"),
) -> dict:
    limiter = request.app.state.ratelimiter

    key_record = None
    if x_api_key:
        async with request.app.state.session_factory() as session:
            key_record = await ApiKeyService(session).verify(x_api_key)

    if x_api_key and key_record is None:
        raise AppError(code="invalid_api_key", status=401, message="API key not valid")

    if key_record:
        identifier = f"key:{key_record.id}"
        decision = await limiter.check_with_info(
            identifier=identifier,
            is_authenticated=True,
            override=key_record.rate_limit_override,
        )
    else:
        client_host = request.client.host if request.client else "unknown"
        identifier = f"ip:{client_host}"
        decision = await limiter.check_with_info(identifier=identifier, is_authenticated=False)

    rl_headers = {
        "X-RateLimit-Limit": str(decision.limit),
        "X-RateLimit-Remaining": str(decision.remaining),
    }
    request.state.rate_limit_headers = rl_headers
    for name, value in rl_headers.items():
        response.headers[name] = value

    if not decision.allowed:
        raise AppError(
            code="rate_limited",
            status=429,
            message="rate limit exceeded",
            headers={**rl_headers, "Retry-After": str(decision.retry_after)},
        )

    return {"api_key_id": key_record.id if key_record else None}
