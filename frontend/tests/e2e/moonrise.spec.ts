import AxeBuilder from '@axe-core/playwright';
import { expect, test as base, type Locator, type Page } from '@playwright/test';
import type {
  BatchConvertResponse,
  ConvertResponse,
  PlaylistResponse,
  SearchResponse
} from '#lib/api/types.ts';
import { contrastRatio, type Rgb } from '#lib/coverColor.ts';
import type { HistoryEntry } from '#lib/stores/history.ts';
import {
  COVER,
  DESKTOP,
  PHONE,
  SERVICES,
  holdConversion,
  mockApi,
  result,
  seed
} from './fixtures.ts';

const FRAME = 10;
const FOCUS_RING = 4;

const HISTORY: HistoryEntry[] = [
  ['Night Bus 61', 'Pale Arcade'],
  ['Tin Roof', 'Odile Marr'],
  ['Kopfbahnhof', 'Vier Uhr Früh'],
  ['Soft Machinery', 'Halden'],
  ['Leergut', 'Kiosk Nord']
].map(([title, artist], i) => ({
  sourceUrl: `https://www.deezer.com/track/${1000 + i}`,
  title,
  artists: [artist],
  coverUrl: COVER,
  timestamp: Date.UTC(2026, 11, 29) - i
}));

const SEARCH: SearchResponse = {
  results: (['track', 'album', 'artist'] as const).map((type, i) => ({
    type,
    service: 'deezer',
    url: `https://www.deezer.com/${type}/${2000 + i}`,
    title: type === 'artist' ? 'Pale Arcade' : `Nightcall ${i + 1}`,
    artists: ['Pale Arcade'],
    artwork: COVER
  }))
};

const LONG_TITLE = 'The Night Bus That Never Quite Arrives at the Last Stop (Extended Version)';

const BATCH: BatchConvertResponse = {
  items: [
    { url: 'https://open.spotify.com/track/1', status: 'ok', result: result() },
    {
      url: 'https://open.spotify.com/track/2',
      status: 'ok',
      result: result({ title: LONG_TITLE, url: 'https://open.spotify.com/track/2' })
    },
    {
      url: `https://open.spotify.com/track/${'x'.repeat(80)}`,
      status: 'error',
      error: { code: 'not_found', message: 'source not found' }
    }
  ],
  truncated: true
};

const PLAYLIST_URL = 'https://www.deezer.com/playlist/908622995';

const PLAYLIST: PlaylistResponse = {
  playlist: {
    id: '908622995',
    service: 'deezer',
    url: PLAYLIST_URL,
    title: 'Last Buses',
    owner: 'Odile Marr',
    artwork: COVER,
    total_tracks: 40,
    limit: 3,
    truncated: true
  },
  tracks: ['Night Bus 61', LONG_TITLE, 'Tin Roof'].map((title, index) => ({
    // From ten on, because axe does not judge the contrast of a single character.
    index: index + 9,
    title,
    artists: ['Pale Arcade'],
    artwork: '',
    url: `https://www.deezer.com/track/${3000 + index}`,
    ...(index < 2
      ? { status: 'ok', result: result({ title }) }
      : { status: 'error', error: { code: 'not_found', message: 'source not found' } })
  }))
};

const test = base.extend<{ noPageErrors: void }>({
  noPageErrors: [
    async ({ page }, use) => {
      const errors: string[] = [];
      page.on('pageerror', (error) => errors.push(error.message));
      await use();
      expect(errors).toEqual([]);
    },
    { auto: true }
  ]
});

test.use({ reducedMotion: 'reduce', serviceWorkers: 'block' });

async function settle(page: Page) {
  await page.evaluate(async () => {
    await document.fonts.ready;
    const finite = document
      .getAnimations()
      .filter(({ effect }) => effect?.getComputedTiming().iterations !== Infinity);
    await Promise.allSettled(finite.map((animation) => animation.finished));
  });
}

async function openResult(page: Page, response: ConvertResponse = result()) {
  await mockApi(page, { convert: response });
  await page.goto(`/?url=${encodeURIComponent(response.source.url)}`);
  await expect(page.getByRole('heading', { name: response.source.title })).toBeVisible();
  // The share button only appears once the stream is complete.
  await expect(page.getByRole('button', { name: 'Teilen' })).toBeVisible();
  await expect(page.locator('[data-service-id="spotify"]')).toContainText('Spotify');
  if (response.source.artwork) {
    await expect(page.locator('html')).toHaveAttribute('style', /--tint/);
  }
  await settle(page);
}

async function openStart(page: Page) {
  await mockApi(page);
  await page.goto('/');
  await expect(page.getByRole('heading', { name: /Schick Musik/ })).toBeVisible();
  await expect(page.getByRole('img', { name: /Funktioniert mit/ })).toBeVisible();
  await settle(page);
}

const input = (page: Page) => page.getByRole('textbox', { name: /streaming-link/i });

async function convertFromInput(page: Page) {
  const { source } = result();
  await input(page).fill(source.url);
  await input(page).press('Enter');
  await expect(page.getByRole('heading', { name: source.title })).toBeVisible();
  await expect(page.locator('html')).toHaveAttribute('style', /--tint/);
}

async function expectStart(page: Page) {
  await expect(page).toHaveURL('/');
  await expect(page.getByRole('heading', { name: /Schick Musik/ })).toBeVisible();
  await expect(page.locator('.hero')).toHaveCount(0);
  await expect(page.locator('html')).not.toHaveAttribute('style', /--tint/);
  await expect(input(page)).toBeEnabled();
  await expect(input(page)).toHaveValue('');
}

