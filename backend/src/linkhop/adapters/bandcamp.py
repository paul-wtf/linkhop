from __future__ import annotations

import json
import re
from typing import Any
from urllib.parse import urlparse

import httpx

from linkhop.adapters.base import AdapterCapabilities, AdapterError
from linkhop.models.domain import ContentType, ResolvedContent, SearchHit
from linkhop.url_parser import ParsedUrl, parse

_LD_JSON_RE = re.compile(
    r'<script[^>]+type=["\']application/ld\+json["\'][^>]*>(.*?)</script>',
    re.IGNORECASE | re.DOTALL,
)
_ISO_DURATION_RE = re.compile(r"^P(?:T)?(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?$")
_TYPE_CODE = {
    ContentType.TRACK: "t",
    ContentType.ALBUM: "a",
    ContentType.ARTIST: "b",
}


def _parse_iso_duration_ms(raw: Any) -> int | None:
    if not isinstance(raw, str):
        return None
    m = _ISO_DURATION_RE.match(raw.strip())
    if not m:
        return None
    hours = int(m.group(1) or 0)
    minutes = int(m.group(2) or 0)
    seconds = int(m.group(3) or 0)
    total = (hours * 3600 + minutes * 60 + seconds) * 1000
    return total if total > 0 else None


def _bandcamp_url(parsed: ParsedUrl) -> str | None:
    parts = parsed.id.split("/")
    if parsed.type == "artist" and len(parts) == 1:
        return f"https://{parts[0]}.bandcamp.com"
    if parsed.type in {"track", "album"} and len(parts) == 3 and parts[1] == parsed.type:
        return f"https://{parts[0]}.bandcamp.com/{parts[1]}/{parts[2]}"
    return None


def _extract_ld_json(html: str) -> dict[str, Any] | None:
    for m in _LD_JSON_RE.finditer(html):
        try:
            data = json.loads(m.group(1))
        except ValueError:
            continue
        if isinstance(data, dict) and data.get("@type") in {
            "MusicRecording",
            "MusicAlbum",
            "MusicGroup",
        }:
            return data
    return None


class BandcampAdapter:
    service_id = "bandcamp"
    capabilities = AdapterCapabilities(track=True, album=True, artist=True)

    _SEARCH_API = "https://bandcamp.com/api/fuzzysearch/2/app_autocomplete"

    def __init__(self, client: httpx.AsyncClient) -> None:
        self._http = client

    async def resolve(self, parsed: ParsedUrl) -> ResolvedContent | None:
        url = _bandcamp_url(parsed)
        if url is None:
            return None
        try:
            resp = await self._http.get(url, follow_redirects=False)
        except httpx.HTTPError as e:
            raise AdapterError("bandcamp", f"GET {url}: {e}") from e
        if resp.status_code == 404:
            return None
        if resp.status_code >= 400:
            raise AdapterError("bandcamp", f"GET {url}: {resp.status_code}")

        ld = _extract_ld_json(resp.text)
        if ld is None:
            return None

        title = str(ld.get("name") or "").strip()
        if not title:
            return None

        raw_img = ld.get("image")
        artwork = raw_img if isinstance(raw_img, str) else ""
        by_artist = ld.get("byArtist")
        artist_name = (
            str(by_artist.get("name") or "").strip()
            if isinstance(by_artist, dict)
            else ""
        )

        if parsed.type == "artist":
            return ResolvedContent(
                service=self.service_id,
                type=ContentType.ARTIST,
                id=parsed.id,
                url=url,
                title=title,
                artists=(title,),
                album=None,
                duration_ms=None,
                isrc=None,
                upc=None,
                artwork=artwork,
            )

        artists = (artist_name,) if artist_name else ()
        if parsed.type == "album":
            return ResolvedContent(
                service=self.service_id,
                type=ContentType.ALBUM,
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

        in_album = ld.get("inAlbum")
        album_name = (
            str(in_album.get("name") or "").strip() or None
            if isinstance(in_album, dict)
            else None
        )
        album_url = (
            in_album.get("@id")
            if isinstance(in_album, dict) and isinstance(in_album.get("@id"), str)
            else None
        )
        return ResolvedContent(
            service=self.service_id,
            type=ContentType.TRACK,
            id=parsed.id,
            url=url,
            title=title,
            artists=artists,
            album=album_name,
            duration_ms=_parse_iso_duration_ms(ld.get("duration")),
            isrc=None,
            upc=None,
            artwork=artwork,
            album_url=album_url,
        )

    async def search(self, meta: ResolvedContent, target_type: ContentType) -> list[SearchHit]:
        query = (
            meta.title
            if target_type == ContentType.ARTIST or not meta.artists
            else f"{meta.title} {meta.artists[0]}"
        )
        try:
            resp = await self._http.get(
                self._SEARCH_API,
                params={"q": query, "param_with_locations": "true"},
            )
        except httpx.HTTPError as e:
            raise AdapterError("bandcamp", f"search failed: {e}") from e
        if resp.status_code >= 400:
            raise AdapterError("bandcamp", f"search HTTP {resp.status_code}")
        try:
            data = resp.json()
        except ValueError as e:
            raise AdapterError("bandcamp", "search returned non-JSON") from e

        wanted = _TYPE_CODE[target_type]
        raw_results = data.get("results", []) if isinstance(data, dict) else []
        hits: list[SearchHit] = []
        for item in raw_results:
            if not isinstance(item, dict) or item.get("type") != wanted:
                continue
            item_url = item.get("url")
            if not isinstance(item_url, str):
                continue
            host = (urlparse(item_url).hostname or "").lower()
            if not host.endswith(".bandcamp.com"):
                continue
            try:
                parsed = parse(item_url)
            except Exception:
                continue
            if parsed.service != "bandcamp" or parsed.type != target_type.value:
                continue
            hits.append(
                SearchHit(
                    service=self.service_id,
                    id=parsed.id,
                    url=item_url,
                    confidence=0.0,
                    match="metadata",
                )
            )
            if len(hits) >= 3:
                break
        return hits
