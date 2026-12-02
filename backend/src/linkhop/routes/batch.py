from __future__ import annotations

import asyncio
import re

from fastapi import APIRouter, Depends, Request

from linkhop.errors import AppError, SourceNotFoundError
from linkhop.middleware import enforce_rate_limit
from linkhop.models.api import (
    BatchConvertItem,
    BatchConvertRequest,
    BatchConvertResponse,
    ErrorBody,
)
from linkhop.routes.convert import convert as convert_view
from linkhop.short_links import is_short_link
from linkhop.url_parser import UnsupportedUrlError, parse, parse_identifier

router = APIRouter(prefix="/api/v1", tags=["batch"])

_MAX_BATCH = 20
_CONCURRENCY = 4
_TOKEN_RE = re.compile(
    r"(?:https?://\S+|spotify:[a-z]+:[A-Za-z0-9]+|"
    r"\b(?:isrc:)?[A-Za-z]{2}-?[A-Za-z0-9]{3}-?\d{2}-?\d{5}\b|"
    r"\b(?:upc:|ean:)?\d{12,13}\b)",
    re.IGNORECASE,
)
_TRAILING_PUNCT = ">).,!?\"'];:"


def _is_recognized(candidate: str) -> bool:
    if is_short_link(candidate) or parse_identifier(candidate) is not None:
        return True
    try:
        parse(candidate)
    except UnsupportedUrlError:
        return False
    return True


def extract_music_links(text: str) -> list[str]:
    seen: set[str] = set()
    found: list[str] = []
    for match in _TOKEN_RE.finditer(text):
        candidate = match.group(0).rstrip(_TRAILING_PUNCT)
        if not candidate or candidate in seen:
            continue
        if _is_recognized(candidate):
            seen.add(candidate)
            found.append(candidate)
    return found


@router.post("/convert/batch", response_model=BatchConvertResponse)
async def convert_batch(
    body: BatchConvertRequest,
    request: Request,
    _rl=Depends(enforce_rate_limit),
) -> BatchConvertResponse:
    raw_urls: list[str] = []
    truncated = False

    if body.urls is not None:
        seen: set[str] = set()
        for entry in body.urls:
            cleaned = entry.strip()
            if cleaned and cleaned not in seen:
                seen.add(cleaned)
                raw_urls.append(cleaned)
        if len(raw_urls) > _MAX_BATCH:
            raise AppError(
                code="batch_too_large",
                status=400,
                message=f"batch supports at most {_MAX_BATCH} URLs",
            )
    elif body.text is not None:
        extracted = extract_music_links(body.text)
        if len(extracted) > _MAX_BATCH:
            truncated = True
            raw_urls = extracted[:_MAX_BATCH]
        else:
            raw_urls = extracted

    if not raw_urls:
        raise AppError(
            code="empty_batch",
            status=400,
            message="provide at least one supported music URL or identifier",
        )

    targets_csv = ",".join(body.targets) if body.targets else None
    sem = asyncio.Semaphore(_CONCURRENCY)

    async def convert_one(url: str) -> BatchConvertItem:
        async with sem:
            try:
                res = await convert_view(
                    request, url=url, targets=targets_csv, share=body.share
                )
                return BatchConvertItem(url=url, status="ok", result=res)
            except UnsupportedUrlError as e:
                return BatchConvertItem(
                    url=url,
                    status="error",
                    error=ErrorBody(code="unsupported_service", message=str(e)),
                )
            except SourceNotFoundError as e:
                return BatchConvertItem(
                    url=url,
                    status="error",
                    error=ErrorBody(code="source_unavailable", message=str(e)),
                )
            except AppError as e:
                return BatchConvertItem(
                    url=url,
                    status="error",
                    error=ErrorBody(code=e.code, message=e.message),
                )
            except Exception as e:
                return BatchConvertItem(
                    url=url,
                    status="error",
                    error=ErrorBody(code="server_error", message=str(e)),
                )

    items = await asyncio.gather(*(convert_one(u) for u in raw_urls))
    return BatchConvertResponse(items=list(items), truncated=truncated)
