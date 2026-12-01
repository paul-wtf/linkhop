import asyncio

import pytest

from linkhop.adapters.base import AdapterCapabilities, AdapterError
from linkhop.errors import SourceNotFoundError
from linkhop.models.domain import ContentType, ResolvedContent, SearchHit
from linkhop.pipeline import Pipeline
from linkhop.url_parser import ParsedUrl


def source_meta() -> ResolvedContent:
    return ResolvedContent(
        service="tidal", type=ContentType.TRACK, id="1",
        url="https://tidal.com/track/1", title="Nightcall",
        artists=("Kavinsky",), album="Outrun",
        duration_ms=257000, isrc="FR6V81200001", upc=None, artwork="",
    )


def target_meta(service: str, title: str = "Nightcall", duration_ms: int | None = 257000,
                artists: tuple[str, ...] = ("Kavinsky",)) -> ResolvedContent:
    return ResolvedContent(
        service=service, type=ContentType.TRACK, id="x",
        url=f"https://{service}/x", title=title,
        artists=artists, album=None,
        duration_ms=duration_ms, isrc=None, upc=None, artwork="",
    )


class FakeAdapter:
    capabilities = AdapterCapabilities(track=True, album=True, artist=True)

    def __init__(self, service_id, resolve_value=None, search_value=None,
                 raise_on_search=False, resolve_by_id=None, raise_on_resolve=False):
        self.service_id = service_id
        self._resolve_value = resolve_value
        self._search_value = search_value or []
        self._raise_search = raise_on_search
        self._resolve_by_id = resolve_by_id or {}
        self._raise_resolve = raise_on_resolve

    async def resolve(self, parsed):
        if self._raise_resolve:
            raise AdapterError(self.service_id, "resolve boom")
        if parsed.id in self._resolve_by_id:
            return self._resolve_by_id[parsed.id]
        return self._resolve_value

    async def search(self, meta, target_type):
        if self._raise_search:
            raise AdapterError(self.service_id, "boom")
        return self._search_value


async def test_pipeline_resolves_and_searches():
    tidal = FakeAdapter("tidal", resolve_value=source_meta())
    spotify = FakeAdapter("spotify", search_value=[
        SearchHit(service="spotify", id="sp1", url="https://open.spotify.com/track/sp1",
                  confidence=1.0, match="isrc"),
    ])
    deezer = FakeAdapter("deezer", search_value=[
        SearchHit(service="deezer", id="dz1", url="https://www.deezer.com/track/dz1",
                  confidence=1.0, match="isrc"),
    ])
    pipeline = Pipeline({"tidal": tidal, "spotify": spotify, "deezer": deezer})

    result = await pipeline.convert(ParsedUrl("tidal", "track", "1"))
    assert result.source.title == "Nightcall"
    assert result.targets["spotify"].status == "ok"
    assert result.targets["spotify"].match == "isrc"
    assert result.targets["deezer"].status == "ok"


async def test_pipeline_source_adapter_not_found_raises():
    tidal = FakeAdapter("tidal", resolve_value=None)
    pipeline = Pipeline({"tidal": tidal})

    with pytest.raises(SourceNotFoundError):
        await pipeline.convert(ParsedUrl("tidal", "track", "missing"))


async def test_pipeline_unknown_source_service_raises():
    pipeline = Pipeline({"spotify": FakeAdapter("spotify")})
    with pytest.raises(SourceNotFoundError):
        await pipeline.convert(ParsedUrl("tidal", "track", "1"))


async def test_pipeline_partial_results_on_adapter_error():
    tidal = FakeAdapter("tidal", resolve_value=source_meta())
    good = FakeAdapter("spotify", search_value=[
        SearchHit(service="spotify", id="sp1", url="...", confidence=1.0, match="isrc"),
    ])
    bad = FakeAdapter("deezer", raise_on_search=True)
    pipeline = Pipeline({"tidal": tidal, "spotify": good, "deezer": bad})

    result = await pipeline.convert(ParsedUrl("tidal", "track", "1"))
    assert result.targets["spotify"].status == "ok"
    assert result.targets["deezer"].status == "error"
    assert "boom" in (result.targets["deezer"].message or "")


async def test_pipeline_skips_source_service_in_targets():
    tidal = FakeAdapter("tidal", resolve_value=source_meta())
    pipeline = Pipeline({"tidal": tidal})

    result = await pipeline.convert(ParsedUrl("tidal", "track", "1"))
    assert "tidal" not in result.targets


async def test_pipeline_metadata_hit_is_scored_and_marked_ok():
    tidal = FakeAdapter("tidal", resolve_value=source_meta())
    spotify = FakeAdapter(
        "spotify",
        search_value=[
            SearchHit(service="spotify", id="sp1", url="https://open.spotify.com/track/sp1",
                      confidence=0.0, match="metadata"),
        ],
        resolve_by_id={"sp1": target_meta("spotify")},
    )
    pipeline = Pipeline({"tidal": tidal, "spotify": spotify})
    result = await pipeline.convert(ParsedUrl("tidal", "track", "1"))
    # perfect metadata match on track → status "ok", confidence near 1.0
    assert result.targets["spotify"].status == "ok"
    assert result.targets["spotify"].match == "metadata"
    assert result.targets["spotify"].confidence is not None
    assert result.targets["spotify"].confidence >= 0.95


