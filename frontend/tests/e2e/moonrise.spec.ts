import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Locator, type Page } from '@playwright/test';
import type { ConvertResponse } from '#lib/api/types.ts';
import type { HistoryEntry } from '#lib/stores/history.ts';
import { COVER, DESKTOP, PHONE, SERVICES, mockApi, result, seed } from './fixtures.ts';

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

test.use({ reducedMotion: 'reduce', serviceWorkers: 'block' });

async function settle(page: Page) {
  await page.evaluate(async () => {
    await document.fonts.ready;
    await Promise.allSettled(document.getAnimations().map((animation) => animation.finished));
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

async function box(locator: Locator) {
  const found = await locator.boundingBox();
  if (!found) throw new Error(`not rendered: ${locator}`);
  return { ...found, right: found.x + found.width, bottom: found.y + found.height };
}

const pageSize = (page: Page) =>
  page.evaluate(() => ({
    width: document.documentElement.scrollWidth,
    height: document.documentElement.scrollHeight
  }));

const covers = (page: Page) => page.locator('.recent button');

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
  });
}

test.describe('phone details', () => {
  test.use({ viewport: PHONE });

  test('a long title wraps', async ({ page }) => {
    await seed(page, { theme: 'dark', preferred: 'tidal' });
    await openResult(page, result({ title: 'N'.repeat(80) }));

    expect((await pageSize(page)).width).toBeLessThanOrEqual(PHONE.width);
    // The hero clips its overflow, so the page width alone would miss a title that runs off.
    const text = await page.getByRole('heading', { level: 1 }).evaluate((heading) => {
      const range = document.createRange();
      range.selectNodeContents(heading);
      return range.getBoundingClientRect().right;
    });
    expect(text).toBeLessThanOrEqual(PHONE.width - FRAME);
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
