from __future__ import annotations

from contextlib import AsyncExitStack, asynccontextmanager
from importlib.metadata import PackageNotFoundError
from importlib.metadata import version as package_version

import httpx
import redis.asyncio as redis
from fastapi import FastAPI
from fastapi.middleware.cors import CORSMiddleware

from linkhop.cache import Cache
from linkhop.config import Settings
from linkhop.db import make_engine, make_session_factory
from linkhop.deps import build_adapter_map
from linkhop.errors import install_error_handlers
from linkhop.logging import configure_logging
from linkhop.metrics import MetricsRegistry
from linkhop.ratelimit import RateLimiter
from linkhop.routes import batch as batch_route
from linkhop.routes import convert as convert_route
from linkhop.routes import discord as discord_route
from linkhop.routes import health as health_route
from linkhop.routes import match as match_route
from linkhop.routes import metrics as metrics_route
from linkhop.routes import opensearch as opensearch_route
from linkhop.routes import playlist as playlist_route
from linkhop.routes import redirect as redirect_route
from linkhop.routes import search as search_route
from linkhop.routes import services as services_route
from linkhop.routes import share as share_route
from linkhop.routes import share_page as share_page_route


def _app_version() -> str:
    try:
        return package_version("linkhop")
    except PackageNotFoundError:
        return "0.0.0"


@asynccontextmanager
async def lifespan(app: FastAPI):
    # AsyncExitStack so that a failure mid-setup (e.g. make_engine raising on
    # a misconfigured DATABASE_URL) still closes resources allocated earlier in
    # the sequence. Plain try/finally wouldn't cover the setup phase itself.
    settings: Settings = app.state.settings
    async with AsyncExitStack() as stack:
        http = httpx.AsyncClient(timeout=15)
        stack.push_async_callback(http.aclose)
        redis_client = redis.from_url(settings.redis_url, decode_responses=True)
        stack.push_async_callback(redis_client.aclose)
        engine = make_engine(settings)
        stack.push_async_callback(engine.dispose)
        session_factory = make_session_factory(engine)

        app.state.http = http
        app.state.redis = redis_client
        app.state.cache = Cache(redis_client, default_ttl=settings.cache_ttl_seconds)
        app.state.ratelimiter = RateLimiter(
            redis_client,
            anonymous_per_minute=settings.rate_anonymous_per_minute,
            with_key_per_minute=settings.rate_with_key_per_minute,
        )
        app.state.engine = engine
        app.state.session_factory = session_factory
        app.state.adapters = build_adapter_map(settings, http)

        yield


def create_app(settings: Settings | None = None) -> FastAPI:
    settings = settings or Settings()
    configure_logging(level=settings.log_level)
    app = FastAPI(
        title="linkhop", version=_app_version(),
        docs_url="/api/v1/docs", openapi_url="/api/v1/openapi.json",
        lifespan=lifespan,
    )
    app.state.settings = settings
    app.state.metrics = MetricsRegistry()
    app.add_middleware(
        CORSMiddleware,
        allow_origins=settings.cors_allow_origins,
        allow_methods=["GET", "POST"],
        allow_headers=["X-API-Key", "Content-Type"],
        expose_headers=["X-RateLimit-Limit", "X-RateLimit-Remaining", "Retry-After"],
    )
    install_error_handlers(app)
    app.include_router(health_route.router)
    app.include_router(metrics_route.router)
    app.include_router(services_route.router)
    app.include_router(convert_route.router)
    app.include_router(batch_route.router)
    app.include_router(playlist_route.router)
    app.include_router(match_route.router)
    app.include_router(share_route.router)
    app.include_router(opensearch_route.router)
    app.include_router(search_route.router)
    app.include_router(discord_route.router)
    app.include_router(share_page_route.router)
    app.include_router(redirect_route.router)
    return app


app = create_app()
