import { describe, expect, it } from 'vitest';
import { accentFor, contrastRatio, dominantHue, hslToRgb } from './coverColor';

function pixels(...colors: [number, number, number, number][]): Uint8ClampedArray {
  return new Uint8ClampedArray(colors.flat());
}

function repeat<T>(item: T, n: number): T[] {
  return Array.from({ length: n }, () => item);
}

describe('dominantHue', () => {
  it('finds the hue of a single colour', () => {
    const hue = dominantHue(pixels(...repeat<[number, number, number, number]>([220, 30, 30, 255], 20)));
    expect(hue?.h).toBeCloseTo(0, 0);
    expect(hue?.s).toBeGreaterThan(0.6);
  });

  it('picks the colour that covers most of the image', () => {
    const hue = dominantHue(pixels(
      ...repeat<[number, number, number, number]>([20, 180, 170, 255], 30),
      ...repeat<[number, number, number, number]>([220, 30, 30, 255], 8)
    ));
    expect(hue?.h).toBeGreaterThan(160);
    expect(hue?.h).toBeLessThan(190);
  });

  it('returns nothing for a cover without colour', () => {
    expect(dominantHue(pixels(
      ...repeat<[number, number, number, number]>([10, 10, 10, 255], 20),
      ...repeat<[number, number, number, number]>([200, 200, 200, 255], 20),
      ...repeat<[number, number, number, number]>([250, 250, 250, 255], 20)
    ))).toBeNull();
  });

  it('ignores transparent pixels', () => {
    expect(dominantHue(pixels(...repeat<[number, number, number, number]>([220, 30, 30, 0], 20)))).toBeNull();
  });
});

describe('accentFor', () => {
  it.each(['dark', 'light'] as const)('is readable as text and under a label in the %s theme', (theme) => {
    const surface = theme === 'dark' ? { r: 0x12, g: 0x12, b: 0x12 } : { r: 0xd6, g: 0xd6, b: 0xd6 };
    const label = theme === 'dark' ? { r: 0x00, g: 0x00, b: 0x00 } : { r: 0xec, g: 0xec, b: 0xec };
    for (let h = 0; h < 360; h += 15) {
      for (const s of [0.3, 0.6, 1]) {
        const rgb = hslToRgb(accentFor({ h, s }, theme));
        expect(contrastRatio(rgb, surface), `text, h ${h}, s ${s}`).toBeGreaterThanOrEqual(4.5);
        expect(contrastRatio(rgb, label), `label, h ${h}, s ${s}`).toBeGreaterThanOrEqual(4.5);
      }
    }
  });

  it('keeps the hue of the cover', () => {
    expect(accentFor({ h: 200, s: 0.5 }, 'dark').h).toBe(200);
  });
});
