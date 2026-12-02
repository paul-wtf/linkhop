from __future__ import annotations

import asyncio

import fakeredis.aioredis
import pytest
from fastapi.testclient import TestClient
from sqlalchemy import select
from sqlalchemy.ext.asyncio import async_sessionmaker, create_async_engine

from linkhop.adapters.base import AdapterCapabilities
from linkhop.cache import Cache
from linkhop.config import Settings
from linkhop.main import create_app
from linkhop.models.db import Base, Conversion
from linkhop.models.domain import ContentType, ResolvedContent, SearchHit
from linkhop.ratelimit import RateLimiter


class StubAdapter:
    capabilities = AdapterCapabilities(track=True, album=True, artist=True)

    def __init__(self, sid: str, resolve_value=None, search_value=None):
        self.service_id = sid
        self._resolve_value = resolve_value
        self._search_value = search_value or []

    async def resolve(self, parsed):
        return self._resolve_value

    async def search(self, meta, target_type):
        return self._search_value


@pytest.fixture
def redirect_app():
    app = create_app(Settings())

    async def _startup():
        engine = create_async_engine("sqlite+aiosqlite:///:memory:")
        async with engine.begin() as conn:
            await conn.run_sync(Base.metadata.create_all)
        app.state.engine = engine
        app.state.session_factory = async_sessionmaker(engine, expire_on_commit=False)

        rc = fakeredis.aioredis.FakeRedis()
        app.state.redis = rc
        app.state.cache = Cache(rc, default_ttl=60)
        app.state.ratelimiter = RateLimiter(
            rc, anonymous_per_minute=1000, with_key_per_minute=1000,
        )
        tidal_track = ResolvedContent(
            service="tidal", type=ContentType.TRACK, id="1",
            url="https://tidal.com/track/1", title="Nightcall",
            artists=("Kavinsky",), album="OutRun", duration_ms=257000,
            isrc="FR6V81200001", upc=None, artwork="",
        )
        app.state.adapters = {
            "tidal": StubAdapter(
                "tidal",
                resolve_value=tidal_track,
                search_value=[
                    SearchHit(
                        service="tidal", id="1", url="https://tidal.com/track/1",
                        confidence=0.0, match="metadata",
                    ),
                ],
            ),
            "spotify": StubAdapter(
                "spotify",
                search_value=[
                    SearchHit(
                        service="spotify", id="sp1",
                        url="https://open.spotify.com/track/sp1",
                        confidence=1.0, match="isrc",
                    ),
                ],
            ),
            "deezer": StubAdapter("deezer", search_value=[]),
        }

    asyncio.run(_startup())
    yield app
    asyncio.run(app.state.engine.dispose())


def test_go_redirects_directly_to_target_without_creating_share(redirect_app):
    client = TestClient(redirect_app)
    resp = client.get(
        "/go/spotify",
        params={"url": "https://tidal.com/track/1"},
        follow_redirects=False,
    )
    assert resp.status_code == 302
    assert resp.headers["location"] == "https://open.spotify.com/track/sp1"

    async def _count_shares():
        async with redirect_app.state.session_factory() as session:
            rows = (await session.execute(select(Conversion))).scalars().all()
            return len(rows)

    assert asyncio.run(_count_shares()) == 0


def test_go_redirects_to_source_when_service_matches_source(redirect_app):
    client = TestClient(redirect_app)
    resp = client.get(
        "/go/tidal",
        params={"url": "https://tidal.com/track/1"},
        follow_redirects=False,
    )
    assert resp.status_code == 302
    assert resp.headers["location"] == "https://tidal.com/track/1"


def test_go_falls_back_to_share_page_when_target_not_found(redirect_app):
    client = TestClient(redirect_app)
    resp = client.get(
        "/go/deezer",
        params={"url": "https://tidal.com/track/1"},
        follow_redirects=False,
    )
    assert resp.status_code == 302
    location = resp.headers["location"]
    assert location.startswith("/c/")
    short_id = location.removeprefix("/c/")
    assert client.get(f"/api/v1/c/{short_id}").status_code == 200


