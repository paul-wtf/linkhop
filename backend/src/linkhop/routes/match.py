from __future__ import annotations

import asyncio
from typing import Literal

from fastapi import APIRouter, Depends, Query, Request

from linkhop.adapters.base import AdapterError, ServiceAdapter
from linkhop.cache import Cache
from linkhop.errors import AppError, SourceNotFoundError
from linkhop.matching import score_candidate, threshold_status, title_similarity
from linkhop.middleware import enforce_rate_limit
from linkhop.models.api import ConvertResponse
from linkhop.models.domain import ContentType, ResolvedContent, SearchHit
from linkhop.routes.convert import convert as convert_view
from linkhop.url_parser import ParsedUrl

router = APIRouter(prefix="/api/v1", tags=["match"])

_PREFERRED_ORDER = ("deezer", "spotify", "tidal", "apple_music", "youtube_music")
_CACHE_TTL_SECONDS = 3600


def _clean(value: str | None) -> str | None:
    if value is None:
        return None
    cleaned = " ".join(value.split())
    return cleaned or None


async def _resolve_candidate(
    adapter: ServiceAdapter, service_id: str, hit: SearchHit, content_type: ContentType
) -> ResolvedContent | None:
    try:
        return await adapter.resolve(
            ParsedUrl(service=service_id, type=content_type.value, id=hit.id)
        )
    except Exception:
        return None


async def resolve_metadata_url(
    request: Request,
    *,
    content_type: ContentType,
    title: str | None,
    artist: str | None,
    album: str | None,
) -> str:
    clean_title = _clean(title)
    clean_artist = _clean(artist)
    clean_album = _clean(album)

    effective_artists: tuple[str, ...]
    if content_type == ContentType.ARTIST:
        effective_title = clean_title or clean_artist
        if not effective_title:
            raise AppError(
                code="invalid_query",
                status=400,
                message="artist or title is required for artist matches",
            )
        effective_artists = (effective_title,)
    else:
        if not clean_title:
            raise AppError(
                code="invalid_query",
                status=400,
                message="title is required for track and album matches",
            )
        effective_title = clean_title
        effective_artists = (clean_artist,) if clean_artist else ()

    adapters: dict[str, ServiceAdapter] = request.app.state.adapters
    cache: Cache = request.app.state.cache
    fingerprint = "+".join(sorted(adapters))
    cache_key = (
        f"match:{fingerprint}:{content_type.value}:"
        f"{(clean_artist or '').lower()}:{effective_title.lower()}:{(clean_album or '').lower()}"
    )
    cached_url = await cache.get(cache_key)
    if isinstance(cached_url, str):
        return cached_url

    query_meta = ResolvedContent(
        service="",
        type=content_type,
        id="",
        url="",
        title=effective_title,
        artists=effective_artists,
        album=clean_album,
        duration_ms=None,
        isrc=None,
        upc=None,
        artwork="",
    )

    ordered_ids = [sid for sid in _PREFERRED_ORDER if sid in adapters] + [
        sid for sid in adapters if sid not in _PREFERRED_ORDER
    ]

    best_url: str | None = None
    best_score = 0.0
    best_rank = (0.0, 0)

    for sid in ordered_ids:
        adapter = adapters[sid]
        if not adapter.capabilities.supports(content_type):
            continue
        try:
            hits = await adapter.search(query_meta, content_type)
        except (AdapterError, Exception):
            continue
        if not hits:
            continue

        resolved = await asyncio.gather(
            *(_resolve_candidate(adapter, sid, hit, content_type) for hit in hits)
        )
        for candidate in resolved:
            if candidate is None:
                continue
            score = score_candidate(query_meta, candidate, match="metadata")
            album_match = int(
                content_type == ContentType.TRACK
                and bool(clean_album)
                and bool(candidate.album)
                and title_similarity(clean_album or "", candidate.album or "") >= 0.7
            )
            rank = (score, album_match)
            if rank > best_rank:
                best_rank = rank
                best_score = score
                best_url = candidate.url
        if threshold_status(best_score) == "ok" and best_url is not None:
            await cache.set(cache_key, best_url, ttl=_CACHE_TTL_SECONDS)
            return best_url

    if threshold_status(best_score) != "not_found" and best_url is not None:
        await cache.set(cache_key, best_url, ttl=_CACHE_TTL_SECONDS)
        return best_url

    raise SourceNotFoundError("no matching content found")


@router.get("/match", response_model=ConvertResponse)
async def match(
    request: Request,
    type: Literal["track", "album", "artist"] = Query(
        "track", description="Content type to match"
    ),
    title: str | None = Query(
        None, min_length=1, max_length=200, description="Track, album, or artist name"
    ),
    artist: str | None = Query(
        None, min_length=1, max_length=200, description="Artist name"
    ),
    album: str | None = Query(
        None, max_length=200, description="Optional album name hint for tracks"
    ),
    targets: str | None = Query(None, description="Comma-separated list of target service ids"),
    share: bool = Query(False, description="If true, produce a share short-id"),
    _rl=Depends(enforce_rate_limit),
) -> ConvertResponse:
    matched_url = await resolve_metadata_url(
        request,
        content_type=ContentType(type),
        title=title,
        artist=artist,
        album=album,
    )
    return await convert_view(request, url=matched_url, targets=targets, share=share)