async def test_pipeline_low_confidence_is_marked_ok_low():
    tidal = FakeAdapter("tidal", resolve_value=source_meta())
    # Weak candidate: same artist but clearly different title and a 7-second drift
    # lands the score between 0.4 and 0.7 — "ok_low".
    spotify = FakeAdapter(
        "spotify",
        search_value=[
            SearchHit(service="spotify", id="sp1", url="https://open.spotify.com/track/sp1",
                      confidence=0.0, match="metadata"),
        ],
        resolve_by_id={
            "sp1": target_meta("spotify", title="Daybreak", artists=("Kavinsky",),
                               duration_ms=250000),
        },
    )
    pipeline = Pipeline({"tidal": tidal, "spotify": spotify})
    result = await pipeline.convert(ParsedUrl("tidal", "track", "1"))
    assert result.targets["spotify"].status == "ok_low"
    assert result.targets["spotify"].match == "metadata"


async def test_pipeline_metadata_hit_below_threshold_is_not_found():
    tidal = FakeAdapter("tidal", resolve_value=source_meta())
    spotify = FakeAdapter(
        "spotify",
        search_value=[
            SearchHit(service="spotify", id="sp1", url="https://open.spotify.com/track/sp1",
                      confidence=0.0, match="metadata"),
        ],
        resolve_by_id={
            "sp1": target_meta("spotify", title="Completely Different",
                               artists=("Someone Else",), duration_ms=120000),
        },
    )
    pipeline = Pipeline({"tidal": tidal, "spotify": spotify})
    result = await pipeline.convert(ParsedUrl("tidal", "track", "1"))
    assert result.targets["spotify"].status == "not_found"


async def test_pipeline_empty_hits_is_not_found():
    tidal = FakeAdapter("tidal", resolve_value=source_meta())
    spotify = FakeAdapter("spotify", search_value=[])
    pipeline = Pipeline({"tidal": tidal, "spotify": spotify})
    result = await pipeline.convert(ParsedUrl("tidal", "track", "1"))
    assert result.targets["spotify"].status == "not_found"


async def test_pipeline_swallows_score_resolve_error():
    # A failure while fetching the target's full metadata for scoring must not
    # kill the whole conversion — that target becomes not_found, others proceed.
    tidal = FakeAdapter("tidal", resolve_value=source_meta())
    spotify = FakeAdapter(
        "spotify",
        search_value=[
            SearchHit(service="spotify", id="sp1", url="https://open.spotify.com/track/sp1",
                      confidence=0.0, match="metadata"),
        ],
        raise_on_resolve=True,
    )
    deezer = FakeAdapter("deezer", search_value=[
        SearchHit(service="deezer", id="dz1", url="https://www.deezer.com/track/dz1",
                  confidence=1.0, match="isrc"),
    ])
    pipeline = Pipeline({"tidal": tidal, "spotify": spotify, "deezer": deezer})
    result = await pipeline.convert(ParsedUrl("tidal", "track", "1"))
    assert result.targets["spotify"].status == "not_found"
    assert result.targets["deezer"].status == "ok"


async def test_pipeline_metadata_match_carries_the_matched_title_and_artists():
    tidal = FakeAdapter("tidal", resolve_value=source_meta())
    spotify = FakeAdapter(
        "spotify",
        search_value=[
            SearchHit(service="spotify", id="sp1", url="https://open.spotify.com/track/sp1",
                      confidence=0.0, match="metadata"),
        ],
        resolve_by_id={"sp1": target_meta(
            "spotify", title="Nightcall (Live)", artists=("Kavinsky", "Lovefoxxx"),
        )},
    )
    pipeline = Pipeline({"tidal": tidal, "spotify": spotify})
    result = await pipeline.convert(ParsedUrl("tidal", "track", "1"))
    assert result.targets["spotify"].title == "Nightcall (Live)"
    assert result.targets["spotify"].artists == ("Kavinsky", "Lovefoxxx")


async def test_pipeline_identifier_match_carries_no_title():
    tidal = FakeAdapter("tidal", resolve_value=source_meta())
    spotify = FakeAdapter("spotify", search_value=[
        SearchHit(service="spotify", id="sp1", url="https://open.spotify.com/track/sp1",
                  confidence=1.0, match="isrc"),
    ])
    pipeline = Pipeline({"tidal": tidal, "spotify": spotify})
    result = await pipeline.convert(ParsedUrl("tidal", "track", "1"))
    assert result.targets["spotify"].title is None
    assert result.targets["spotify"].artists is None


def apple_hit(preview_url: str | None) -> SearchHit:
    return SearchHit(
        service="apple_music", id="am1", url="https://music.apple.com/de/song/am1",
        confidence=0.0, match="metadata", preview_url=preview_url,
    )