async function box(locator: Locator) {
  const found = await locator.boundingBox();
  if (!found) throw new Error(`not rendered: ${locator}`);
  return { ...found, right: found.x + found.width, bottom: found.y + found.height };
}

const textRight = (locator: Locator) =>
  locator.evaluate((el) => {
    const range = document.createRange();
    range.selectNodeContents(el);
    return range.getBoundingClientRect().right;
  });

const pageSize = (page: Page) =>
  page.evaluate(() => ({
    width: document.documentElement.scrollWidth,
    height: document.documentElement.scrollHeight
  }));

const covers = (page: Page) => page.locator('.recent button');

const RING = ['solid', '2px', '2px'];

const ring = (el: Locator) =>
  el.evaluate((node) => {
    const { outlineStyle, outlineWidth, outlineOffset } = getComputedStyle(node);
    return [outlineStyle, outlineWidth, outlineOffset];
  });

const background = (el: Locator) => el.evaluate((node) => getComputedStyle(node).backgroundColor);

const shadow = async (page: Page, token: string, width: number) =>
  `${await tokenColor(page, token)} 0px 0px 0px ${width}px`;

async function expectDimmedWhilePressed(button: Locator) {
  const { mouse } = button.page();
  await expect(button).toHaveCSS('opacity', '1');
  await button.hover();
  await mouse.down();
  await expect(button).toHaveCSS('opacity', '0.8');
  // Released elsewhere, so that no click follows.
  await mouse.move(0, 0);
  await mouse.up();
  await expect(button).toHaveCSS('opacity', '1');
}

async function expectUnderlineOnHover(target: Locator) {
  await expect(target).toHaveCSS('text-decoration-line', 'none');
  await target.hover();
  await expect(target).toHaveCSS('text-decoration-line', 'underline');
  await expect(target).toHaveCSS('text-underline-offset', '3px');
}

