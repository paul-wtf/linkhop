from __future__ import annotations

import httpx
import pytest
import respx

from linkhop.adapters import BandcampAdapter, QobuzAdapter, SoundCloudAdapter
from linkhop.adapters.base import AdapterCapabilities
from linkhop.models.domain import ContentType, ResolvedContent, SearchHit
from linkhop.pipeline import Pipeline
from linkhop.short_links import expand, is_short_link
from linkhop.url_parser import ParsedUrl, UnsupportedUrlError, parse, parse_identifier


def test_parse_youtube_and_new_services():
    assert parse("https://www.youtube.com/watch?v=dQw4w9WgXcQ") == ParsedUrl(
        "youtube_music", "track", "dQw4w9WgXcQ"
    )
    assert parse("https://youtu.be/dQw4w9WgXcQ") == ParsedUrl(
        "youtube_music", "track", "dQw4w9WgXcQ"
    )
    assert parse("https://artistname.bandcamp.com/track/my-song") == ParsedUrl(
        "bandcamp", "track", "artistname/track/my-song"
    )
    assert parse("https://artistname.bandcamp.com/album/my-lp") == ParsedUrl(
        "bandcamp", "album", "artistname/album/my-lp"
    )
    assert parse("https://artistname.bandcamp.com/") == ParsedUrl(
        "bandcamp", "artist", "artistname"
    )
    assert parse("https://soundcloud.com/daftpunk/around-the-world") == ParsedUrl(
        "soundcloud", "track", "daftpunk/around-the-world"
    )
    assert parse("https://soundcloud.com/daftpunk/sets/homework") == ParsedUrl(
        "soundcloud", "album", "daftpunk/sets/homework"
    )
    assert parse("https://soundcloud.com/daftpunk") == ParsedUrl(
        "soundcloud", "artist", "daftpunk"
    )
    with pytest.raises(UnsupportedUrlError):
        parse("https://soundcloud.com/discover")
    assert parse("https://open.qobuz.com/track/123456") == ParsedUrl("qobuz", "track", "123456")
    assert parse("https://play.qobuz.com/album/abc123") == ParsedUrl("qobuz", "album", "abc123")
    assert parse("https://www.qobuz.com/de-de/interpreter/daft-punk/777") == ParsedUrl(
        "qobuz", "artist", "777"
    )


def test_parse_identifier_isrc_and_upc():
    assert parse_identifier("USRC17607839") == ("isrc", "USRC17607839")
    assert parse_identifier("us-rc1-76-07839") == ("isrc", "USRC17607839")
    assert parse_identifier("isrc:GBAYE0601498") == ("isrc", "GBAYE0601498")
    assert parse_identifier("00602547288592"[:13]) == ("upc", "0060254728859")
    assert parse_identifier("upc:190295289263") == ("upc", "190295289263")
    assert parse_identifier("https://open.spotify.com/track/abc") is None
    assert parse_identifier("hello world") is None


@respx.mock
async def test_short_links_expand_aggregators_and_new_shorteners():
    assert is_short_link("https://apple.co/3xyz")
    assert is_short_link("https://dzr.page.link/abc")
    assert is_short_link("https://song.link/i/12345")
    assert is_short_link("https://odesli.co/s/abc")

    respx.get("https://apple.co/3xyz").mock(
        return_value=httpx.Response(
            302, headers={"location": "https://music.apple.com/de/song/12345"}
        )
    )
    respx.get("https://song.link/i/12345").mock(
        return_value=httpx.Response(
            200,
            text='<a href="https://open.spotify.com/track/4cOdK2wGLETKBW3PvgPWqT">Spotify</a>',
        )
    )
    respx.get("https://dzr.page.link/bad").mock(
        return_value=httpx.Response(302, headers={"location": "https://evil.example/steal"})
    )

    async with httpx.AsyncClient() as http:
        assert await expand("https://apple.co/3xyz", http) == "https://music.apple.com/de/song/12345"
        assert (
            await expand("https://song.link/i/12345", http)
            == "https://open.spotify.com/track/4cOdK2wGLETKBW3PvgPWqT"
        )
        with pytest.raises(UnsupportedUrlError):
            await expand("https://dzr.page.link/bad", http)


@respx.mock
async def test_bandcamp_adapter_resolve_and_search():
    html = """
    <html><head><script type="application/ld+json">
    {
      "@type": "MusicRecording",
      "name": "Nightcall",
      "byArtist": {"name": "Kavinsky"},
      "inAlbum": {"name": "OutRun", "@id": "https://kavinsky.bandcamp.com/album/outrun"},
      "image": "https://f4.bcbits.com/img/a123.jpg",
      "duration": "PT4M18S"
    }
    </script></head></html>
    """
    respx.get("https://kavinsky.bandcamp.com/track/nightcall").mock(
        return_value=httpx.Response(200, text=html)
    )
    respx.get("https://bandcamp.com/api/fuzzysearch/2/app_autocomplete").mock(
        return_value=httpx.Response(
            200,
            json={
                "results": [
                    {
                        "type": "t",
                        "url": "https://kavinsky.bandcamp.com/track/nightcall",
                    }
                ]
            },
        )
    )
    async with httpx.AsyncClient() as http:
        adapter = BandcampAdapter(http)
        resolved = await adapter.resolve(ParsedUrl("bandcamp", "track", "kavinsky/track/nightcall"))
        assert resolved is not None
        assert resolved.title == "Nightcall"
        assert resolved.artists == ("Kavinsky",)
        assert resolved.album == "OutRun"
        assert resolved.duration_ms == 258_000
        hits = await adapter.search(resolved, ContentType.TRACK)
        assert len(hits) == 1
        assert hits[0].id == "kavinsky/track/nightcall"


