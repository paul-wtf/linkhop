from __future__ import annotations

from fastapi import APIRouter, Request
from fastapi.responses import PlainTextResponse

from linkhop.metrics import MetricsRegistry

router = APIRouter(prefix="/api/v1", tags=["ops"])


@router.get("/metrics", include_in_schema=False, response_class=PlainTextResponse)
async def metrics(request: Request) -> PlainTextResponse:
    registry: MetricsRegistry = request.app.state.metrics
    return PlainTextResponse(
        content=registry.render(),
        media_type="text/plain; version=0.0.4; charset=utf-8",
    )