// The contrast of a see-through hover surface against what lies under it.
async function surfaceContrast(el: Locator, under: Locator) {
  const css = await background(el);
  expect(css).toMatch(/^color\(srgb .* \/ /);
  const [r, g, b, alpha] = css.match(/[\d.]+/g)!.map(Number);
  const base = rgb(await background(under));
  const over = (channel: number, below: number) => channel * 255 * alpha + below * (1 - alpha);
  return contrastRatio({ r: over(r, base.r), g: over(g, base.g), b: over(b, base.b) }, base);
}

const tokenColor = (page: Page, token: string) =>
  page.evaluate((name) => {
    const probe = document.body.appendChild(document.createElement('i'));
    probe.style.color = `var(${name})`;
    const { color } = getComputedStyle(probe);
    probe.remove();
    return color;
  }, token);

async function expectRingOnHover(target: Locator, hovered = target) {
  expect(await ring(target)).not.toEqual(RING);
  await hovered.hover();
  await expect.poll(() => ring(target)).toEqual(RING);
  await expect(target).toHaveCSS('outline-color', await tokenColor(target.page(), '--accent-text'));
}

async function expectNoRingAfterTap(target: Locator, tapped = target) {
  // A touch screen keeps :hover after a tap. The click is swallowed so the button stays.
  await tapped.evaluate((el) =>
    el.addEventListener('click', (event) => {
      event.preventDefault();
      event.stopPropagation();
      (el as HTMLElement).dataset.tapped = 'yes';
    })
  );
  await tapped.tap();
  await expect(tapped).toHaveAttribute('data-tapped', 'yes');
  expect(await tapped.evaluate((el) => el.matches(':hover'))).toBe(true);
  expect.soft((await ring(target))[0], `${target}`).toBe('none');
}

async function expectNoCard(locator: Locator) {
  await expect(locator).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
  await expect(locator).toHaveCSS('box-shadow', 'none');
  await expect(locator).toHaveCSS('padding', '0px');
}

async function expectTargets(root: Locator, count: number) {
  const controls = await root.locator('a, button, select').evaluateAll((found) =>
    found.map((control) => {
      const { width, height } = control.getBoundingClientRect();
      return { name: control.textContent?.trim(), width, height };
    })
  );
  expect(controls).toHaveLength(count);
  expect(controls.filter(({ width, height }) => width < 44 || height < 44)).toEqual([]);
}

// axe only judges the state it finds, so each button is hovered and measured.
async function expectReadableOnHover(buttons: Locator, count: number) {
  await expect(buttons).toHaveCount(count);
  for (const button of await buttons.all()) {
    await button.hover();
    await settle(button.page());
    const [text, surface] = await button.evaluate((el) => {
      const { color, backgroundColor } = getComputedStyle(el);
      return [color, backgroundColor];
    });
    expect(contrastRatio(rgb(text), rgb(surface)), `${text} on ${surface}`).toBeGreaterThanOrEqual(
      4.5
    );
  }
}

async function expectSameSurfaceOnHover(buttons: Locator) {
  for (const button of await buttons.all()) {
    const surface = await button.evaluate((el) => getComputedStyle(el).backgroundColor);
    await button.hover();
    await settle(button.page());
    await expect(button).toHaveCSS('background-color', surface);
    await expect(button).toHaveCSS('text-decoration-line', 'underline');
  }
}

function rgb(css: string): Rgb {
  // A see-through colour would be measured as if it were solid.
  expect(css).toMatch(/^rgb\(/);
  const [r, g, b] = css.match(/\d+/g)!.map(Number);
  return { r, g, b };
}

async function checkAndCapture(page: Page, name: string) {
  const { violations } = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa']).analyze();
  const blocking = violations.filter(({ impact }) => impact === 'critical' || impact === 'serious');
  expect(blocking, JSON.stringify(blocking, null, 2)).toHaveLength(0);
  await page.screenshot({ path: `test-results/moonrise/${name}.png`, fullPage: true });
}

for (const theme of ['dark', 'light'] as const) {
  test.describe(`${theme} theme on a phone`, () => {
    test.use({ viewport: PHONE });

    test('result fits a phone screen', async ({ page }) => {
      await seed(page, { theme, preferred: 'tidal' });
      await openResult(page);

      const share = await box(page.getByRole('button', { name: 'Teilen' }));
      expect(share.bottom).toBeLessThanOrEqual(PHONE.height);
      expect((await pageSize(page)).width).toBeLessThanOrEqual(PHONE.width);

      const ids = await page
        .locator('[data-service-id]')
        .evaluateAll((rows) => rows.map((row) => row.getAttribute('data-service-id')));
      expect(ids).toEqual(['spotify', 'deezer', 'apple_music', 'youtube_music', 'soundcloud']);

      const targets = await page
        .locator('[data-service-id] a.link, [data-service-id] button')
        .evaluateAll((controls) =>
          controls.map((control) => ({
            name: control.getAttribute('aria-label') ?? control.textContent,
            height: control.getBoundingClientRect().height
          }))
        );
      expect(targets).toHaveLength(11);
      expect(targets.filter(({ height }) => height < 44)).toEqual([]);

      await expect(page.getByText('Nicht bei Qobuz · Bandcamp fehlgeschlagen')).toBeVisible();
      await checkAndCapture(page, `phone-result-${theme}`);
    });

    test('the finished short link stays readable', async ({ page }) => {
      await seed(page, { theme, preferred: 'tidal' });
      // Chromium on Linux has no share sheet, and without one there is no send button.
      await page.addInitScript(() => {
        navigator.share = async () => {};
      });
      await openResult(page);
      await page.getByRole('button', { name: 'Teilen' }).click();
      await expect(page.getByText('https://linkhop.example/c/abc123')).toBeVisible();
      await settle(page);

      const share = page.locator('.share');
      const buttons = share.getByRole('button');
      await expectTargets(share, 3);
      await checkAndCapture(page, `phone-share-${theme}`);
      await expectReadableOnHover(buttons, 3);
      await expectSameSurfaceOnHover(buttons);

      const qr = page.getByRole('button', { name: 'QR-Code' });
      await expect(qr).not.toHaveCSS('box-shadow', /inset/);
      await qr.click();
      await expect(qr).toHaveAttribute('aria-pressed', 'true');
      await expect(page.getByRole('img', { name: /QR-Code für/ })).toBeVisible();
      await page.getByRole('heading', { level: 1 }).hover();
      await settle(page);
      await expect(qr).toHaveCSS('box-shadow', /inset/);
      expect((await pageSize(page)).width).toBeLessThanOrEqual(PHONE.width);
      await checkAndCapture(page, `phone-share-qr-${theme}`);
      await expectReadableOnHover(buttons, 3);
    });

    test('grey controls on the ridges have an edge', async ({ page }) => {
      await seed(page, { theme, preferred: 'tidal' });
      await openResult(page);
      const edge = await shadow(page, '--surface1', 1);

      const bar = page.locator('.input-wrap .bar');
      await expect.soft(bar).toHaveCSS('box-shadow', edge);
      await input(page).focus();
      await expect(bar).toHaveCSS('box-shadow', await shadow(page, '--accent-text', 2));
      await input(page).blur();

      const share = page.getByRole('button', { name: 'Teilen' });
      await expect.soft(share).toHaveCSS('box-shadow', edge);
      await share.click();

      const qr = page.getByRole('button', { name: 'QR-Code' });
      const copy = page.getByRole('button', { name: 'Kurzlink kopieren' });
      for (const control of [page.locator('.short'), copy, qr]) {
        await expect.soft(control).toHaveCSS('box-shadow', edge);
      }
      await qr.click();
      await expect(qr).toHaveCSS(
        'box-shadow',
        `${await shadow(page, '--accent-text', 2)} inset`
      );
    });

    test('a filled share button needs no edge', async ({ page }) => {
      await seed(page, { theme });
      await openResult(page);

      await expect(page.getByRole('button', { name: 'Teilen' })).toHaveCSS('box-shadow', 'none');
    });

    test('the skeleton starts lighter than the back ridge', async ({ page }) => {
      await seed(page, { theme });
      await mockApi(page);
      await holdConversion(page);
      await page.goto(`/?url=${encodeURIComponent(result().source.url)}`);
      const parts = page.locator('.hero .shimmer');
      await expect(parts).toHaveCount(4);

      const from = `linear-gradient(100deg, ${await tokenColor(page, '--surface1')} 0%`;
      for (const part of await parts.all()) {
        const image = await part.evaluate((el) => getComputedStyle(el).backgroundImage);
        expect(image.slice(0, from.length)).toBe(from);
      }
    });

    test('a pressed filled or grey button dims', async ({ page }) => {
      await seed(page, { theme, preferred: 'tidal' });
      await openResult(page);
      // The go button is disabled while the field is empty.
      await input(page).fill(result().source.url);

      await expectDimmedWhilePressed(page.locator('.go'));
      await expectDimmedWhilePressed(page.getByRole('button', { name: 'Teilen' }));
    });

    test('a hovered copy button stands out from the ground', async ({ page }) => {
      await seed(page, { theme });
      await openResult(page);
      const copy = page.getByRole('button', { name: 'Spotify-Link kopieren' });

      await copy.hover();
      await settle(page);
      expect(await surfaceContrast(copy, page.locator('.ground'))).toBeGreaterThanOrEqual(1.25);
    });

    test('hovered service chips are underlined', async ({ page }) => {
      await seed(page, { theme });
      await mockApi(page, { batch: BATCH });
      await page.goto(`/?url=${encodeURIComponent(BATCH.items.map(({ url }) => url).join(' '))}`);
      await expect(page.locator('.batch').getByRole('link', { name: 'Tidal' })).toHaveCount(2);

      await expectUnderlineOnHover(page.locator('.batch .chip.is-source').first());
      await expectUnderlineOnHover(page.locator('.batch .chip:not(.is-source)').first());
    });

    test('hovered "clear history" is underlined', async ({ page }) => {
      await seed(page, { theme, history: HISTORY });
      await openStart(page);
      await input(page).focus();

      await expectUnderlineOnHover(page.getByRole('button', { name: 'Verlauf leeren' }));
    });

    test('start fits a phone screen', async ({ page }) => {
      await seed(page, { theme, preferred: 'tidal', history: HISTORY });
      await openStart(page);

      await expect(page.getByRole('heading', { level: 1 })).toBeInViewport({ ratio: 1 });
      await expect(page.getByRole('textbox', { name: /streaming-link/i })).toBeInViewport({
        ratio: 1
      });
      await expect(covers(page)).toHaveCount(5);
      for (const i of [0, 1, 2]) await expect(covers(page).nth(i)).toBeInViewport({ ratio: 1 });
      await expect(covers(page).nth(3)).toBeInViewport();
      await expect(covers(page).nth(3)).not.toBeInViewport({ ratio: 1 });
      await expect(covers(page).nth(4)).not.toBeInViewport();
      expect((await pageSize(page)).width).toBeLessThanOrEqual(PHONE.width);

      await checkAndCapture(page, `phone-start-${theme}`);
    });

    test('search results sit on the ground', async ({ page }) => {
      await seed(page, { theme });
      await mockApi(page, { search: SEARCH });
      await page.goto('/?q=nightcall');
      const items = page.locator('.results button');
      await expect(items).toHaveCount(3);
      await settle(page);

      await expectNoCard(page.locator('section.results'));
      await expectTargets(page.locator('.results'), 3);
      const column = await box(page.locator('.input-wrap'));
      expect((await box(page.locator('.results .thumb').first())).x).toBeCloseTo(column.x, 1);
      await checkAndCapture(page, `phone-search-${theme}`);

      await items.first().hover();
      await settle(page);
      await checkAndCapture(page, `phone-search-hover-${theme}`);
    });

    test('an error sits on the ground', async ({ page }) => {
      await seed(page, { theme });
      await mockApi(page, { convertError: { status: 400, message: 'mocked convert_failed' } });
      await page.goto('/?url=https://not-a-music-service.example/xyz');
      const alert = page.getByRole('alert');
      await expect(alert).toBeVisible();
      await settle(page);

      await expect(page.locator('.ground').getByRole('alert')).toHaveCount(1);
      await expectNoCard(alert);
      await expectTargets(alert, 1);
      await checkAndCapture(page, `phone-error-${theme}`);
      await expectSameSurfaceOnHover(alert.getByRole('button'));
      await expectReadableOnHover(alert.getByRole('button'), 1);
    });

    test('setup blocks sit on the ground', async ({ page }) => {
      await seed(page, { theme });
      await mockApi(page);
      await page.goto('/setup');
      await expect(page.locator('.sky').getByRole('heading', { level: 1 })).toBeVisible();
      await settle(page);

      const blocks = await page.locator('.block').all();
      expect(blocks.length).toBeGreaterThan(0);
      for (const block of blocks) await expectNoCard(block);
      const ground = await background(page.locator('.ground'));
      for (const pre of await page.locator('pre').all()) {
        expect(await background(pre)).not.toBe(ground);
      }
      await expectTargets(page.locator('.scene'), 5);
      await checkAndCapture(page, `phone-setup-${theme}`);
      await expectSameSurfaceOnHover(page.locator('.block button'));
      await expectReadableOnHover(page.locator('.block button'), 3);
    });

    test('batch results sit on the ground', async ({ page }) => {
      await seed(page, { theme });
      await mockApi(page, { batch: BATCH });
      await page.goto(`/?url=${encodeURIComponent(BATCH.items.map(({ url }) => url).join(' '))}`);
      // Chip names arrive with /services, which can answer after the batch.
      await expect(page.locator('.batch').getByRole('link', { name: 'Tidal' })).toHaveCount(2);
      await settle(page);

      await expectNoCard(page.locator('section.batch'));
      await expectTargets(page.locator('.batch'), 12);
      expect((await pageSize(page)).width).toBeLessThanOrEqual(PHONE.width);
      await checkAndCapture(page, `phone-batch-${theme}`);
      await expectReadableOnHover(page.locator('.batch a'), 12);
    });

    test('a playlist sits on the ground', async ({ page }) => {
      await seed(page, { theme });
      await mockApi(page, { playlist: PLAYLIST });
      await page.goto(`/?url=${encodeURIComponent(PLAYLIST_URL)}`);
      await expect(page.locator('.playlist').getByRole('link', { name: 'Tidal' })).toHaveCount(2);
      await settle(page);

      for (const part of ['section.playlist', '.pl-head', '.export-bar']) {
        await expectNoCard(page.locator(part));
      }
      // The title, the export select with its three buttons and twelve chips.
      await expectTargets(page.locator('.playlist'), 17);
      expect((await pageSize(page)).width).toBeLessThanOrEqual(PHONE.width);
      await checkAndCapture(page, `phone-playlist-${theme}`);
      await expectSameSurfaceOnHover(page.locator('.export-bar button'));
      await expectReadableOnHover(page.locator('.export-bar button'), 3);
      await expectReadableOnHover(page.locator('.tracks a'), 12);
    });

    test('the auto-open countdown can be cancelled with a thumb', async ({ page }) => {
      await seed(page, { theme, preferred: 'tidal' });
      await page.addInitScript(() => localStorage.setItem('linkhop:auto-open', '1'));
      await mockApi(page);
      // 204 keeps the page where it is when the countdown runs out.
      await page.route('https://tidal.com/**', (route) => route.fulfill({ status: 204 }));
      await page.goto('/c/abc123');
      const countdown = page.locator('.auto-open');
      await expect(countdown).toBeVisible();
      await expect(page.locator('html')).toHaveAttribute('style', /--tint/);
      await settle(page);

      await expectTargets(countdown, 1);
      await checkAndCapture(page, `phone-shared-${theme}`);
      await expectReadableOnHover(countdown.getByRole('button'), 1);
    });
  });

  test.describe(`${theme} theme on a desktop`, () => {
    test.use({ viewport: DESKTOP });

    test('result fits a desktop screen', async ({ page }) => {
      await seed(page, { theme, preferred: 'tidal' });
      await openResult(page);

      expect((await pageSize(page)).height).toBeLessThanOrEqual(DESKTOP.height);
      const cover = await box(page.locator('.cover'));
      const heading = await box(page.getByRole('heading', { level: 1 }));
      expect(cover.right).toBeLessThan(heading.x);
      const rows = page.locator('[data-service-id]');
      expect((await box(rows.first())).x).not.toBe((await box(rows.last())).x);

      await checkAndCapture(page, `desktop-result-${theme}`);
    });

    test('start fits a desktop screen', async ({ page }) => {
      await seed(page, { theme, preferred: 'tidal', history: HISTORY });
      await openStart(page);

      await expect(covers(page)).toHaveCount(5);
      const tops = await covers(page).evaluateAll((buttons) =>
        buttons.map((button) => button.getBoundingClientRect().y)
      );
      expect(new Set(tops).size).toBe(1);
      expect((await pageSize(page)).height).toBeLessThanOrEqual(DESKTOP.height);

      await checkAndCapture(page, `desktop-start-${theme}`);
    });

    for (const withCover of [true, false]) {
      test(`hover shows on buttons and links, ${withCover ? 'with' : 'without'} a cover`, async ({
        page
      }) => {
        await seed(page, { theme, preferred: 'tidal' });
        await openResult(page, withCover ? result() : result({ artwork: '' }));
        // The go button is disabled while the field is empty.
        await input(page).fill(result().source.url);

        await expectRingOnHover(page.locator('.go'));
        await expectRingOnHover(page.locator('.open'));
        await expectRingOnHover(page.getByRole('button', { name: 'Teilen' }));
        await expectRingOnHover(page.locator('.badge'), page.locator('button.cover'));
        await expect(page.locator('.badge')).toHaveCSS(
          'box-shadow',
          `${await tokenColor(page, '--bg')} 0px 0px 0px 2px`
        );

        const link = page.locator('[data-service-id="spotify"] .link');
        const name = link.locator('.service-name');
        await expect(name).toHaveCSS('text-decoration-line', 'none');
        await link.hover();
        await expect(name).toHaveCSS('text-decoration-line', 'underline');

        const copyAll = page.locator('.copy-all');
        await copyAll.hover();
        await expect(copyAll).toHaveCSS('text-decoration-thickness', '2px');
      });
    }

    test('the other matches stand out from the ground', async ({ page }) => {
      await seed(page, { theme, preferred: 'tidal' });
      await openResult(page);
      await page.locator('[data-service-id="soundcloud"] .more').click();
      const menu = page.locator('.alt-menu');
      await settle(page);

      const surface = await background(menu);
      expect(surface).not.toBe(await background(page.locator('.ground')));
      expect(await background(menu.locator('button.selected'))).not.toBe(surface);
      const other = menu.locator('button:not(.selected)').first();
      await other.hover();
      await expect(other).not.toHaveCSS('background-color', surface);
      await expect(other).not.toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
    });

    test('a hovered recent cover gets a ring that is not cut off', async ({ page }) => {
      await seed(page, { theme, history: HISTORY });
      await openStart(page);
      const thumb = covers(page).first().locator('.thumb');

      for (const viewport of [DESKTOP, PHONE]) {
        await page.setViewportSize(viewport);
        await page.mouse.move(0, 0);
        await expect.poll(() => ring(thumb)).not.toEqual(RING);
        await expectRingOnHover(thumb, covers(page).first());

        const row = await box(page.locator('.recent'));
        const cover = await box(thumb);
        expect(cover.x - FOCUS_RING).toBeGreaterThanOrEqual(row.x);
        expect(cover.y - FOCUS_RING).toBeGreaterThanOrEqual(row.y);
      }
    });
  });
}

test.describe('phone details', () => {
  test.use({ viewport: PHONE });

  test('a long title wraps', async ({ page }) => {
    await seed(page, { theme: 'dark', preferred: 'tidal' });
    await openResult(page, result({ title: 'N'.repeat(80) }));

    expect((await pageSize(page)).width).toBeLessThanOrEqual(PHONE.width);
    // The hero clips its overflow, so the page width alone would miss a title that runs off.
    expect(await textRight(page.getByRole('heading', { level: 1 }))).toBeLessThanOrEqual(
      PHONE.width - FRAME
    );
  });

  test('a long host name in an error wraps', async ({ page }) => {
    const host = `${'n'.repeat(63)}.example`;
    await seed(page, { theme: 'dark' });
    await mockApi(page, { convertError: { status: 400, message: `unsupported host: ${host}` } });
    await page.goto(`/?url=https://${host}/xyz`);

    const detail = page.getByText(`unsupported host: ${host}`);
    await expect(detail).toBeVisible();
    expect(await textRight(detail)).toBeLessThanOrEqual(PHONE.width - FRAME);
  });

  test('nothing matched', async ({ page }) => {
    const others = SERVICES.services.filter(({ id }) => id !== 'spotify');
    await seed(page, { theme: 'dark', preferred: 'tidal' });
    await openResult(
      page,
      result({}, Object.fromEntries(others.map(({ id }) => [id, { status: 'not_found' }])))
    );

    await expect(page.locator('[data-service-id]')).toHaveCount(1);
    const line = page.getByText(/^Nicht bei /);
    await expect(line).toBeVisible();
    const names = (await line.innerText()).replace('Nicht bei ', '').split(', ');
    expect(names.sort()).toEqual(others.map(({ name }) => name).sort());
    expect((await pageSize(page)).width).toBeLessThanOrEqual(PHONE.width);
  });

  test('the record stays behind the cover and the ridges', async ({ page }) => {
    await seed(page, { theme: 'dark', preferred: 'tidal' });
    await openResult(page);

    const { zIndex, ancestors } = await page.locator('.record').evaluate((record) => {
      const ancestors = [];
      for (let el = record.parentElement!; !el.matches('.scene'); el = el.parentElement!) {
        const style = getComputedStyle(el);
        ancestors.push({
          name: el.className,
          transform: style.transform,
          filter: style.filter,
          opacity: style.opacity,
          zIndex: style.zIndex,
          isolation: style.isolation,
          viewTransitionName: style.viewTransitionName,
          animationName: style.animationName
        });
      }
      return { zIndex: getComputedStyle(record).zIndex, ancestors };
    });
    expect(zIndex).toBe('-2');
    expect(ancestors.length).toBeGreaterThan(0);
    for (const { name, ...style } of ancestors) {
      expect(style, name).toEqual({
        transform: 'none',
        filter: 'none',
        opacity: '1',
        zIndex: 'auto',
        isolation: 'auto',
        viewTransitionName: 'none',
        animationName: 'none'
      });
    }
  });

  test('reduced motion shows every row at once', async ({ page }) => {
    await seed(page, { theme: 'dark', preferred: 'tidal' });
    await openResult(page);

    const delays = await page
      .locator('[data-service-id]')
      .evaluateAll((rows) => rows.map((row) => getComputedStyle(row).animationDelay));
    expect(delays).toEqual(['0s', '0s', '0s', '0s', '0s']);
  });

  test.describe('the way back to the start page', () => {
    const logo = (page: Page) => page.getByRole('link', { name: 'linkhop' });

    function countConversions(page: Page) {
      const urls: string[] = [];
      page.on('request', (request) => {
        if (request.url().includes('/api/v1/convert/stream')) urls.push(request.url());
      });
      return urls;
    }

    test('the logo leaves a result that was typed in', async ({ page }) => {
      const conversions = countConversions(page);
      await seed(page, { theme: 'dark' });
      await openStart(page);
      await convertFromInput(page);
      await expect(page).toHaveURL('/');
      expect(conversions).toHaveLength(1);

      await logo(page).click();
      await expectStart(page);
    });

    test('the logo leaves a result from the address, and history follows', async ({ page }) => {
      const conversions = countConversions(page);
      await seed(page, { theme: 'dark' });
      await openResult(page);
      expect(conversions).toHaveLength(1);

      await logo(page).click();
      await expectStart(page);

      await page.goBack();
      await expect(page.getByRole('heading', { name: 'Night Bus 61' })).toBeVisible();
      await expect(input(page)).toHaveValue(result().source.url);
      expect(conversions).toHaveLength(2);

      await page.goForward();
      await expectStart(page);
      expect(conversions).toHaveLength(2);
    });

    test('browser back leaves the album of a typed link', async ({ page }) => {
      await seed(page, { theme: 'dark' });
      await openStart(page);
      await convertFromInput(page);
      await page.getByRole('link', { name: 'Last Stop First' }).click();
      await expect(input(page)).toHaveValue(result().source.album_url!);
      await expect(page.getByRole('heading', { name: 'Night Bus 61' })).toBeVisible();

      await page.goBack();
      await expectStart(page);
    });

    test('the logo stops a conversion that is still running', async ({ page }) => {
      await seed(page, { theme: 'dark' });
      await mockApi(page);
      const conversion = await holdConversion(page);
      await page.goto(`/?url=${encodeURIComponent(result().source.url)}`);
      await conversion.send('source');
      await expect(page.locator('[data-service-id="tidal"]')).toHaveAttribute('aria-busy', 'true');
      await expect(input(page)).toBeDisabled();

      await logo(page).click();
      await expectStart(page);
      expect(await conversion.aborted()).toBe(true);
    });
  });

  test.describe('on a touch screen', () => {
    test.use({ hasTouch: true, isMobile: true });

    test('a tapped button keeps no ring, keyboard focus still draws one', async ({ page }) => {
      await seed(page, { theme: 'dark', preferred: 'tidal' });
      await openResult(page);
      await input(page).fill(result().source.url);

      const share = page.getByRole('button', { name: 'Teilen' });
      await expectNoRingAfterTap(page.locator('.go'));
      await expectNoRingAfterTap(page.locator('.open'), page.locator('.open a'));
      await expectNoRingAfterTap(share);
      await expectNoRingAfterTap(page.locator('.badge'), page.locator('button.cover'));
      await expect(page.locator('.badge')).toHaveCSS('box-shadow', 'none');

      await page.locator('.open button').focus();
      await page.keyboard.press('Tab');
      await expect(share).toBeFocused();
      expect(await ring(share)).toEqual(RING);
    });

    test('a tapped recent cover keeps no ring', async ({ page }) => {
      await seed(page, { theme: 'dark', history: HISTORY });
      await openStart(page);
      await expectNoRingAfterTap(covers(page).first().locator('.thumb'), covers(page).first());
    });
  });

  test('the service list stays where it is while services answer', async ({ page }) => {
    await seed(page, { theme: 'dark' });
    await mockApi(page);
    const conversion = await holdConversion(page);
    await page.goto(`/?url=${encodeURIComponent(result().source.url)}`);
    await expect(page.locator('.ground .shimmer')).toHaveCount(4);
    const horizon = async () => (await box(page.locator('.ground'))).y;
    const whileLoading = await horizon();

    const rows = page.locator('[data-service-id]');
    const firstRow = async () => {
      await settle(page);
      return (await box(rows.first())).y;
    };
    await conversion.send('source');
    await expect(rows.first()).toContainText('Spotify');
    const atFirst = await firstRow();

    await conversion.send('targets');
    await expect(page.getByText('Nicht bei Qobuz · Bandcamp fehlgeschlagen')).toBeVisible();
    expect(Math.abs((await firstRow()) - atFirst)).toBeLessThanOrEqual(2);

    await conversion.send('done');
    await expect(page.getByRole('button', { name: 'Teilen' })).toBeVisible();
    expect(Math.abs((await firstRow()) - atFirst)).toBeLessThanOrEqual(2);
    expect(Math.abs((await horizon()) - whileLoading)).toBeLessThanOrEqual(2);
  });

  test('Share fits beside the open bar on a 320 px phone', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 700 });
    await seed(page, { theme: 'dark', preferred: 'tidal' });
    await mockApi(page);
    const conversion = await holdConversion(page);
    await page.goto(`/?url=${encodeURIComponent(result().source.url)}`);
    await conversion.send('source');
    await conversion.send('targets');
    await expect(page.getByRole('link', { name: 'In Tidal öffnen' })).toBeVisible();
    const firstRow = async () => {
      await settle(page);
      return (await box(page.locator('[data-service-id]').first())).y;
    };
    const before = await firstRow();

    await conversion.send('done');
    await expect(page.getByRole('button', { name: 'Teilen' })).toBeVisible();
    expect(Math.abs((await firstRow()) - before)).toBeLessThanOrEqual(2);
  });

  test('only an inexact match warns about its other matches', async ({ page }) => {
    const { targets } = result();
    const alternatives = targets.soundcloud.alternatives;
    await seed(page, { theme: 'light' });
    await openResult(page, result({}, { ...targets, deezer: { ...targets.deezer, alternatives } }));

    const colour = (locator: Locator) => locator.evaluate((el) => getComputedStyle(el).color);
    const more = (id: string) =>
      page.locator(`[data-service-id="${id}"]`).getByRole('button', { name: '3 weitere' });
    const muted = await colour(page.getByText(/^Nicht bei /));
    const warning = await colour(page.getByText(/^Night Bus 61 \(Live\)/));
    expect(muted).not.toBe(warning);
    expect(await colour(more('deezer'))).toBe(muted);
    expect(await colour(more('soundcloud'))).toBe(warning);
  });

  test('the keyboard goes from the toggle through the other matches to the copy button', async ({
    page
  }) => {
    await seed(page, { theme: 'dark' });
    await openResult(page);
    const row = page.locator('[data-service-id="soundcloud"]');
    const toggle = row.getByRole('button', { name: '3 weitere' });
    const copy = row.getByRole('button', { name: 'SoundCloud-Link kopieren' });
    const entries = row.getByRole('menuitemradio');
    const before = await box(copy);

    await toggle.focus();
    await page.keyboard.press('Enter');
    await expect(entries).toHaveCount(4);
    expect(await box(copy)).toEqual(before);
    expect((await box(row.getByRole('menu'))).y).toBeGreaterThanOrEqual(before.bottom);

    for (const entry of await entries.all()) {
      await page.keyboard.press('Tab');
      await expect(entry).toBeFocused();
    }
    await page.keyboard.press('Tab');
    await expect(copy).toBeFocused();

    await page.keyboard.press('Shift+Tab');
    await page.keyboard.press('Escape');
    await expect(entries).toHaveCount(0);
    await expect(toggle).toBeFocused();
  });

  test('a shared link keeps no room for a share button', async ({ page }) => {
    await seed(page, { theme: 'dark' });
    await mockApi(page);
    await page.goto('/c/abc123');
    await expect(page.getByRole('heading', { name: 'Night Bus 61' })).toBeVisible();

    await expect(page.locator('.hero .actions')).toHaveCSS('height', '0px');
  });

  test('a recent cover picked on a scrolled page shows its result from the top', async ({ page }) => {
    // Low enough for the start page to scroll.
    await page.setViewportSize({ width: PHONE.width, height: 500 });
    await seed(page, { theme: 'dark', history: HISTORY });
    await openStart(page);
    await page.evaluate(() => scrollTo(0, document.documentElement.scrollHeight));
    const scrolled = () => page.evaluate(() => scrollY);
    await expect.poll(scrolled).toBeGreaterThan(100);

    await covers(page).first().click();
    await expect(page.getByRole('button', { name: 'Teilen' })).toBeAttached();
    expect(await scrolled()).toBe(0);
  });

  test('keyboard focus brings a cut-off cover fully into view', async ({ page }) => {
    await seed(page, { theme: 'dark', history: HISTORY });
    await openStart(page);

    const cutOff = covers(page).nth(3);
    await expect(cutOff).not.toBeInViewport({ ratio: 1 });
    await covers(page).nth(2).focus();
    await page.keyboard.press('Tab');

    await expect(cutOff).toBeFocused();
    await expect(cutOff).toBeInViewport({ ratio: 1 });
    await expect
      .poll(async () => (await box(cutOff)).right + FOCUS_RING)
      .toBeLessThanOrEqual(PHONE.width - FRAME);
    expect((await box(cutOff)).x - FOCUS_RING).toBeGreaterThanOrEqual(FRAME);
  });

  test.describe('with motion', () => {
    test.use({ reducedMotion: 'no-preference' });

    test('a click on a recent cover converts it and hands the cover over', async ({ page }) => {
      await seed(page, { theme: 'dark', history: HISTORY });
      await page.addInitScript(() => {
        const start = document.startViewTransition.bind(document);
        document.startViewTransition = (update) => {
          const names = [...document.querySelectorAll('.recent .thumb')].map(
            (thumb) => getComputedStyle(thumb).viewTransitionName
          );
          document.documentElement.dataset.namesAtStart = names.join(' ');
          return start(update);
        };
      });
      await openStart(page);

      const converted = page.waitForRequest(/\/api\/v1\/convert\/stream/);
      await covers(page).nth(1).click();

      const url = new URL((await converted).url()).searchParams.get('url');
      expect(url).toBe(HISTORY[1].sourceUrl);
      await expect(page.locator('html')).toHaveAttribute(
        'data-names-at-start',
        'none cover none none none'
      );
      await expect(page.getByRole('heading', { name: 'Night Bus 61' })).toBeVisible();
    });
  });
});

