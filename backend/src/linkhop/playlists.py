from __future__ import annotations

import re
from dataclasses import dataclass
from typing import Any
from urllib.parse import parse_qs, urlparse

import httpx

from linkhop.adapters.base import AdapterError, ServiceAdapter
from linkhop.adapters.spotify import SpotifyAdapter
from linkhop.adapters.tidal import TidalAdapter
from linkhop.adapters.youtube_music import YouTubeMusicAdapter
from linkhop.errors import SourceNotFoundError
from linkhop.url_parser import UnsupportedUrlError

_SPOTIFY_PLAYLIST = re.compile(r"^(?:/intl-[A-Za-z-]+)?/playlist/([A-Za-z0-9]+)/?$")
_DEEZER_PLAYLIST = re.compile(r"^(?:/[a-z]{2})?/playlist/(\d+)/?$")
_TIDAL_PLAYLIST = re.compile(r"^(?:/browse)?/playlist/([0-9a-fA-F-]+)(?:/.*)?$")
_YT_PLAYLIST_ID = re.compile(r"^[A-Za-z0-9_-]{2,}$")


@dataclass(frozen=True, slots=True)
class ParsedPlaylist:
    service: str
    id: str


@dataclass(frozen=True, slots=True)
class PlaylistTrack:
    url: str
    title: str
    artists: tuple[str, ...]
    album: str | None = None
    duration_ms: int | None = None
    artwork: str = ""


@dataclass(frozen=True, slots=True)
class PlaylistData:
    service: str
    id: str
    url: str
    title: str
    owner: str | None
    artwork: str
    total_tracks: int
    tracks: tuple[PlaylistTrack, ...]


def parse_playlist_url(url: str) -> ParsedPlaylist:
    raw = url.strip()
    if not raw:
        raise UnsupportedUrlError("empty playlist URL")
    if raw.startswith("spotify:playlist:"):
        pid = raw.split(":", 2)[2]
        if pid and re.match(r"^[A-Za-z0-9]+$", pid):
            return ParsedPlaylist("spotify", pid)
        raise UnsupportedUrlError("invalid spotify playlist URI")

    parsed = urlparse(raw)
    if parsed.scheme not in {"http", "https"}:
        raise UnsupportedUrlError(f"unsupported scheme: {parsed.scheme}")
    host = (parsed.hostname or "").lower()
    path = parsed.path or "/"

    if host in {"open.spotify.com", "spotify.com"}:
        m = _SPOTIFY_PLAYLIST.match(path)
        if m:
            return ParsedPlaylist("spotify", m.group(1))
    elif host in {"www.deezer.com", "deezer.com"}:
        m = _DEEZER_PLAYLIST.match(path)
        if m:
            return ParsedPlaylist("deezer", m.group(1))
    elif host in {"tidal.com", "www.tidal.com", "listen.tidal.com"}:
        m = _TIDAL_PLAYLIST.match(path)
        if m:
            return ParsedPlaylist("tidal", m.group(1))
    elif host in {"music.youtube.com", "www.youtube.com", "youtube.com", "m.youtube.com"}:
        if path.rstrip("/") == "/playlist":
            lid = parse_qs(parsed.query).get("list", [""])[0]
            if _YT_PLAYLIST_ID.match(lid) and not lid.startswith("OLAK5uy_"):
                return ParsedPlaylist("youtube_music", lid)

    raise UnsupportedUrlError(f"not a supported public playlist URL: {host}")


