import asyncio
import json
from types import SimpleNamespace

import fakeredis.aioredis
import httpx
import pytest
import respx
from fastapi.testclient import TestClient
from sqlalchemy.ext.asyncio import async_sessionmaker, create_async_engine

from linkhop.cache import Cache
from linkhop.config import Settings
from linkhop.main import create_app
from linkhop.models.db import Base
from linkhop.models.domain import ContentType, ResolvedContent, SearchHit
from linkhop.playlists import ParsedPlaylist, parse_playlist_url
from linkhop.ratelimit import RateLimiter
from linkhop.url_parser import UnsupportedUrlError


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


def test_parse_playlist_urls():
    sp = "https://open.spotify.com/playlist/37i9dQZF1DXcBWIGoYBM5M"
    assert parse_playlist_url(sp) == ParsedPlaylist("spotify", "37i9dQZF1DXcBWIGoYBM5M")
    dz = "https://www.deezer.com/de/playlist/908622995"
    assert parse_playlist_url(dz) == ParsedPlaylist("deezer", "908622995")
    tid = "1234abcd-5678-90ef-1234-567890abcdef"
    assert parse_playlist_url(f"https://tidal.com/browse/playlist/{tid}") == ParsedPlaylist(
        "tidal", tid
    )
    yt = "https://music.youtube.com/playlist?list=PL123456789"
    assert parse_playlist_url(yt) == ParsedPlaylist("youtube_music", "PL123456789")
    with pytest.raises(UnsupportedUrlError):
        parse_playlist_url("https://music.youtube.com/playlist?list=OLAK5uy_album123")
    with pytest.raises(UnsupportedUrlError):
        parse_playlist_url("https://example.com/playlist/1")


@pytest.fixture
def playlist_app():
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
        app.state.http = httpx.AsyncClient()

        dz1 = ResolvedContent(
            service="deezer", type=ContentType.TRACK, id="101",
            url="https://www.deezer.com/track/101", title="Nightcall",
            artists=("Kavinsky",), album="Outrun",
            duration_ms=257000, isrc="FR6V81200001", upc=None, artwork="",
        )
        dz2 = ResolvedContent(
            service="deezer", type=ContentType.TRACK, id="102",
            url="https://www.deezer.com/track/102", title="Pacific Coast Highway",
            artists=("Kavinsky",), album="Outrun",
            duration_ms=379000, isrc="FR6V81200002", upc=None, artwork="",
        )
        app.state.adapters = {
            "deezer": _StubAdapter("deezer", by_id={"101": dz1, "102": dz2}),
            "spotify": _StubAdapter("spotify", search_value=[
                SearchHit(service="spotify", id="sp1",
                          url="https://open.spotify.com/track/sp1",
                          confidence=1.0, match="isrc"),
            ]),
        }

    asyncio.run(_setup())
    yield app
    asyncio.run(app.state.http.aclose())
    asyncio.run(app.state.engine.dispose())


@respx.mock
def test_playlist_json_and_stream(playlist_app):
    respx.get("https://api.deezer.com/playlist/908622995").mock(
        return_value=httpx.Response(
            200,
            json={
                "id": 908622995,
                "title": "Drive Night",
                "link": "https://www.deezer.com/playlist/908622995",
                "picture_medium": "https://img/pl.jpg",
                "nb_tracks": 3,
                "creator": {"name": "Paul"},
                "tracks": {
                    "data": [
                        {
                            "id": 101,
                            "title": "Nightcall",
                            "duration": 257,
                            "link": "https://www.deezer.com/track/101",
                            "artist": {"name": "Kavinsky"},
                            "album": {"title": "Outrun", "cover_medium": "https://img/1.jpg"},
                        },
                        {
                            "id": 102,
                            "title": "Pacific Coast Highway",
                            "duration": 379,
                            "link": "https://www.deezer.com/track/102",
                            "artist": {"name": "Kavinsky"},
                            "album": {"title": "Outrun", "cover_medium": "https://img/2.jpg"},
                        },
                    ]
                },
            },
        )
    )
    client = TestClient(playlist_app)

    resp = client.get(
        "/api/v1/playlist",
        params={"url": "https://www.deezer.com/playlist/908622995", "limit": 2},
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["playlist"]["title"] == "Drive Night"
    assert body["playlist"]["truncated"] is True
    assert len(body["tracks"]) == 2
    assert body["tracks"][0]["status"] == "ok"
    assert body["tracks"][0]["result"]["targets"]["spotify"]["url"] == "https://open.spotify.com/track/sp1"

    stream = client.get(
        "/api/v1/playlist/stream",
        params={"url": "https://www.deezer.com/playlist/908622995", "limit": 2},
    )
    assert stream.status_code == 200
    events = []
    for block in stream.text.strip().split("\n\n"):
        lines = block.splitlines()
        ev = lines[0].removeprefix("event: ")
        payload = json.loads(lines[1].removeprefix("data: "))
        events.append((ev, payload))
    assert events[0][0] == "meta"
    assert events[0][1]["title"] == "Drive Night"
    assert sum(1 for ev, _ in events if ev == "track") == 2
    assert events[-1][0] == "done"
    assert len(events[-1][1]["tracks"]) == 2
