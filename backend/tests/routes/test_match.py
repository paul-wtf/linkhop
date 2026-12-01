from __future__ import annotations

import asyncio

import fakeredis.aioredis
import pytest
from fastapi.testclient import TestClient
from sqlalchemy.ext.asyncio import async_sessionmaker, create_async_engine

from linkhop.adapters.base import AdapterCapabilities, AdapterError
from linkhop.cache import Cache
from linkhop.config import Settings
from linkhop.main import create_app
from linkhop.models.db import Base
from linkhop.models.domain import ContentType, ResolvedContent, SearchHit
from linkhop.ratelimit import RateLimiter


class MatchAdapter:
    capabilities = AdapterCapabilities(track=True, album=True, artist=True)

    def __init__(
        self,
        service_id: str,
        *,
        search_hits: list[SearchHit] | None = None,
        resolve_by_id: dict[str, ResolvedContent] | None = None,
        raise_on_search: bool = False,
    ) -> None:
        self.service_id = service_id
        self._search_hits = search_hits or []
        self._resolve_by_id = resolve_by_id or {}
        self._raise_on_search = raise_on_search
        self.search_calls = 0

    async def resolve(self, parsed):
        return self._resolve_by_id.get(parsed.id)

    async def search(self, meta, target_type):
        self.search_calls += 1
        if self._raise_on_search:
            raise AdapterError(self.service_id, "boom")
        return self._search_hits


@pytest.fixture
def match_app():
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

        deezer_track = ResolvedContent(
            service="deezer", type=ContentType.TRACK, id="3135556",
            url="https://www.deezer.com/track/3135556", title="Nightcall",
            artists=("Kavinsky",), album="OutRun", duration_ms=257000,
            isrc="FR6V81200001", upc=None, artwork="",
        )
        spotify_track = ResolvedContent(
            service="spotify", type=ContentType.TRACK, id="6habFhsOp2NvshLv26DqMb",
            url="https://open.spotify.com/track/6habFhsOp2NvshLv26DqMb", title="Nightcall",
            artists=("Kavinsky",), album="OutRun", duration_ms=257000,
            isrc="FR6V81200001", upc=None, artwork="",
        )
        app.state.adapters = {
            "deezer": MatchAdapter(
                "deezer",
                search_hits=[
                    SearchHit(
                        service="deezer", id="3135556",
                        url="https://www.deezer.com/track/3135556",
                        confidence=0.0, match="metadata",
                    ),
                ],
                resolve_by_id={"3135556": deezer_track},
            ),
            "spotify": MatchAdapter(
                "spotify",
                search_hits=[
                    SearchHit(
                        service="spotify", id="6habFhsOp2NvshLv26DqMb",
                        url="https://open.spotify.com/track/6habFhsOp2NvshLv26DqMb",
                        confidence=1.0, match="isrc",
                    ),
                ],
                resolve_by_id={"6habFhsOp2NvshLv26DqMb": spotify_track},
            ),
        }

    asyncio.run(_startup())
    yield app
    asyncio.run(app.state.engine.dispose())


