import { describe, expect, it } from 'vitest';
import { formatLinksText, toDeepLink } from './deepLinks';
import type { ConvertResponse } from '#lib/api/types.ts';

describe('toDeepLink', () => {
  it('converts Spotify, Tidal, Apple Music and Deezer web URLs to native URIs', () => {
    expect(toDeepLink('spotify', 'https://open.spotify.com/track/4cOdK2wGLETKBW3PvgPWqT')).toBe(
      'spotify:track:4cOdK2wGLETKBW3PvgPWqT'
    );
    expect(toDeepLink('tidal', 'https://listen.tidal.com/album/12345')).toBe('tidal://album/12345');
    expect(toDeepLink('apple_music', 'https://music.apple.com/de/song/foo/999')).toBe(
      'music://music.apple.com/de/song/foo/999'
    );
    expect(toDeepLink('deezer', 'https://www.deezer.com/track/555')).toBe(
      'deezer://www.deezer.com/track/555'
    );
    expect(toDeepLink('bandcamp', 'https://x.bandcamp.com/track/y')).toBe(
      'https://x.bandcamp.com/track/y'
    );
  });
});

describe('formatLinksText', () => {
  it('formats title, artists and available service links as a bulleted list', () => {
    const res: ConvertResponse = {
      source: {
        service: 'tidal',
        type: 'track',
        id: '1',
        url: 'https://tidal.com/track/1',
        title: 'Nightcall',
        artists: ['Kavinsky'],
        artwork: ''
      },
      targets: {
        spotify: { status: 'ok', url: 'https://open.spotify.com/track/sp1' },
        deezer: { status: 'not_found' }
      },
      cache: { hit: false, ttl_seconds: 60 }
    };
    const out = formatLinksText(res, (id) => ({ tidal: 'Tidal', spotify: 'Spotify' }[id] ?? id));
    expect(out).toBe(
      'Nightcall — Kavinsky\n- Tidal: https://tidal.com/track/1\n- Spotify: https://open.spotify.com/track/sp1'
    );
  });
});
