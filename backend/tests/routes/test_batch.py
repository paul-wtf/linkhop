import asyncio
from types import SimpleNamespace

import fakeredis.aioredis
import pytest
from fastapi.testclient import TestClient
from sqlalchemy.ext.asyncio import async_sessionmaker, create_async_engine

from linkhop.cache import Cache
from linkhop.config import Settings
from linkhop.main import create_app
from linkhop.models.db import Base
from linkhop.models.domain import ContentType, ResolvedContent, SearchHit
from linkhop.ratelimit import RateLimiter
from linkhop.routes.batch import extract_music_links


class _StubAdapter:
    def __init__(self, sid: str, by_id=None, search_value=None):
        self.service_id = sid
        self.capabilities = SimpleNamespace(
            track=True, album=True, artist=True, supports=lambda t: True,
        )
        self._by_id = by_id or {}
        self._search_value = search_value or []

    async def resolve(self, parsed):
        return self._by_id.get(parsed.id)

    async def search(self, meta, target_type):
        return self._search_value


@pytest.fixture
def batch_app():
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
            rc, anonymous_per_minute=100, with_key_per_minute=100,
        )

        t1 = ResolvedContent(
            service="tidal", type=ContentType.TRACK, id="1",
            url="https://tidal.com/track/1", title="Nightcall",
            artists=("Kavinsky",), album="Outrun",
            duration_ms=257000, isrc="FR6V81200001", upc=None, artwork="",
        )
        t2 = ResolvedContent(
            service="tidal", type=ContentType.TRACK, id="2",
            url="https://tidal.com/track/2", title="Odd Look",
            artists=("Kavinsky",), album="Outrun",
            duration_ms=250000, isrc="FR6V81200002", upc=None, artwork="",
        )
        app.state.adapters = {
            "tidal": _StubAdapter("tidal", by_id={"1": t1, "2": t2}),
            "spotify": _StubAdapter("spotify", search_value=[
                SearchHit(service="spotify", id="sp1",
                          url="https://open.spotify.com/track/sp1",
                          confidence=1.0, match="isrc"),
            ]),
        }

    asyncio.run(_setup())
    yield app
    asyncio.run(app.state.engine.dispose())


def test_extract_music_links_filters_noise_and_deduplicates():
    text = (
        "Check https://example.com/nope and https://tidal.com/track/1, "
        "plus spotify:track:4cOdK2wGLETKBW3PvgPWqT! "
        "Duplicate https://tidal.com/track/1 and ISRC USRC17607839."
    )
    assert extract_music_links(text) == [
        "https://tidal.com/track/1",
        "spotify:track:4cOdK2wGLETKBW3PvgPWqT",
        "USRC17607839",
    ]


def test_batch_converts_urls_and_isolates_errors(batch_app):
    client = TestClient(batch_app)
    resp = client.post(
        "/api/v1/convert/batch",
        json={"urls": ["https://tidal.com/track/1", "https://example.com/bad", "https://tidal.com/track/2"]},
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["truncated"] is False
    assert len(body["items"]) == 3
    assert body["items"][0]["status"] == "ok"
    assert body["items"][0]["result"]["source"]["title"] == "Nightcall"
    assert body["items"][1]["status"] == "error"
    assert body["items"][1]["error"]["code"] == "unsupported_service"
    assert body["items"][2]["status"] == "ok"
    assert body["items"][2]["result"]["source"]["title"] == "Odd Look"


def test_batch_extracts_from_text_block(batch_app):
    client = TestClient(batch_app)
    text = "hey listen to https://tidal.com/track/1 and https://tidal.com/track/2 please"
    resp = client.post("/api/v1/convert/batch", json={"text": text})
    assert resp.status_code == 200
    items = resp.json()["items"]
    assert [i["result"]["source"]["title"] for i in items] == ["Nightcall", "Odd Look"]


def test_batch_rejects_empty_or_too_many(batch_app):
    client = TestClient(batch_app)
    assert client.post("/api/v1/convert/batch", json={"text": "no links here"}).status_code == 400
    too_many = [f"https://tidal.com/track/{i}" for i in range(25)]
    assert client.post("/api/v1/convert/batch", json={"urls": too_many}).status_code == 400