def test_match_track_converts_and_caches(match_app):
    client = TestClient(match_app)
    resp = client.get(
        "/api/v1/match",
        params={"type": "track", "artist": "Kavinsky", "title": "Nightcall", "share": "true"},
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["source"]["service"] == "deezer"
    assert body["source"]["title"] == "Nightcall"
    assert body["targets"]["spotify"]["status"] == "ok"
    assert body["share"] is not None
    assert body["share"]["url"].endswith(f"/c/{body['share']['id']}")

    deezer = match_app.state.adapters["deezer"]
    calls_before = deezer.search_calls
    resp2 = client.get(
        "/api/v1/match",
        params={"type": "track", "artist": "  kavinsky ", "title": "NIGHTCALL"},
    )
    assert resp2.status_code == 200
    assert resp2.json()["cache"]["hit"] is True
    assert deezer.search_calls == calls_before


def test_match_album_hint_breaks_tie_between_tracks(match_app):
    single = ResolvedContent(
        service="deezer", type=ContentType.TRACK, id="111",
        url="https://www.deezer.com/track/111", title="Nightcall",
        artists=("Kavinsky",), album="Nightcall EP", duration_ms=257000,
        isrc=None, upc=None, artwork="",
    )
    album_cut = ResolvedContent(
        service="deezer", type=ContentType.TRACK, id="222",
        url="https://www.deezer.com/track/222", title="Nightcall",
        artists=("Kavinsky",), album="OutRun", duration_ms=257000,
        isrc=None, upc=None, artwork="",
    )
    match_app.state.adapters["deezer"] = MatchAdapter(
        "deezer",
        search_hits=[
            SearchHit(service="deezer", id="111", url=single.url, confidence=0.0, match="metadata"),
            SearchHit(
                service="deezer", id="222", url=album_cut.url, confidence=0.0, match="metadata"
            ),
        ],
        resolve_by_id={"111": single, "222": album_cut},
    )
    client = TestClient(match_app)
    resp = client.get(
        "/api/v1/match",
        params={"type": "track", "artist": "Kavinsky", "title": "Nightcall", "album": "OutRun"},
    )
    assert resp.status_code == 200
    assert resp.json()["source"]["id"] == "222"


def test_match_falls_back_to_next_adapter_when_first_fails(match_app):
    match_app.state.adapters["deezer"] = MatchAdapter("deezer", raise_on_search=True)
    client = TestClient(match_app)
    resp = client.get(
        "/api/v1/match",
        params={"type": "track", "artist": "Kavinsky", "title": "Nightcall"},
    )
    assert resp.status_code == 200
    assert resp.json()["source"]["service"] == "spotify"


def test_match_artist_accepts_artist_param_without_title(match_app):
    artist = ResolvedContent(
        service="deezer", type=ContentType.ARTIST, id="27",
        url="https://www.deezer.com/artist/27", title="Kavinsky",
        artists=("Kavinsky",), album=None, duration_ms=None,
        isrc=None, upc=None, artwork="",
    )
    match_app.state.adapters["deezer"] = MatchAdapter(
        "deezer",
        search_hits=[
            SearchHit(service="deezer", id="27", url=artist.url, confidence=0.0, match="metadata"),
        ],
        resolve_by_id={"27": artist},
    )
    client = TestClient(match_app)
    resp = client.get("/api/v1/match", params={"type": "artist", "artist": "Kavinsky"})
    assert resp.status_code == 200
    assert resp.json()["source"]["type"] == "artist"
    assert resp.json()["source"]["title"] == "Kavinsky"


def test_match_requires_title_for_track_and_artist_or_title_for_artist(match_app):
    client = TestClient(match_app)
    resp = client.get("/api/v1/match", params={"type": "track", "artist": "Kavinsky"})
    assert resp.status_code == 400
    assert resp.json()["error"]["code"] == "invalid_query"

    resp_artist = client.get("/api/v1/match", params={"type": "artist"})
    assert resp_artist.status_code == 400
    assert resp_artist.json()["error"]["code"] == "invalid_query"


def test_match_returns_404_when_no_candidate_meets_threshold(match_app):
    unrelated = ResolvedContent(
        service="deezer", type=ContentType.TRACK, id="999",
        url="https://www.deezer.com/track/999", title="Something Else Entirely",
        artists=("Unknown Band",), album=None, duration_ms=180000,
        isrc=None, upc=None, artwork="",
    )
    match_app.state.adapters = {
        "deezer": MatchAdapter(
            "deezer",
            search_hits=[
                SearchHit(
                    service="deezer", id="999", url=unrelated.url,
                    confidence=0.0, match="metadata",
                ),
            ],
            resolve_by_id={"999": unrelated},
        ),
    }
    client = TestClient(match_app)
    resp = client.get(
        "/api/v1/match",
        params={"type": "track", "artist": "Kavinsky", "title": "Nightcall"},
    )
    assert resp.status_code == 404
    assert resp.json()["error"]["code"] == "source_unavailable"
