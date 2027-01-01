import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { contrastRatio, type Rgb } from '../coverColor.ts';

const css = readFileSync('src/lib/theme/tokens.css', 'utf8').replace(/\/\*[\s\S]*?\*\//g, '');

function block(theme: string): Map<string, string> {
  const body = css.split(`:root[data-theme='${theme}'] {`)[1].split('}')[0];
  return new Map([...body.matchAll(/(--[\w-]+):\s*([^;]+);/g)].map((m) => [m[1], m[2].trim()]));
}

const BLOCKS = { dark: block('dark'), light: block('light') };

function resolve(theme: 'dark' | 'light', value: string): Rgb {
  const hex = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(value);
  if (hex) return { r: parseInt(hex[1], 16), g: parseInt(hex[2], 16), b: parseInt(hex[3], 16) };
  const ref = /^var\((--[\w-]+)(?:,\s*(.+))?\)$/.exec(value);
  const next = ref && (BLOCKS[theme].get(ref[1]) ?? ref[2]);
  if (!next) throw new Error(`cannot resolve ${value} in the ${theme} palette`);
  return resolve(theme, next);
}

function colour(theme: 'dark' | 'light', token: string): Rgb {
  return resolve(theme, `var(${token})`);
}

const PAIRS: Array<[text: string, surfaces: string[]]> = [
  ['--text', ['--sky', '--ridge-1', '--ridge-2', '--ridge-3', '--ground', '--mantle', '--surface0']],
  ['--text-soft', ['--sky', '--ridge-1', '--ridge-2', '--ridge-3', '--mantle']],
  ['--text-muted', ['--ground', '--mantle', '--surface0']],
  ['--placeholder', ['--surface0']],
  ['--warning', ['--ground']],
  ['--error', ['--ridge-1', '--ground']],
  ['--accent-text', ['--sky', '--mantle']],
  ['--accent-contrast', ['--accent-text']]
];

it('has a neutral palette', () => {
  for (const theme of ['dark', 'light'] as const) {
    for (const token of ['--crust', '--mantle', '--base', '--surface0', '--text', '--accent', '--ridge-1', '--ground']) {
      const { r, g, b } = colour(theme, token);
      expect([g, b], `${token} in ${theme}`).toEqual([r, r]);
    }
  }
});

it('tells the browser the color of the bar in each theme', () => {
  const html = readFileSync('src/app.html', 'utf8');
  for (const theme of ['dark', 'light'] as const) {
    expect(html).toContain(
      `<meta name="theme-color" content="${BLOCKS[theme].get('--mantle')}" media="(prefers-color-scheme: ${theme})" />`
    );
  }
});

describe.each(['dark', 'light'] as const)('%s palette', (theme) => {
  it.each(PAIRS)('%s is readable on its surfaces', (text, surfaces) => {
    for (const surface of surfaces) {
      expect(contrastRatio(colour(theme, text), colour(theme, surface)), `${text} on ${surface}`)
        .toBeGreaterThanOrEqual(4.5);
    }
  });
});
