from __future__ import annotations

from typing import Literal
from urllib.parse import urlencode

from fastapi import APIRouter, Depends, Query, Request
from fastapi.responses import RedirectResponse

from linkhop.errors import AppError, SourceNotFoundError
from linkhop.middleware import enforce_rate_limit
from linkhop.models.api import ConvertResponse
from linkhop.models.domain import ContentType
from linkhop.routes.convert import convert as convert_view
from linkhop.routes.match import resolve_metadata_url
from linkhop.routes.services import KNOWN_SERVICES
from linkhop.short_id import ShortIdService

router = APIRouter(tags=["redirect"])


def _check_service(service: str, request: Request) -> None:
    if service not in KNOWN_SERVICES and service not in request.app.state.adapters:
        raise AppError(code="unknown_service", status=404, message=f"unknown service: {service}")


def _target_url_for(conversion: ConvertResponse, service: str) -> str | None:
    if conversion.source.service == service:
        return conversion.source.url
    target = conversion.targets.get(service)
    if target is not None and target.status in {"ok", "ok_low"} and target.url:
        return target.url
    return None


@router.get("/go/{service}", include_in_schema=False)
async def go(
    service: str,
    request: Request,
    url: str | None = Query(None, description="Music-service URL"),
    type: Literal["track", "album", "artist"] = Query("track"),
    title: str | None = Query(None, min_length=1, max_length=200),
    artist: str | None = Query(None, min_length=1, max_length=200),
    album: str | None = Query(None, max_length=200),
    _rl=Depends(enforce_rate_limit),
) -> RedirectResponse:
    _check_service(service, request)

    if url:
        source_url = url
    elif title or artist:
        source_url = await resolve_metadata_url(
            request,
            content_type=ContentType(type),
            title=title,
            artist=artist,
            album=album,
        )
    else:
        raise AppError(
            code="invalid_query",
            status=400,
            message="url or title/artist is required",
        )

    conversion = await convert_view(request, url=source_url, targets=None, share=False)
    dest = _target_url_for(conversion, service)
    if dest is not None:
        return RedirectResponse(url=dest, status_code=302)

    async with request.app.state.session_factory() as session:
        sid = await ShortIdService(session).get_or_create(
            source_service=conversion.source.service,
            source_type=conversion.source.type,
            source_id=conversion.source.id,
            source_url=conversion.source.url,
        )
    return RedirectResponse(url=f"/c/{sid}", status_code=302)


@router.get("/c/{short_id}/{service}", include_in_schema=False)
async def open_share_service(
    short_id: str,
    service: str,
    request: Request,
    _rl=Depends(enforce_rate_limit),
) -> RedirectResponse:
    _check_service(service, request)

    async with request.app.state.session_factory() as session:
        row = await ShortIdService(session).lookup(short_id)
        if row is None:
            raise AppError(
                code="share_not_found",
                status=404,
                message=f"short id not found: {short_id}",
            )
        source_url = row.source_url

    conversion = await convert_view(request, url=source_url, targets=None, share=False)
    dest = _target_url_for(conversion, service)
    if dest is not None:
        return RedirectResponse(url=dest, status_code=302)
    return RedirectResponse(url=f"/c/{short_id}", status_code=302)


@router.get("/match", include_in_schema=False)
async def match_redirect(
    request: Request,
    type: Literal["track", "album", "artist"] = Query("track"),
    title: str | None = Query(None, min_length=1, max_length=200),
    artist: str | None = Query(None, min_length=1, max_length=200),
    album: str | None = Query(None, max_length=200),
    _rl=Depends(enforce_rate_limit),
) -> RedirectResponse:
    try:
        source_url = await resolve_metadata_url(
            request,
            content_type=ContentType(type),
            title=title,
            artist=artist,
            album=album,
        )
        conversion = await convert_view(request, url=source_url, targets=None, share=True)
    except SourceNotFoundError:
        query = " ".join(part.strip() for part in (artist or "", title or "") if part.strip())
        dest = f"/?{urlencode({'q': query})}" if query else "/"
        return RedirectResponse(url=dest, status_code=302)

    if conversion.share is not None:
        return RedirectResponse(url=f"/c/{conversion.share.id}", status_code=302)
    return RedirectResponse(url=f"/?{urlencode({'url': conversion.source.url})}", status_code=302)
