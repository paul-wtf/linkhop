from __future__ import annotations

import asyncio
from collections.abc import AsyncIterator

from fastapi import APIRouter, Depends, Query, Request
from fastapi.responses import StreamingResponse

from linkhop.errors import AppError, SourceNotFoundError
from linkhop.middleware import enforce_rate_limit
from linkhop.models.api import (
    ErrorBody,
    PlaylistMeta,
    PlaylistResponse,
    PlaylistTrackResult,
)
from linkhop.playlists import PlaylistData, PlaylistTrack, fetch_playlist, parse_playlist_url
from linkhop.routes.convert import _sse
from linkhop.routes.convert import convert as convert_view
from linkhop.url_parser import UnsupportedUrlError

router = APIRouter(prefix="/api/v1", tags=["playlist"])

_DEFAULT_LIMIT = 50
_MAX_LIMIT = 100
_CONCURRENCY = 4


def _meta(data: PlaylistData, limit: int) -> PlaylistMeta:
    return PlaylistMeta(
        service=data.service,
        id=data.id,
        url=data.url,
        title=data.title,
        owner=data.owner,
        artwork=data.artwork,
        total_tracks=data.total_tracks,
        limit=limit,
        truncated=data.total_tracks > len(data.tracks),
    )


async def _convert_track(
    request: Request,
    index: int,
    track: PlaylistTrack,
    sem: asyncio.Semaphore,
    targets: str | None,
) -> PlaylistTrackResult:
    async with sem:
        try:
            res = await convert_view(request, url=track.url, targets=targets, share=False)
            return PlaylistTrackResult(
                index=index,
                url=track.url,
                title=res.source.title or track.title,
                artists=res.source.artists or list(track.artists),
                album=res.source.album or track.album,
                duration_ms=res.source.duration_ms or track.duration_ms,
                artwork=res.source.artwork or track.artwork,
                status="ok",
                result=res,
            )
        except UnsupportedUrlError as e:
            err = ErrorBody(code="unsupported_service", message=str(e))
        except SourceNotFoundError as e:
            err = ErrorBody(code="source_unavailable", message=str(e))
        except AppError as e:
            err = ErrorBody(code=e.code, message=e.message)
        except Exception as e:
            err = ErrorBody(code="server_error", message=str(e))
        return PlaylistTrackResult(
            index=index,
            url=track.url,
            title=track.title,
            artists=list(track.artists),
            album=track.album,
            duration_ms=track.duration_ms,
            artwork=track.artwork,
            status="error",
            error=err,
        )


@router.get("/playlist/stream", response_class=StreamingResponse)
async def playlist_stream(
    request: Request,
    url: str = Query(..., description="Public playlist URL"),
    limit: int = Query(_DEFAULT_LIMIT, ge=1, le=_MAX_LIMIT),
    targets: str | None = Query(None, description="Comma-separated target service ids"),
    _rl=Depends(enforce_rate_limit),
) -> StreamingResponse:
    parsed = parse_playlist_url(url)
    data = await fetch_playlist(
        parsed, request.app.state.adapters, request.app.state.http, limit=limit
    )
    meta = _meta(data, limit)
    total = len(data.tracks)

    async def events() -> AsyncIterator[str]:
        yield _sse("meta", meta)
        sem = asyncio.Semaphore(_CONCURRENCY)
        tasks = [
            asyncio.ensure_future(_convert_track(request, idx, tr, sem, targets))
            for idx, tr in enumerate(data.tracks)
        ]
        results: dict[int, PlaylistTrackResult] = {}
        try:
            for finished in asyncio.as_completed(tasks):
                item = await finished
                results[item.index] = item
                yield _sse(
                    "track",
                    {
                        "index": item.index,
                        "total": total,
                        "item": item.model_dump(mode="json"),
                    },
                )
        finally:
            for task in tasks:
                task.cancel()

        ordered = [results[i] for i in range(total) if i in results]
        yield _sse("done", PlaylistResponse(playlist=meta, tracks=ordered))

    headers = {"Cache-Control": "no-cache", "X-Accel-Buffering": "no"}
    headers.update(getattr(request.state, "rate_limit_headers", {}))
    return StreamingResponse(events(), media_type="text/event-stream", headers=headers)


@router.get("/playlist", response_model=PlaylistResponse)
async def playlist(
    request: Request,
    url: str = Query(..., description="Public playlist URL"),
    limit: int = Query(_DEFAULT_LIMIT, ge=1, le=_MAX_LIMIT),
    targets: str | None = Query(None, description="Comma-separated target service ids"),
    _rl=Depends(enforce_rate_limit),
) -> PlaylistResponse:
    parsed = parse_playlist_url(url)
    data = await fetch_playlist(
        parsed, request.app.state.adapters, request.app.state.http, limit=limit
    )
    meta = _meta(data, limit)
    sem = asyncio.Semaphore(_CONCURRENCY)
    items = await asyncio.gather(
        *(_convert_track(request, idx, tr, sem, targets) for idx, tr in enumerate(data.tracks))
    )
    return PlaylistResponse(playlist=meta, tracks=list(items))