@respx.mock
async def test_soundcloud_adapter_resolve_and_search():
    respx.get("https://soundcloud.com/oembed").mock(
        return_value=httpx.Response(
            200,
            json={
                "title": "Nightcall by Kavinsky",
                "author_name": "Kavinsky",
                "thumbnail_url": "https://i1.sndcdn.com/art.jpg",
            },
        )
    )
    respx.get("https://api-v2.soundcloud.com/search/tracks").mock(
        return_value=httpx.Response(
            200,
            json={"collection": [{"permalink_url": "https://soundcloud.com/kavinsky/nightcall"}]},
        )
    )
    async with httpx.AsyncClient() as http:
        adapter = SoundCloudAdapter(http, client_id="cid")
        resolved = await adapter.resolve(ParsedUrl("soundcloud", "track", "kavinsky/nightcall"))
        assert resolved is not None
        assert resolved.title == "Nightcall"
        assert resolved.artists == ("Kavinsky",)
        hits = await adapter.search(resolved, ContentType.TRACK)
        assert len(hits) == 1
        assert hits[0].id == "kavinsky/nightcall"

        no_search = SoundCloudAdapter(http)
        assert await no_search.search(resolved, ContentType.TRACK) == []


@respx.mock
async def test_qobuz_adapter_resolve_and_search():
    respx.get("https://www.qobuz.com/api.json/0.2/track/get").mock(
        return_value=httpx.Response(
            200,
            json={
                "id": 999,
                "title": "Nightcall",
                "duration": 258,
                "isrc": "FRUM71000123",
                "performer": {"name": "Kavinsky"},
                "album": {
                    "id": "alb1",
                    "title": "OutRun",
                    "image": {"large": "https://static.qobuz.com/img.jpg"},
                },
            },
        )
    )
    respx.get("https://www.qobuz.com/api.json/0.2/catalog/search").mock(
        return_value=httpx.Response(
            200,
            json={"tracks": {"items": [{"id": 999, "isrc": "FRUM71000123"}]}},
        )
    )
    async with httpx.AsyncClient() as http:
        adapter = QobuzAdapter(http, app_id="app123")
        resolved = await adapter.resolve(ParsedUrl("qobuz", "track", "999"))
        assert resolved is not None
        assert resolved.isrc == "FRUM71000123"
        assert resolved.duration_ms == 258_000
        hits = await adapter.search(resolved, ContentType.TRACK)
        assert len(hits) == 1
        assert hits[0].match == "isrc"


class _AltAdapter:
    def __init__(
        self,
        sid: str,
        source: ResolvedContent,
        hits: list[SearchHit],
        metas: dict[str, ResolvedContent],
    ):
        self.service_id = sid
        self.capabilities = AdapterCapabilities(track=True, album=True, artist=True)
        self._source = source
        self._hits = hits
        self._metas = metas

    async def resolve(self, parsed: ParsedUrl) -> ResolvedContent | None:
        return self._metas.get(parsed.id, self._source)

    async def search(self, meta: ResolvedContent, target_type: ContentType) -> list[SearchHit]:
        return self._hits


async def test_pipeline_exposes_alternatives():
    source = ResolvedContent(
        service="spotify", type=ContentType.TRACK, id="s1",
        url="https://open.spotify.com/track/s1", title="Nightcall",
        artists=("Kavinsky",), album="OutRun", duration_ms=258_000,
        isrc=None, upc=None, artwork="",
    )
    alt1 = ResolvedContent(
        service="deezer", type=ContentType.TRACK, id="d1",
        url="https://www.deezer.com/track/1", title="Nightcall (Live)",
        artists=("Kavinsky",), album="Live", duration_ms=260_000,
        isrc=None, upc=None, artwork="",
    )
    alt2 = ResolvedContent(
        service="deezer", type=ContentType.TRACK, id="d2",
        url="https://www.deezer.com/track/2", title="Nightcall (Acoustic)",
        artists=("Kavinsky",), album="Acoustic", duration_ms=255_000,
        isrc=None, upc=None, artwork="",
    )
    hits = [
        SearchHit(service="deezer", id="d1", url=alt1.url, confidence=0.0, match="metadata"),
        SearchHit(service="deezer", id="d2", url=alt2.url, confidence=0.0, match="metadata"),
    ]
    p = Pipeline({
        "spotify": _AltAdapter("spotify", source, [], {"s1": source}),
        "deezer": _AltAdapter("deezer", alt1, hits, {"d1": alt1, "d2": alt2}),
    })
    out = await p.convert(ParsedUrl("spotify", "track", "s1"))
    target = out.targets["deezer"]
    assert target.status in {"ok", "ok_low"}
    assert len(target.alternatives) == 1
    assert target.alternatives[0].url != target.url
