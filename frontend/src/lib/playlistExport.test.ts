import { describe, expect, it } from 'vitest';
import { toCsv, toJson, toM3u } from './playlistExport';
import type { PlaylistResponse } from '#lib/api/types.ts';

const sample: PlaylistResponse = {
  playlist: {
    service: 'deezer',
    id: '908622995',
    url: 'https://www.deezer.com/playlist/908622995',
    title: 'Drive, Night',
    owner: 'Paul',
    artwork: '',
    total_tracks: 1,
    limit: 50,
    truncated: false
  },
  tracks: [
    {
      index: 0,
      url: 'https://www.deezer.com/track/101',
      title: 'Nightcall',
      artists: ['Kavinsky'],
      album: 'Outrun',
      duration_ms: 257000,
      artwork: '',
      status: 'ok',
      result: {
        source: {
          service: 'deezer',
          type: 'track',
          id: '101',
          url: 'https://www.deezer.com/track/101',
          title: 'Nightcall',
          artists: ['Kavinsky'],
          artwork: ''
        },
        targets: {
          spotify: { status: 'ok', url: 'https://open.spotify.com/track/sp1' },
          tidal: { status: 'not_found' }
        },
        cache: { hit: false, ttl_seconds: 60 }
      }
    }
  ]
};

describe('playlistExport', () => {
  it('formats M3U targeting the selected service with source fallback', () => {
    const m3u = toM3u(sample, 'spotify');
    expect(m3u).toContain('#EXTM3U');
    expect(m3u).toContain('#PLAYLIST:Drive, Night');
    expect(m3u).toContain('#EXTINF:257,Kavinsky - Nightcall');
    expect(m3u).toContain('https://open.spotify.com/track/sp1');

    const fallback = toM3u(sample, 'tidal');
    expect(fallback).toContain('https://www.deezer.com/track/101');
  });

  it('formats CSV with escaped cells and JSON cleanly', () => {
    const csv = toCsv(sample, ['deezer', 'spotify', 'tidal']);
    expect(csv.split('\n')[0]).toBe(
      'index,title,artists,album,source_url,deezer,spotify,tidal'
    );
    expect(csv).toContain('https://open.spotify.com/track/sp1');
    const parsed = JSON.parse(toJson(sample));
    expect(parsed.playlist.id).toBe('908622995');
  });
});
