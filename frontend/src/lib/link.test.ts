import { describe, expect, it } from 'vitest';
import { isLink } from './link';

describe('isLink', () => {
  it('recognizes streaming URLs, Spotify URIs, ISRCs and UPCs', () => {
    expect(isLink('https://open.spotify.com/track/abc')).toBe(true);
    expect(isLink('spotify:track:abc')).toBe(true);
    expect(isLink('USRC17607839')).toBe(true);
    expect(isLink('us-rc1-76-07839')).toBe(true);
    expect(isLink('isrc:GBAYE0601498')).toBe(true);
    expect(isLink('0060254728859')).toBe(true);
    expect(isLink('upc:190295289263')).toBe(true);
    expect(isLink('daft punk homework')).toBe(false);
  });
});
