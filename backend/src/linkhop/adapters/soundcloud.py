from __future__ import annotations

from typing import Any

import httpx

from linkhop.adapters.base import AdapterCapabilities, AdapterError
from linkhop.models.domain import ContentType, ResolvedContent, SearchHit
from linkhop.url_parser import ParsedUrl, parse

_SEARCH_PATH = {
    ContentType.TRACK: "/search/tracks",
    ContentType.ALBUM: "/search/playlists",
    ContentType.ARTIST: "/search/users",
}


def _strip_author_suffix(title: str, author: str) -> str:
    suffix = f" by {author}"
    if author and title.lower().endswith(suffix.lower()):
        return title[: -len(suffix)].strip()
    return title


class SoundCloudAdapter:
    service_id = "soundcloud"
    capabilities = AdapterCapabilities(track=True, album=True, artist=True)

    _OEMBED = "https://soundcloud.com/oembed"
    _API = "https://api-v2.soundcloud.com"

    def __init__(self, client: httpx.AsyncClient, client_id: str = "") -> None:
        self._http = client
        self._client_id = client_id

    async def resolve(self, parsed: ParsedUrl) -> ResolvedContent | None:
        url = f"https://soundcloud.com/{parsed.id}"
        try:
            resp = await self._http.get(
                self._OEMBED,
                params={"format": "json", "url": url},
            )
        except httpx.HTTPError as e:
            raise AdapterError("soundcloud", f"oembed failed: {e}") from e
        if resp.status_code == 404:
            return None
        if resp.status_code >= 400:
            raise AdapterError("soundcloud", f"oembed HTTP {resp.status_code}")
        try:
            data: dict[str, Any] = resp.json()
        except ValueError as e:
            raise AdapterError("soundcloud", "oembed returned non-JSON") from e

        raw_title = str(data.get("title") or "").strip()
        author = str(data.get("author_name") or "").strip()
        if not raw_title and not author:
            return None
        artwork = str(data.get("thumbnail_url") or "")

        if parsed.type == "artist":
            name = author or raw_title
            return ResolvedContent(
                service=self.service_id,
                type=ContentType.ARTIST,
                id=parsed.id,
                url=url,
                title=name,
                artists=(name,),
                album=None,
                duration_ms=None,
                isrc=None,
                upc=None,
                artwork=artwork,
            )

        title = _strip_author_suffix(raw_title, author) or raw_title
        artists = (author,) if author else ()
        return ResolvedContent(
            service=self.service_id,
            type=ContentType(parsed.type),
            id=parsed.id,
            url=url,
            title=title,
            artists=artists,
            album=None,
            duration_ms=None,
            isrc=None,
            upc=None,
            artwork=artwork,
        )

    async def search(self, meta: ResolvedContent, target_type: ContentType) -> list[SearchHit]:
        if not self._client_id:
            return []
        query = (
            meta.title
            if target_type == ContentType.ARTIST or not meta.artists
            else f"{meta.title} {meta.artists[0]}"
        )
        try:
            resp = await self._http.get(
                f"{self._API}{_SEARCH_PATH[target_type]}",
                params={"q": query, "client_id": self._client_id, "limit": 3},
            )
        except httpx.HTTPError as e:
            raise AdapterError("soundcloud", f"search failed: {e}") from e
        if resp.status_code >= 400:
            raise AdapterError("soundcloud", f"search HTTP {resp.status_code}")
        try:
            data = resp.json()
        except ValueError as e:
            raise AdapterError("soundcloud", "search returned non-JSON") from e

        collection = data.get("collection", []) if isinstance(data, dict) else []
        hits: list[SearchHit] = []
        for item in collection:
            if not isinstance(item, dict):
                continue
            permalink = item.get("permalink_url")
            if not isinstance(permalink, str):
                continue
            try:
                parsed = parse(permalink)
            except Exception:
                continue
            if parsed.service != "soundcloud" or parsed.type != target_type.value:
                continue
            hits.append(
                SearchHit(
                    service=self.service_id,
                    id=parsed.id,
                    url=permalink,
                    confidence=0.0,
                    match="metadata",
                )
            )
            if len(hits) >= 3:
                break
        return hits
