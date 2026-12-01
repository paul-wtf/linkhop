import asyncio
from types import SimpleNamespace

import fakeredis.aioredis
import httpx
import pytest
from fastapi.testclient import TestClient
from sqlalchemy.ext.asyncio import async_sessionmaker, create_async_engine

from linkhop.adapters import TidalAdapter
from linkhop.cache import Cache
from linkhop.config import Settings
from linkhop.deps import build_adapter_map
from linkhop.main import create_app
from linkhop.models.db import Base
from linkhop.models.domain import ContentType, ResolvedContent, SearchHit
from linkhop.ratelimit import RateLimiter


class _StubAdapter:
    def __init__(self, sid: str, resolve_value=None, search_value=None):
        self.service_id = sid
        self.capabilities = SimpleNamespace(
            track=True, album=True, artist=True, supports=lambda t: True,
        )
        self._resolve_value = resolve_value
        self._search_value = search_value or []

    async def resolve(self, parsed):
        return self._resolve_value

    async def search(self, meta, target_type):
        return self._search_value


@pytest.fixture
def app_with_low_limit():
    app = create_app(Settings())

    async def _setup():
        engine = create_async_engine("sqlite+aiosqlite:///:memory:")
        async with engine.begin() as conn:
            await conn.run_sync(Base.metadata.create_all)
        app.state.session_factory = async_sessionmaker(engine, expire_on_commit=False)
        app.state.engine = engine

        rc = fakeredis.aioredis.FakeRedis()
        app.state.redis = rc
        app.state.cache = Cache(rc, default_ttl=60)
        app.state.ratelimiter = RateLimiter(
            rc, anonymous_per_minute=2, with_key_per_minute=100,
        )
        source_meta = ResolvedContent(
            service="tidal", type=ContentType.TRACK, id="1",
            url="https://tidal.com/track/1", title="Nightcall",
            artists=("Kavinsky",), album="Outrun",
            duration_ms=257000, isrc="FR6V81200001", upc=None, artwork="",
        )
        app.state.adapters = {
            "tidal": _StubAdapter("tidal", resolve_value=source_meta),
            "spotify": _StubAdapter("spotify", search_value=[
                SearchHit(service="spotify", id="sp1",
                          url="https://open.spotify.com/track/sp1",
                          confidence=1.0, match="isrc"),
            ]),
            "deezer": _StubAdapter("deezer", search_value=[]),
        }

    asyncio.run(_setup())
    yield app
    asyncio.run(app.state.engine.dispose())


def test_rate_limit_headers_and_retry_after(app_with_low_limit):
    client = TestClient(app_with_low_limit)

    r1 = client.get("/api/v1/convert", params={"url": "https://tidal.com/track/1"})
    assert r1.status_code == 200
    assert r1.headers["X-RateLimit-Limit"] == "2"
    assert r1.headers["X-RateLimit-Remaining"] == "1"

    r2 = client.get("/api/v1/convert", params={"url": "https://tidal.com/track/1"})
    assert r2.status_code == 200
    assert r2.headers["X-RateLimit-Remaining"] == "0"

    r3 = client.get("/api/v1/convert", params={"url": "https://tidal.com/track/1"})
    assert r3.status_code == 429
    assert r3.headers["X-RateLimit-Limit"] == "2"
    assert r3.headers["X-RateLimit-Remaining"] == "0"
    assert int(r3.headers["Retry-After"]) >= 1


def test_metrics_endpoint_reports_adapter_matches_and_cache(app_with_low_limit):
    client = TestClient(app_with_low_limit)
    url = "https://tidal.com/track/1"
    assert client.get("/api/v1/convert", params={"url": url}).status_code == 200
    assert client.get("/api/v1/convert", params={"url": url}).status_code == 200

    resp = client.get("/api/v1/metrics")
    assert resp.status_code == 200
    assert "text/plain" in resp.headers["content-type"]
    body = resp.text
    assert 'linkhop_cache_total{result="miss"} 1' in body
    assert 'linkhop_cache_total{result="hit"} 1' in body
    assert 'linkhop_matches_total{service="spotify",outcome="isrc"} 1' in body
    assert 'linkhop_matches_total{service="deezer",outcome="not_found"} 1' in body
    tidal_ok = 'linkhop_adapter_requests_total{adapter="tidal",operation="resolve",status="ok"} 1'
    assert tidal_ok in body
    assert 'linkhop_adapter_duration_seconds_count{adapter="spotify",operation="search"} 1' in body


async def test_tidal_country_setting_wired_to_adapter(monkeypatch):
    monkeypatch.setenv("LINKHOP_TIDAL_CLIENT_ID", "tid")
    monkeypatch.setenv("LINKHOP_TIDAL_CLIENT_SECRET", "tsec")
    monkeypatch.setenv("LINKHOP_TIDAL_COUNTRY", "us")
    settings = Settings()
    assert settings.tidal_country == "us"
    async with httpx.AsyncClient() as c:
        adapters = build_adapter_map(settings, c)
        tidal = adapters["tidal"]
        assert isinstance(tidal, TidalAdapter)
        assert tidal._country == "US"