def test_go_supports_metadata_matching(redirect_app):
    client = TestClient(redirect_app)
    resp = client.get(
        "/go/spotify",
        params={"type": "track", "artist": "Kavinsky", "title": "Nightcall"},
        follow_redirects=False,
    )
    assert resp.status_code == 302
    assert resp.headers["location"] == "https://open.spotify.com/track/sp1"


def test_go_rejects_unknown_service_and_empty_query(redirect_app):
    client = TestClient(redirect_app)
    resp = client.get(
        "/go/unknown",
        params={"url": "https://tidal.com/track/1"},
        follow_redirects=False,
    )
    assert resp.status_code == 404
    assert resp.json()["error"]["code"] == "unknown_service"

    resp_empty = client.get("/go/spotify", follow_redirects=False)
    assert resp_empty.status_code == 400
    assert resp_empty.json()["error"]["code"] == "invalid_query"


def test_share_service_redirects_and_increments_opens(redirect_app):
    client = TestClient(redirect_app)
    sid = client.get(
        "/api/v1/convert",
        params={"url": "https://tidal.com/track/1", "share": "true"},
    ).json()["share"]["id"]

    resp = client.get(f"/c/{sid}/spotify", follow_redirects=False)
    assert resp.status_code == 302
    assert resp.headers["location"] == "https://open.spotify.com/track/sp1"

    resp_source = client.get(f"/c/{sid}/tidal", follow_redirects=False)
    assert resp_source.status_code == 302
    assert resp_source.headers["location"] == "https://tidal.com/track/1"

    assert client.get(f"/api/v1/c/{sid}").json()["opens"] == 3


def test_share_service_falls_back_to_share_page_on_not_found(redirect_app):
    client = TestClient(redirect_app)
    sid = client.get(
        "/api/v1/convert",
        params={"url": "https://tidal.com/track/1", "share": "true"},
    ).json()["share"]["id"]

    resp = client.get(f"/c/{sid}/deezer", follow_redirects=False)
    assert resp.status_code == 302
    assert resp.headers["location"] == f"/c/{sid}"


def test_share_service_404_for_unknown_share_or_service(redirect_app):
    client = TestClient(redirect_app)
    resp_share = client.get("/c/missing/spotify", follow_redirects=False)
    assert resp_share.status_code == 404
    assert resp_share.json()["error"]["code"] == "share_not_found"

    resp_svc = client.get("/c/missing/bogus", follow_redirects=False)
    assert resp_svc.status_code == 404
    assert resp_svc.json()["error"]["code"] == "unknown_service"


def test_match_redirect_jumps_to_share_card_and_falls_back_to_search(redirect_app):
    client = TestClient(redirect_app)
    resp = client.get(
        "/match",
        params={"type": "track", "artist": "Kavinsky", "title": "Nightcall"},
        follow_redirects=False,
    )
    assert resp.status_code == 302
    assert resp.headers["location"].startswith("/c/")

    fallback = client.get(
        "/match",
        params={"type": "track", "artist": "Nobody", "title": "Nonexistent Track"},
        follow_redirects=False,
    )
    assert fallback.status_code == 302
    assert fallback.headers["location"].startswith("/?q=")


def test_convert_accepts_raw_isrc(redirect_app):
    client = TestClient(redirect_app)
    # Give spotify a resolve result so converting the resolved spotify URL succeeds.
    sp = redirect_app.state.adapters["spotify"]
    sp._resolve_value = redirect_app.state.adapters["tidal"]._resolve_value
    resp = client.get("/api/v1/convert", params={"url": "FR6V81200001"})
    assert resp.status_code == 200
    assert resp.json()["source"]["title"] == "Nightcall"
