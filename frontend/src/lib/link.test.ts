import { describe, expect, it } from 'vitest';
import { extractLinks, isLink, isPlaylistUrl } from './link';

describe('link detection', () => {
  it('recognizes single URLs, spotify URIs, ISRCs and UPCs', () => {
    expect(isLink('https://tidal.com/track/1')).toBe(true);
    expect(isLink('spotify:track:4cOdK2wGLETKBW3PvgPWqT')).toBe(true);
    expect(isLink('USRC17607839')).toBe(true);
    expect(isLink('0602537479870')).toBe(true);
    expect(isLink('Nightcall Kavinsky')).toBe(false);
  });

  it('recognizes public playlist URLs and rejects album playlists', () => {
    expect(isPlaylistUrl('https://open.spotify.com/playlist/37i9dQZF1DXcBWIGoYBM5M')).toBe(true);
    expect(isPlaylistUrl('https://www.deezer.com/de/playlist/908622995')).toBe(true);
    expect(isPlaylistUrl('https://tidal.com/browse/playlist/1234abcd-5678-90ef-1234-567890abcdef')).toBe(true);
    expect(isPlaylistUrl('https://music.youtube.com/playlist?list=PL123456')).toBe(true);
    expect(isPlaylistUrl('https://music.youtube.com/playlist?list=OLAK5uy_album')).toBe(false);
    expect(isPlaylistUrl('https://tidal.com/track/1')).toBe(false);
  });

  it('extracts multiple links from noisy text and deduplicates', () => {
    const raw =
      'Listen to https://tidal.com/track/1, also spotify:track:4cOdK2wGLETKBW3PvgPWqT! ' +
      'Repeat https://tidal.com/track/1 and ISRC USRC17607839.';
    expect(extractLinks(raw)).toEqual([
      'https://tidal.com/track/1',
      'spotify:track:4cOdK2wGLETKBW3PvgPWqT',
      'USRC17607839'
    ]);
  });
});
