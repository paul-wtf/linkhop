from __future__ import annotations

import re
from urllib.parse import urljoin, urlparse

import httpx

from linkhop.url_parser import UnsupportedUrlError

_SPOTIFY_HOPS = frozenset({"spotify.link", "spotify.app.link", "open.spotify.com", "spotify.com"})
_DEEZER_HOPS = frozenset({"link.deezer.com", "dzr.page.link", "www.deezer.com", "deezer.com"})
_APPLE_HOPS = frozenset({"apple.co", "music.apple.com", "geo.music.apple.com", "itunes.apple.com"})
_SOUNDCLOUD_HOPS = frozenset({
    "on.soundcloud.com", "soundcloud.com", "www.soundcloud.com", "m.soundcloud.com",
})
_AGGREGATOR_HOSTS = frozenset({"song.link", "album.link", "artist.link", "odesli.co"})
_ALL_SERVICE_HOPS = (
    _SPOTIFY_HOPS
    | _DEEZER_HOPS
    | _APPLE_HOPS
    | _SOUNDCLOUD_HOPS
    | _AGGREGATOR_HOSTS
    | {
        "tidal.com", "www.tidal.com", "listen.tidal.com",
        "music.youtube.com", "www.youtube.com", "youtube.com", "m.youtube.com", "youtu.be",
        "open.qobuz.com", "play.qobuz.com",
    }
)

# Per-shortener redirect allowlists prevent a short link from steering the backend
# toward unrelated hosts or services.
_ALLOWED_HOPS: dict[str, frozenset[str]] = {
    "spotify.link": _SPOTIFY_HOPS,
    "spotify.app.link": _SPOTIFY_HOPS,
    "link.deezer.com": _DEEZER_HOPS,
    "dzr.page.link": _DEEZER_HOPS,
    "apple.co": _APPLE_HOPS,
    "on.soundcloud.com": _SOUNDCLOUD_HOPS,
    **{host: _ALL_SERVICE_HOPS for host in _AGGREGATOR_HOSTS},
}

_SHORT_HOSTS = frozenset(_ALLOWED_HOPS)
_MAX_HOPS = 5

# Landing pages (spotify.app.link, song.link, odesli.co, dzr.page.link) return
# 200 HTML embedding the canonical streaming URL rather than redirecting.
_SERVICE_IN_PAGE = re.compile(
    r"https://(?:"
    r"open\.spotify\.com/(?:intl-[A-Za-z-]+/)?(?:track|album|artist)/[A-Za-z0-9]+"
    r"|(?:www\.)?deezer\.com/(?:[a-z]{2}/)?(?:track|album|artist)/\d+"
    r"|(?:(?:www|listen)\.)?tidal\.com/(?:browse/)?(?:track|album|artist)/\d+"
    r"|(?:geo\.)?music\.apple\.com/[a-z]{2}/(?:song|album|artist)/[^\s\"'<>]+"
    r"|music\.youtube\.com/watch\?v=[A-Za-z0-9_-]{11}"
    r")"
)


def is_short_link(url: str) -> bool:
    return (urlparse(url).hostname or "").lower() in _SHORT_HOSTS


async def expand(url: str, http: httpx.AsyncClient) -> str:
    current = url
    for _ in range(_MAX_HOPS):
        source_host = (urlparse(current).hostname or "").lower()
        allowed = _ALLOWED_HOPS.get(source_host)
        if allowed is None:
            return current
        try:
            resp = await http.get(current, follow_redirects=False)
        except httpx.HTTPError as e:
            raise UnsupportedUrlError("short link could not be resolved") from e
        if resp.is_redirect:
            target = urlparse(urljoin(current, resp.headers.get("location", "")))
            host = (target.hostname or "").lower()
            if target.scheme != "https" or host not in allowed:
                raise UnsupportedUrlError("short link leads to an unsupported address")
            current = target.geturl()
            continue
        match = _SERVICE_IN_PAGE.search(resp.text) if resp.status_code == 200 else None
        if match is None:
            raise UnsupportedUrlError("short link could not be resolved")
        return match.group(0)
    raise UnsupportedUrlError("short link redirects too often")