async def _fetch_deezer(pid: str, http: httpx.AsyncClient, limit: int) -> PlaylistData:
    resp = await http.get(f"https://api.deezer.com/playlist/{pid}")
    if resp.status_code == 404:
        raise SourceNotFoundError(f"playlist not found: deezer/{pid}")
    if resp.status_code >= 400:
        raise AdapterError("deezer", f"playlist fetch failed: {resp.status_code}")
    data: dict[str, Any] = resp.json()
    if data.get("error"):
        raise SourceNotFoundError(f"playlist not found: deezer/{pid}")

    raw_tracks = (data.get("tracks") or {}).get("data") or []
    tracks: list[PlaylistTrack] = []
    for item in raw_tracks[:limit]:
        tid = item.get("id")
        if not tid:
            continue
        artist = (item.get("artist") or {}).get("name")
        album_obj = item.get("album") or {}
        dur = item.get("duration")
        tracks.append(
            PlaylistTrack(
                url=item.get("link") or f"https://www.deezer.com/track/{tid}",
                title=item.get("title") or "",
                artists=(artist,) if artist else (),
                album=album_obj.get("title"),
                duration_ms=int(dur) * 1000 if isinstance(dur, (int, float)) else None,
                artwork=album_obj.get("cover_medium") or album_obj.get("cover") or "",
            )
        )
    total = int(data.get("nb_tracks") or len(raw_tracks))
    owner = (data.get("creator") or {}).get("name")
    return PlaylistData(
        service="deezer",
        id=pid,
        url=data.get("link") or f"https://www.deezer.com/playlist/{pid}",
        title=data.get("title") or "Playlist",
        owner=owner,
        artwork=data.get("picture_medium") or data.get("picture") or "",
        total_tracks=total,
        tracks=tuple(tracks),
    )


async def _fetch_spotify(pid: str, adapter: SpotifyAdapter, limit: int) -> PlaylistData:
    fields = (
        "id,name,external_urls,owner(display_name),images,"
        "tracks(total,items(track(id,name,artists(name),album(name,images),duration_ms)))"
    )
    data = await adapter._get(f"/playlists/{pid}?fields={fields}")
    if not data:
        raise SourceNotFoundError(f"playlist not found: spotify/{pid}")

    tracks_obj = data.get("tracks") or {}
    raw_items = tracks_obj.get("items") or []
    tracks: list[PlaylistTrack] = []
    for entry in raw_items:
        if len(tracks) >= limit:
            break
        t = (entry or {}).get("track")
        if not isinstance(t, dict) or not t.get("id"):
            continue
        artists = tuple(a["name"] for a in t.get("artists") or [] if a.get("name"))
        album_obj = t.get("album") or {}
        images = album_obj.get("images") or []
        artwork = images[0].get("url", "") if images else ""
        tracks.append(
            PlaylistTrack(
                url=f"https://open.spotify.com/track/{t['id']}",
                title=t.get("name") or "",
                artists=artists,
                album=album_obj.get("name"),
                duration_ms=t.get("duration_ms"),
                artwork=artwork,
            )
        )

    pl_images = data.get("images") or []
    pl_artwork = pl_images[0].get("url", "") if pl_images else ""
    owner = (data.get("owner") or {}).get("display_name")
    ext_url = (data.get("external_urls") or {}).get("spotify")
    return PlaylistData(
        service="spotify",
        id=pid,
        url=ext_url or f"https://open.spotify.com/playlist/{pid}",
        title=data.get("name") or "Playlist",
        owner=owner,
        artwork=pl_artwork,
        total_tracks=int(tracks_obj.get("total") or len(raw_items)),
        tracks=tuple(tracks),
    )


