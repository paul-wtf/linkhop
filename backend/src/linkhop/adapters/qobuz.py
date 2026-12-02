from __future__ import annotations

from typing import Any

import httpx

from linkhop.adapters.base import AdapterCapabilities, AdapterError
from linkhop.models.domain import ContentType, ResolvedContent, SearchHit
from linkhop.url_parser import ParsedUrl


def _image(data: dict[str, Any]) -> str:
    img = data.get("image")
    if isinstance(img, dict):
        for key in ("large", "medium", "small", "thumbnail"):
            val = img.get(key)
            if isinstance(val, str) and val:
                return val
    return ""


class QobuzAdapter:
    service_id = "qobuz"
    capabilities = AdapterCapabilities(track=True, album=True, artist=True)

    _API = "https://www.qobuz.com/api.json/0.2"

    def __init__(self, client: httpx.AsyncClient, app_id: str) -> None:
        self._http = client
        self._app_id = app_id

    async def _get(self, path: str, params: dict[str, Any]) -> dict[str, Any] | None:
        try:
            resp = await self._http.get(
                f"{self._API}{path}",
                params={**params, "app_id": self._app_id},
            )
        except httpx.HTTPError as e:
            raise AdapterError("qobuz", f"GET {path}: {e}") from e
        if resp.status_code == 404:
            return None
        if resp.status_code >= 400:
            raise AdapterError("qobuz", f"GET {path}: {resp.status_code}")
        try:
            data = resp.json()
        except ValueError as e:
            raise AdapterError("qobuz", f"GET {path}: non-JSON response") from e
        return data if isinstance(data, dict) else None

    async def resolve(self, parsed: ParsedUrl) -> ResolvedContent | None:
        if parsed.type == "track":
            data = await self._get("/track/get", {"track_id": parsed.id})
            if not data or not data.get("id"):
                return None
            raw_album = data.get("album")
            album: dict[str, Any] = raw_album if isinstance(raw_album, dict) else {}
            raw_performer = data.get("performer")
            performer: dict[str, Any] = raw_performer if isinstance(raw_performer, dict) else {}
            raw_album_artist = album.get("artist")
            album_artist: dict[str, Any] = (
                raw_album_artist if isinstance(raw_album_artist, dict) else {}
            )
            artist_name = str(performer.get("name") or album_artist.get("name") or "").strip()
            duration = data.get("duration")
            album_id = album.get("id")
            return ResolvedContent(
                service=self.service_id,
                type=ContentType.TRACK,
                id=str(data["id"]),
                url=f"https://open.qobuz.com/track/{data['id']}",
                title=str(data.get("title") or ""),
                artists=(artist_name,) if artist_name else (),
                album=album.get("title"),
                duration_ms=int(duration) * 1000 if isinstance(duration, (int, float)) else None,
                isrc=data.get("isrc"),
                upc=None,
                artwork=_image(album),
                album_url=f"https://open.qobuz.com/album/{album_id}" if album_id else None,
            )

        if parsed.type == "album":
            data = await self._get("/album/get", {"album_id": parsed.id})
            if not data or not data.get("id"):
                return None
            raw_artist = data.get("artist")
            artist: dict[str, Any] = raw_artist if isinstance(raw_artist, dict) else {}
            artist_name = str(artist.get("name") or "").strip()
            return ResolvedContent(
                service=self.service_id,
                type=ContentType.ALBUM,
                id=str(data["id"]),
                url=f"https://open.qobuz.com/album/{data['id']}",
                title=str(data.get("title") or ""),
                artists=(artist_name,) if artist_name else (),
                album=None,
                duration_ms=None,
                isrc=None,
                upc=data.get("upc"),
                artwork=_image(data),
            )

        if parsed.type == "artist":
            data = await self._get("/artist/get", {"artist_id": parsed.id})
            if not data or not data.get("id"):
                return None
            name = str(data.get("name") or "")
            return ResolvedContent(
                service=self.service_id,
                type=ContentType.ARTIST,
                id=str(data["id"]),
                url=f"https://open.qobuz.com/artist/{data['id']}",
                title=name,
                artists=(name,) if name else (),
                album=None,
                duration_ms=None,
                isrc=None,
                upc=None,
                artwork=_image(data),
            )
        return None

    async def search(self, meta: ResolvedContent, target_type: ContentType) -> list[SearchHit]:
        if target_type == ContentType.ALBUM and meta.upc:
            data = await self._get("/catalog/search", {"query": meta.upc, "limit": 3})
            albums = (data or {}).get("albums", {}).get("items", [])
            for item in albums:
                if (
                    isinstance(item, dict)
                    and str(item.get("upc") or "") == meta.upc
                    and item.get("id")
                ):
                    aid = str(item["id"])
                    return [
                        SearchHit(
                            service=self.service_id,
                            id=aid,
                            url=f"https://open.qobuz.com/album/{aid}",
                            confidence=1.0,
                            match="upc",
                        )
                    ]

        if target_type == ContentType.TRACK and meta.isrc:
            data = await self._get("/catalog/search", {"query": meta.isrc, "limit": 3})
            tracks = (data or {}).get("tracks", {}).get("items", [])
            for item in tracks:
                if (
                    isinstance(item, dict)
                    and str(item.get("isrc") or "").upper() == meta.isrc.upper()
                    and item.get("id")
                ):
                    tid = str(item["id"])
                    return [
                        SearchHit(
                            service=self.service_id,
                            id=tid,
                            url=f"https://open.qobuz.com/track/{tid}",
                            confidence=1.0,
                            match="isrc",
                        )
                    ]

        query = (
            meta.title
            if target_type == ContentType.ARTIST or not meta.artists
            else f"{meta.title} {meta.artists[0]}"
        )
        data = await self._get("/catalog/search", {"query": query, "limit": 3})
        if not data:
            return []
        bucket = {
            ContentType.TRACK: ("tracks", "track"),
            ContentType.ALBUM: ("albums", "album"),
            ContentType.ARTIST: ("artists", "artist"),
        }[target_type]
        items = data.get(bucket[0], {}).get("items", [])[:3]
        return [
            SearchHit(
                service=self.service_id,
                id=str(item["id"]),
                url=f"https://open.qobuz.com/{bucket[1]}/{item['id']}",
                confidence=0.0,
                match="metadata",
            )
            for item in items
            if isinstance(item, dict) and item.get("id")
        ]