test.describe('desktop details', () => {
  test.use({ viewport: DESKTOP });

  test('the logo mark sits in the middle of the header', async ({ page }) => {
    await seed(page, { theme: 'dark' });
    await openStart(page);

    const mark = await box(page.locator('.brand .mark'));
    const header = await box(page.getByRole('banner'));
    expect((mark.y + mark.bottom) / 2).toBeCloseTo((header.y + header.bottom) / 2, 0);
  });

  test('without artwork the text starts 32 px right of the cover', async ({ page }) => {
    await seed(page, { theme: 'dark', preferred: 'tidal' });
    await openResult(page, result({ artwork: '' }));

    await expect(page.locator('.record')).toHaveCount(0);
    const cover = await box(page.locator('.cover'));
    const heading = await box(page.getByRole('heading', { level: 1 }));
    expect(heading.x - cover.right).toBeCloseTo(32, 1);
  });

  test('opening the alternatives keeps every row in its column', async ({ page }) => {
    await seed(page, { theme: 'dark', preferred: 'tidal' });
    await openResult(page);

    const positions = () =>
      page.locator('[data-service-id]').evaluateAll((rows) =>
        rows.map((row) => {
          const { x, y } = row.getBoundingClientRect();
          return { id: row.getAttribute('data-service-id'), x, y };
        })
      );
    const columns = (rows: Awaited<ReturnType<typeof positions>>) =>
      rows.map(({ id, x }) => ({ id, x }));
    const soundcloud = page.locator('[data-service-id="soundcloud"]');
    const before = await positions();
    expect(new Set(before.map(({ x }) => x)).size).toBe(2);

    await soundcloud.getByRole('button', { name: '3 weitere' }).click();
    await expect(soundcloud.getByRole('menuitemradio')).toHaveCount(4);
    await settle(page);

    const after = await positions();
    expect(columns(after)).toEqual(columns(before));
    expect(after.find(({ id }) => id === 'soundcloud')).toEqual(
      before.find(({ id }) => id === 'soundcloud')
    );
  });
});
