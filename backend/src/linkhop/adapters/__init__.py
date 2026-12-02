from __future__ import annotations

from linkhop.adapters.apple_music import AppleMusicAdapter
from linkhop.adapters.bandcamp import BandcampAdapter
from linkhop.adapters.base import AdapterCapabilities, ServiceAdapter
from linkhop.adapters.deezer import DeezerAdapter
from linkhop.adapters.qobuz import QobuzAdapter
from linkhop.adapters.soundcloud import SoundCloudAdapter
from linkhop.adapters.spotify import SpotifyAdapter
from linkhop.adapters.tidal import TidalAdapter
from linkhop.adapters.youtube_music import YouTubeMusicAdapter

__all__ = [
    "AdapterCapabilities",
    "AppleMusicAdapter",
    "BandcampAdapter",
    "DeezerAdapter",
    "QobuzAdapter",
    "ServiceAdapter",
    "SoundCloudAdapter",
    "SpotifyAdapter",
    "TidalAdapter",
    "YouTubeMusicAdapter",
]