async def _fetch_tidal(pid: str, adapter: TidalAdapter, limit: int) -> PlaylistData:
    data = await adapter._get(f"/playlists/{pid}", params={"include": "items"})
    if not data or not data.get("data"):
        raise SourceNotFoundError(f"playlist not found: tidal/{pid}")

    pl = data["data"]
    attrs = pl.get("attributes") or {}
    included = data.get("included") or []
    by_id: dict[str, dict[str, Any]] = {
        str(obj["id"]): obj for obj in included if obj.get("type") == "tracks" and obj.get("id")
    }
    rel_items = ((pl.get("relationships") or {}).get("items") or {}).get("data") or []
    tracks: list[PlaylistTrack] = []
    for ref in rel_items[:limit]:
        tid = str(ref.get("id") or "")
        if not tid:
            continue
        t_obj = by_id.get(tid) or {}
        t_attrs = t_obj.get("attributes") or {}
        tracks.append(
            PlaylistTrack(
                url=f"https://tidal.com/track/{tid}",
                title=t_attrs.get("title") or f"Track {tid}",
                artists=(),
                album=None,
                duration_ms=None,
                artwork="",
            )
        )

    total = int(attrs.get("numberOfItems") or len(rel_items))
    return PlaylistData(
        service="tidal",
        id=pid,
        url=f"https://tidal.com/playlist/{pid}",
        title=attrs.get("name") or "Playlist",
        owner=None,
        artwork="",
        total_tracks=total,
        tracks=tuple(tracks),
    )


async def _fetch_youtube_music(
    pid: str, adapter: YouTubeMusicAdapter, limit: int
) -> PlaylistData:
    data: dict[str, Any] | None = await adapter._call(
        adapter._yt.get_playlist, pid, limit=limit
    )
    if not data:
        raise SourceNotFoundError(f"playlist not found: youtube_music/{pid}")

    raw_tracks = data.get("tracks") or []
    tracks: list[PlaylistTrack] = []
    for item in raw_tracks[:limit]:
        vid = item.get("videoId")
        if not vid:
            continue
        artists = tuple(a["name"] for a in item.get("artists") or [] if a.get("name"))
        album_obj = item.get("album")
        album_name = album_obj.get("name") if isinstance(album_obj, dict) else None
        thumbs = item.get("thumbnails") or []
        artwork = thumbs[-1].get("url", "") if thumbs else ""
        dur_sec = item.get("duration_seconds")
        tracks.append(
            PlaylistTrack(
                url=f"https://music.youtube.com/watch?v={vid}",
                title=item.get("title") or "",
                artists=artists,
                album=album_name,
                duration_ms=int(dur_sec) * 1000 if isinstance(dur_sec, (int, float)) else None,
                artwork=artwork,
            )
        )

    pl_thumbs = data.get("thumbnails") or []
    pl_artwork = pl_thumbs[-1].get("url", "") if pl_thumbs else ""
    author = data.get("author")
    if isinstance(author, dict):
        owner = author.get("name")
    elif isinstance(author, str):
        owner = author
    else:
        owner = None
    total = int(data.get("trackCount") or len(raw_tracks))
    return PlaylistData(
        service="youtube_music",
        id=pid,
        url=f"https://music.youtube.com/playlist?list={pid}",
        title=data.get("title") or "Playlist",
        owner=owner,
        artwork=pl_artwork,
        total_tracks=total,
        tracks=tuple(tracks),
    )


async def fetch_playlist(
    parsed: ParsedPlaylist,
    adapters: dict[str, ServiceAdapter],
    http: httpx.AsyncClient,
    *,
    limit: int = 50,
) -> PlaylistData:
    if parsed.service == "deezer":
        return await _fetch_deezer(parsed.id, http, limit)
    adapter = adapters.get(parsed.service)
    if parsed.service == "spotify":
        if not isinstance(adapter, SpotifyAdapter):
            raise SourceNotFoundError("spotify adapter is not configured")
        return await _fetch_spotify(parsed.id, adapter, limit)
    if parsed.service == "tidal":
        if not isinstance(adapter, TidalAdapter):
            raise SourceNotFoundError("tidal adapter is not configured")
        return await _fetch_tidal(parsed.id, adapter, limit)
    if parsed.service == "youtube_music":
        if not isinstance(adapter, YouTubeMusicAdapter):
            raise SourceNotFoundError("youtube_music adapter is not configured")
        return await _fetch_youtube_music(parsed.id, adapter, limit)
    raise UnsupportedUrlError(f"playlists not supported for service: {parsed.service}")
