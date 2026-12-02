from __future__ import annotations

import re
import time
from html import escape
from typing import Any
from urllib.parse import quote, urlparse

from fastapi import APIRouter, Query, Request
from fastapi.responses import HTMLResponse, Response

from linkhop.errors import AppError
from linkhop.models.api import ConvertResponse
from linkhop.og_image import render_og_card
from linkhop.routes.convert import convert as convert_view
from linkhop.routes.services import service_name
from linkhop.short_id import ShortIdService

router = APIRouter(tags=["share"])

_SHELL_TTL_SECONDS = 60
_OG_TYPES = {"track": "music.song", "album": "music.album", "artist": "profile"}
_SHARE_PATH_RE = re.compile(r"^/c/([A-Za-z0-9_-]+)/?$")


async def _frontend_shell(request: Request) -> str | None:
    cached: tuple[float, str] | None = getattr(request.app.state, "frontend_shell", None)
    if cached is not None and time.monotonic() - cached[0] < _SHELL_TTL_SECONDS:
        return cached[1]
    base = request.app.state.settings.frontend_url.rstrip("/")
    try:
        resp = await request.app.state.http.get(f"{base}/index.html")
        resp.raise_for_status()
    except Exception:
        # A stale shell still boots the app; no shell at all means the fallback page.
        return cached[1] if cached is not None else None
    request.app.state.frontend_shell = (time.monotonic(), resp.text)
    return resp.text


def _preview_tags(
    conversion: ConvertResponse, page_url: str, base_url: str, short_id: str
) -> tuple[str, str]:
    source = conversion.source
    title = " · ".join(filter(None, [source.title, ", ".join(source.artists)]))
    services = [source.service, *(
        sid for sid, target in conversion.targets.items()
        if target.status in {"ok", "ok_low"}
    )]
    og_image_url = f"{base_url}/c/{short_id}/og.png"
    oembed_url = f"{base_url}/api/v1/oembed?url={quote(page_url, safe='')}&format=json"
    tags = {
        "og:site_name": "linkhop",
        "og:type": _OG_TYPES[source.type],
        "og:title": title,
        "og:description": " · ".join(service_name(sid) for sid in services),
        "og:url": page_url,
        "og:image": og_image_url,
        "og:image:width": "1200",
        "og:image:height": "630",
    }
    html = "".join(
        f'<meta property="{name}" content="{escape(value, quote=True)}" />'
        for name, value in tags.items()
    )
    html += '<meta name="twitter:card" content="summary_large_image" />'
    html += (
        f'<link rel="alternate" type="application/json+oembed" '
        f'href="{escape(oembed_url, quote=True)}" title="{escape(title, quote=True)}" />'
    )
    return escape(title, quote=True), html


def _fallback(tags: str, title: str, source_url: str) -> str:
    target = escape(f"/?url={quote(source_url, safe='')}", quote=True)
    return (
        "<!doctype html><html><head><meta charset=\"utf-8\" />"
        f"<title>{title} · linkhop</title>{tags}"
        f'<meta http-equiv="refresh" content="0; url={target}" /></head>'
        f'<body><a href="{target}">linkhop</a></body></html>'
    )


@router.get("/c/{short_id}/og.png", include_in_schema=False)
async def share_og_image(short_id: str, request: Request) -> Response:
    async with request.app.state.session_factory() as session:
        row = await ShortIdService(session).peek(short_id)
    if row is None:
        raise AppError(
            code="share_not_found", status=404, message=f"short id not found: {short_id}"
        )

    conversion = await convert_view(request, url=row.source_url, targets=None, share=False)
    source = conversion.source
    services = [
        service_name(source.service),
        *(
            service_name(sid)
            for sid, target in conversion.targets.items()
            if target.status in {"ok", "ok_low"}
        ),
    ]
    png = render_og_card(
        title=source.title,
        subtitle=", ".join(source.artists),
        services=services,
    )
    return Response(
        content=png,
        media_type="image/png",
        headers={"Cache-Control": "public, max-age=3600"},
    )


@router.get("/api/v1/oembed")
async def oembed(
    request: Request,
    url: str = Query(..., description="Share page URL (/c/<short_id>)"),
    format: str = Query("json"),
) -> dict[str, Any]:
    if format.lower() != "json":
        raise AppError(
            code="unsupported_format", status=501, message="only json oEmbed is supported"
        )
    parsed = urlparse(url)
    m = _SHARE_PATH_RE.match(parsed.path or "")
    if not m:
        raise AppError(code="invalid_url", status=400, message="expected a /c/<id> share URL")
    short_id = m.group(1)
    async with request.app.state.session_factory() as session:
        row = await ShortIdService(session).peek(short_id)
    if row is None:
        raise AppError(
            code="share_not_found", status=404, message=f"short id not found: {short_id}"
        )

    conversion = await convert_view(request, url=row.source_url, targets=None, share=False)
    source = conversion.source
    base_url = f"{request.url.scheme}://{request.headers.get('host', '')}"
    return {
        "version": "1.0",
        "type": "link",
        "title": " · ".join(filter(None, [source.title, ", ".join(source.artists)])),
        "author_name": ", ".join(source.artists),
        "provider_name": "linkhop",
        "provider_url": base_url,
        "thumbnail_url": f"{base_url}/c/{short_id}/og.png",
        "thumbnail_width": 1200,
        "thumbnail_height": 630,
    }


@router.get("/c/{short_id}", include_in_schema=False, response_class=HTMLResponse)
async def share_page(short_id: str, request: Request) -> HTMLResponse:
    shell = await _frontend_shell(request)

    async with request.app.state.session_factory() as session:
        row = await ShortIdService(session).peek(short_id)
    if row is None:
        return HTMLResponse(shell or "", status_code=404)

    try:
        conversion = await convert_view(request, url=row.source_url, targets=None, share=False)
    except Exception:
        # The preview is a courtesy to link unfurlers; the app shows the real error.
        return HTMLResponse(shell or _fallback("", "linkhop", row.source_url))

    base_url = f"{request.url.scheme}://{request.headers.get('host', '')}"
    page_url = f"{base_url}/c/{short_id}"
    title, tags = _preview_tags(conversion, page_url, base_url, short_id)
    if shell is None:
        return HTMLResponse(_fallback(tags, title, row.source_url))

    html = shell.replace("<title>linkhop</title>", f"<title>{title} · linkhop</title>", 1)
    return HTMLResponse(html.replace("</head>", f"{tags}</head>", 1))
