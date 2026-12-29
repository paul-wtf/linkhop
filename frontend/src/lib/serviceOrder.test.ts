import { describe, expect, it } from 'vitest';
import { byServiceOrder } from './serviceOrder.ts';

describe('byServiceOrder', () => {
  it('puts ids in the order given', () => {
    const ids = ['spotify', 'tidal', 'deezer'];
    expect(ids.sort(byServiceOrder(['deezer', 'spotify', 'tidal']))).toEqual([
      'deezer',
      'spotify',
      'tidal'
    ]);
  });

  it('puts ids without a place last, as they came', () => {
    const ids = ['qobuz', 'tidal', 'bandcamp', 'deezer'];
    expect(ids.sort(byServiceOrder(['deezer', 'apple_music', 'tidal']))).toEqual([
      'deezer',
      'tidal',
      'qobuz',
      'bandcamp'
    ]);
  });

  it('leaves everything as it came without an order', () => {
    expect(['tidal', 'deezer'].sort(byServiceOrder([]))).toEqual(['tidal', 'deezer']);
  });
});