async def test_pipeline_takes_the_preview_from_a_confident_match():
    tidal = FakeAdapter("tidal", resolve_value=source_meta())
    apple = FakeAdapter(
        "apple_music", search_value=[apple_hit("https://preview/x.m4a")],
        resolve_by_id={"am1": target_meta("apple_music")},
    )
    result = await Pipeline({"tidal": tidal, "apple_music": apple}).convert(
        ParsedUrl("tidal", "track", "1")
    )
    assert result.preview_url == "https://preview/x.m4a"


async def test_pipeline_ignores_the_preview_of_an_uncertain_match():
    tidal = FakeAdapter("tidal", resolve_value=source_meta())
    apple = FakeAdapter(
        "apple_music", search_value=[apple_hit("https://preview/x.m4a")],
        resolve_by_id={"am1": target_meta(
            "apple_music", title="Nightcall (Dustin N'Guyen Remix)", duration_ms=264000,
        )},
    )
    result = await Pipeline({"tidal": tidal, "apple_music": apple}).convert(
        ParsedUrl("tidal", "track", "1")
    )
    assert result.targets["apple_music"].status == "ok_low"
    assert result.preview_url is None


async def test_pipeline_prefers_the_preview_of_the_source():
    source = ResolvedContent(
        service="apple_music", type=ContentType.TRACK, id="1",
        url="https://music.apple.com/de/song/1", title="Nightcall",
        artists=("Kavinsky",), album="Outrun", duration_ms=257000,
        isrc=None, upc=None, artwork="", preview_url="https://preview/source.m4a",
    )
    apple = FakeAdapter("apple_music", resolve_value=source)
    result = await Pipeline({"apple_music": apple}).convert(
        ParsedUrl("apple_music", "track", "1")
    )
    assert result.preview_url == "https://preview/source.m4a"


class SlowAdapter(FakeAdapter):
    def __init__(self, service_id, delay, **kwargs):
        super().__init__(service_id, **kwargs)
        self._delay = delay

    async def search(self, meta, target_type):
        await asyncio.sleep(self._delay)
        return await super().search(meta, target_type)


async def test_search_targets_yields_each_service_as_soon_as_it_answers():
    tidal = FakeAdapter("tidal", resolve_value=source_meta())
    slow = SlowAdapter("spotify", 0.05, search_value=[
        SearchHit(service="spotify", id="sp1", url="https://open.spotify.com/track/sp1",
                  confidence=1.0, match="isrc"),
    ])
    fast = SlowAdapter("deezer", 0.0, search_value=[])
    pipeline = Pipeline({"tidal": tidal, "spotify": slow, "deezer": fast})
    parsed = ParsedUrl("tidal", "track", "1")
    source = await pipeline.resolve_source(parsed)
    assert pipeline.target_ids(parsed) == ["spotify", "deezer"]
    arrived = [
        (sid, outcome.status)
        async for sid, outcome in pipeline.search_targets(source, parsed)
    ]
    assert arrived == [("deezer", "not_found"), ("spotify", "ok")]


async def test_convert_keeps_the_configured_order_of_services():
    tidal = FakeAdapter("tidal", resolve_value=source_meta())
    slow = SlowAdapter("spotify", 0.05, search_value=[])
    fast = SlowAdapter("deezer", 0.0, search_value=[])
    result = await Pipeline({"tidal": tidal, "spotify": slow, "deezer": fast}).convert(
        ParsedUrl("tidal", "track", "1")
    )
    assert list(result.targets) == ["spotify", "deezer"]


async def test_pipeline_resolves_metadata_candidates_in_parallel():
    in_flight = 0
    max_in_flight = 0

    class ConcurrentResolveAdapter(FakeAdapter):
        async def resolve(self, parsed):
            nonlocal in_flight, max_in_flight
            in_flight += 1
            max_in_flight = max(max_in_flight, in_flight)
            try:
                await asyncio.sleep(0.02)
                return await super().resolve(parsed)
            finally:
                in_flight -= 1

    tidal = FakeAdapter("tidal", resolve_value=source_meta())
    spotify = ConcurrentResolveAdapter(
        "spotify",
        search_value=[
            SearchHit(service="spotify", id="sp1", url="https://open.spotify.com/track/sp1",
                      confidence=0.0, match="metadata"),
            SearchHit(service="spotify", id="sp2", url="https://open.spotify.com/track/sp2",
                      confidence=0.0, match="metadata"),
            SearchHit(service="spotify", id="sp3", url="https://open.spotify.com/track/sp3",
                      confidence=0.0, match="metadata"),
        ],
        resolve_by_id={
            "sp1": target_meta("spotify", title="Nightcall (Live)"),
            "sp2": target_meta("spotify", title="Nightcall"),
            "sp3": target_meta("spotify", title="Nightcall (Acoustic)"),
        },
    )
    result = await Pipeline({"tidal": tidal, "spotify": spotify}).convert(
        ParsedUrl("tidal", "track", "1")
    )
    assert max_in_flight == 3
    assert result.targets["spotify"].status == "ok"
    assert result.targets["spotify"].url == "https://open.spotify.com/track/sp2"
