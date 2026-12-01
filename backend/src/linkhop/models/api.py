from __future__ import annotations

from typing import Literal

from pydantic import BaseModel

from linkhop.models.domain import MatchType


class SourceContent(BaseModel):
    service: str
    type: Literal["track", "album", "artist"]
    id: str
    url: str
    title: str
    artists: list[str]
    album: str | None = None
    duration_ms: int | None = None
    isrc: str | None = None
    upc: str | None = None
    artwork: str = ""
    preview_url: str | None = None
    album_url: str | None = None


class TargetResult(BaseModel):
    status: Literal["ok", "ok_low", "not_found", "error"]
    url: str | None = None
    confidence: float | None = None
    match: MatchType | None = None
    message: str | None = None
    title: str | None = None
    artists: list[str] | None = None
    alternatives: list[TargetResult] | None = None


TargetResult.model_rebuild()


class ShareInfo(BaseModel):
    id: str
    url: str


class CacheInfo(BaseModel):
    hit: bool
    ttl_seconds: int


class ConvertResponse(BaseModel):
    source: SourceContent
    targets: dict[str, TargetResult]
    cache: CacheInfo
    share: ShareInfo | None = None
    opens: int | None = None


class SearchResult(BaseModel):
    service: str
    type: Literal["track", "album", "artist"]
    url: str
    title: str
    artists: list[str]
    album: str | None = None
    artwork: str = ""


class SearchResponse(BaseModel):
    results: list[SearchResult]


class ServiceInfo(BaseModel):
    id: str
    name: str
    capabilities: list[Literal["track", "album", "artist"]]


class ServicesResponse(BaseModel):
    services: list[ServiceInfo]


class HealthResponse(BaseModel):
    status: Literal["ok", "degraded"]
    redis: bool
    postgres: bool


class ErrorBody(BaseModel):
    code: str
    message: str


class ErrorResponse(BaseModel):
    error: ErrorBody


class BatchConvertRequest(BaseModel):
    urls: list[str] | None = None
    text: str | None = None
    targets: list[str] | None = None
    share: bool = False


class BatchConvertItem(BaseModel):
    url: str
    status: Literal["ok", "error"]
    result: ConvertResponse | None = None
    error: ErrorBody | None = None


class BatchConvertResponse(BaseModel):
    items: list[BatchConvertItem]
    truncated: bool = False


class PlaylistMeta(BaseModel):
    service: str
    id: str
    url: str
    title: str
    owner: str | None = None
    artwork: str = ""
    total_tracks: int
    limit: int
    truncated: bool = False


class PlaylistTrackResult(BaseModel):
    index: int
    url: str
    title: str
    artists: list[str]
    album: str | None = None
    duration_ms: int | None = None
    artwork: str = ""
    status: Literal["ok", "error"]
    result: ConvertResponse | None = None
    error: ErrorBody | None = None


class PlaylistResponse(BaseModel):
    playlist: PlaylistMeta
    tracks: list[PlaylistTrackResult]
