# Moonrise Redesign Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Rebuild the frontend's pages on a sky-and-ground scene so a result fits one phone screen, in both themes and at desktop width.

**Architecture:** One `Scene` component draws the sky, the ridge band and the ground, and every route renders into its two slots. The result card splits into `ResultHero` (sky) and `ResultServices` (ground); they share no state, only the pure helper `planRows`. The cover tint moves from the card to a `--tint` property on the document root.

**Tech Stack:** SvelteKit 3 with Svelte 5 runes, TypeScript, Vitest with Testing Library (jsdom), Playwright with axe.

**Spec:** `docs/superpowers/specs/2026-12-29-moonrise-redesign-design.md`, with reference renders in `docs/superpowers/specs/assets/2026-12-29-moonrise/`. Read both before the first task. Sizes, colours and strings are in the spec and are not repeated here.

## Global Constraints

- Work on branch `feat/moonrise-redesign`. All commands run in `frontend/`.
- Install with `pnpm install --frozen-lockfile` first (`corepack pnpm` where pnpm is not on the path). A stale `node_modules` fails three test files on a missing `uqr` import.
- No new dependencies. No change under `backend/`, `helm/` or `src/lib/api/`, apart from the version bump in Task 11.
- Svelte 5 runes only. Import from `#lib/…` with the `.ts` extension, as the existing files do.
- Component tests assert the German strings; `src/test/setup.ts` sets `de-DE`.
- One breakpoint: `@media (min-width: 860px)`.
- Every control is at least 44 × 44 px.
- Layer rule: inside `.scene`, decoration uses negative `z-index` (record and moon -2, ridges -1) and content uses none. No element between `.record` or `.moon` and `.scene` may have `transform`, `opacity`, `filter`, `z-index`, `isolation`, `view-transition-name` or an animation of those.
- These hooks are used by `tests/e2e/smoke.spec.ts` and must keep working: `a.link[target="_blank"]` on a service link, `[data-service-id]` on a row, the textbox named `/streaming-link/i`, the button named `/teilen/i`, the listbox named `/verlauf/i`, the short link in a `code` element, `role="alert"` on the error panel.
- New code and comments are English. Existing German comments stay. Comment only what a reader cannot infer from the code.
- Commits follow Conventional Commits with the scope `frontend`, are signed, and carry no tool or co-author attribution.

## Review Focus

- A visitor without a preferred service, which is the default: no Open bar, Share keeps the accent colour, every matched service is a row. Tests in Task 4 and Task 5.
- A title of 80 characters without a space on a 390 px screen: it wraps and the page does not scroll sideways. Test in Task 8.
- Nothing matched: the source row alone, plus a line that names seven services and wraps. Tests in Task 4 and Task 8.
- History entries without a cover, and an empty history. Tests in Task 7.
- The services request failed, so the store is empty: names fall back to ids and the service strip renders nothing. Tests in Task 4 and Task 7.

---

### Task 1: Palette, strings and tint contrast

**Files:**
- Modify: `src/lib/theme/tokens.css`
- Modify: `src/lib/i18n.ts`
- Modify: `src/lib/coverColor.ts:6-9,82-98`
- Create: `src/lib/theme/tokens.test.ts`
- Test: `src/lib/coverColor.test.ts`

**Interfaces:**
- Produces: the tokens in the spec's "Tokens" section; the message keys in the spec's "Text" section; `accentFor(hue, theme)` with an unchanged signature.

- [ ] **Step 1: Write the failing palette test**

`src/lib/theme/tokens.test.ts` reads `src/lib/theme/tokens.css` with `readFileSync`, takes the declarations of the `:root[data-theme='dark']` and `:root[data-theme='light']` blocks, and resolves a value to RGB: a hex value directly, `var(--x)` through the same block, and `var(--x, fallback)` to the fallback when the block does not define `--x`.

```ts
const PAIRS: Array<[text: string, surfaces: string[]]> = [
  ['--text', ['--sky', '--ridge-1', '--ridge-2', '--ridge-3', '--ground', '--mantle', '--surface0']],
  ['--text-soft', ['--sky', '--ridge-1', '--ridge-2', '--ridge-3', '--mantle']],
  ['--text-muted', ['--ground', '--mantle']],
  ['--placeholder', ['--surface0']],
  ['--warning', ['--ground']],
  ['--error', ['--ridge-1', '--ground']],
  ['--accent-text', ['--sky', '--mantle']],
  ['--accent-contrast', ['--accent-text']]
];

describe.each(['dark', 'light'] as const)('%s palette', (theme) => {
  it.each(PAIRS)('%s is readable on its surfaces', (text, surfaces) => {
    for (const surface of surfaces) {
      expect(contrastRatio(colour(theme, text), colour(theme, surface)), `${text} on ${surface}`)
        .toBeGreaterThanOrEqual(4.5);
    }
  });
});
```

- [ ] **Step 2: Run it and see it fail**

Run: `pnpm vitest run src/lib/theme/tokens.test.ts`
Expected: FAIL, `--sky` and `--placeholder` are not defined.

- [ ] **Step 3: Change `tokens.css`**

Add the layout tokens to `:root` with the 860 px override for `--gutter`. Add and change the colour tokens per theme exactly as the spec's table lists them. Update the two comments above the ridge tokens.

- [ ] **Step 4: Run the palette test**

Run: `pnpm vitest run src/lib/theme/tokens.test.ts`
Expected: PASS, 16 tests.

- [ ] **Step 5: Write the failing tint test**

Add to the `accentFor` block in `src/lib/coverColor.test.ts`:

```ts
it.each(['dark', 'light'] as const)('is readable as text and under a label in the %s theme', (theme) => {
  const surface = theme === 'dark' ? { r: 0x18, g: 0x18, b: 0x25 } : { r: 0xdc, g: 0xe0, b: 0xe8 };
  const label = theme === 'dark' ? { r: 0x11, g: 0x11, b: 0x1b } : { r: 0xef, g: 0xf1, b: 0xf5 };
  for (let h = 0; h < 360; h += 15) {
    for (const s of [0.3, 0.6, 1]) {
      const rgb = hslToRgb(accentFor({ h, s }, theme));
      expect(contrastRatio(rgb, surface)).toBeGreaterThanOrEqual(4.5);
      expect(contrastRatio(rgb, label)).toBeGreaterThanOrEqual(4.5);
    }
  }
});
```

Run: `pnpm vitest run src/lib/coverColor.test.ts`
Expected: FAIL for `light`.

- [ ] **Step 6: Measure `accentFor` against the hardest surface**

In `coverColor.ts` replace the two reference colours: the loop measures against mantle `#181825` in the dark theme and Latte crust `#dce0e8` in the light theme. Start lightness, step and bounds stay. Adjust an existing assertion in the test file only if it pins the old reference colour.

Run: `pnpm vitest run src/lib/coverColor.test.ts`
Expected: PASS.

- [ ] **Step 7: Add the strings**

Add the ten keys from the spec's "Text" table to `de` and `en` in `i18n.ts`, changing the three that exist. Leave `copy_link` and `not_found` in place; Task 6 removes them with their last use.

Run: `pnpm check && pnpm test`
Expected: both pass. A test that asserts the old placeholder or the old `copy_formatted` text is updated to the new string.

- [ ] **Step 8: Commit**

```bash
git add src/lib/theme src/lib/i18n.ts src/lib/coverColor.ts src/lib/coverColor.test.ts
git commit -m "feat(frontend): add the Moonrise palette and strings"
```

---

### Task 2: Scene, layout and header

**Files:**
- Create: `src/lib/components/Scene.svelte`, `src/lib/components/Scene.test.ts`
- Delete: `src/lib/components/Wallpaper.svelte`, `src/lib/components/Wallpaper.test.ts`
- Modify: `src/routes/+layout.svelte:6,28,43-47`
- Modify: `src/lib/components/Header.svelte:36-62`, `src/lib/components/ThemeToggle.svelte` (`.theme-toggle`), `src/lib/components/Preferences.svelte:138-144` (`.trigger`)
- Modify: `src/routes/+page.svelte:220-272`, `src/routes/c/[shortId]/+page.svelte:33-64`, `src/routes/setup/+page.svelte`

**Interfaces:**
- Produces:

```ts
// Scene.svelte
interface Props {
  variant?: 'start' | 'result' | 'plain'; // default 'plain'
  sky?: import('svelte').Snippet;
  ground?: import('svelte').Snippet;
}
```

Markup contract: `div.scene[data-variant]` contains `section.sky` and `section.ground`. `.sky` contains `div.ridge-clip[aria-hidden="true"]` with one `svg.ridges` holding four `path.ridge`, then `div.column` with the sky snippet. `.ground` contains `div.column` with the ground snippet.

- [ ] **Step 1: Write the failing test**

```ts
import { createRawSnippet } from 'svelte';
const text = (value: string) => createRawSnippet(() => ({ render: () => `<p>${value}</p>` }));

it('puts sky and ground content into their sections', () => {
  const { container } = render(Scene, {
    props: { variant: 'result', sky: text('above'), ground: text('below') }
  });
  expect(container.querySelector('.scene')).toHaveAttribute('data-variant', 'result');
  expect(container.querySelector('.sky .column')).toHaveTextContent('above');
  expect(container.querySelector('.ground .column')).toHaveTextContent('below');
});

it('draws the ridges as decoration only', () => {
  const { container } = render(Scene);
  expect(container.querySelector('.scene')).toHaveAttribute('data-variant', 'plain');
  expect(container.querySelector('.ridge-clip')).toHaveAttribute('aria-hidden', 'true');
  expect(container.querySelectorAll('.ridge-clip path.ridge')).toHaveLength(4);
});
```

Run: `pnpm vitest run src/lib/components/Scene.test.ts`
Expected: FAIL, the component does not exist.

- [ ] **Step 2: Build `Scene.svelte`**

Paths, variant values and the ridge SVG are in the spec under "The scene". The CSS decisions the spec leaves open:

- `.scene`: `isolation: isolate`, column flexbox, `min-height: calc(100dvh - var(--bar-h))`, `background: var(--sky)`. The sky section has no background of its own.
- `.sky`: `position: relative`, padding from `--sky-top` and `--sky-bottom`, which `[data-variant]` sets.
- `.ridge-clip`: absolute at the bottom of the sky, `height: var(--ridge-h)`, `overflow: hidden`, `z-index: -1`, `pointer-events: none`. `.ridges`: `width: max(100%, 900px)`, full height, centred with `left: 50%; translate: -50% 0`.
- `.ground`: `flex: 1`, `background: var(--ground)`, `padding-bottom: calc(var(--frame) + 32px)`.
- `.column`: `max-width: var(--shell)`, centred, `padding-inline: var(--pad)`.
- Ridge fills are `--ridge-1` to `--ridge-4`, all opaque.

Run: `pnpm vitest run src/lib/components/Scene.test.ts`
Expected: PASS.

- [ ] **Step 3: Use the scene on every route**

`+layout.svelte` drops `Wallpaper` and the `main` rule's width and padding. Each page wraps its content in `<Scene>` with the default variant:

- Home: the input wrap goes into the sky, the existing `{#if}` chain into the ground, unchanged.
- `/c/[shortId]`: everything into the ground for now.
- `/setup`: the `.top` block into the sky, the `.block` elements into the ground.

Delete `Wallpaper.svelte` and its test.

- [ ] **Step 4: Align the header**

`.shell` gets `max-width: var(--shell)` and `padding: 0 var(--pad)`. The theme toggle and the settings trigger become 44 × 44 px. The Setup link becomes an inline flexbox with `min-height: 44px` and uses `--text-soft`.

- [ ] **Step 5: Verify**

Run: `pnpm check && pnpm test`
Expected: both pass; the route tests still find their content.

- [ ] **Step 6: Commit**

```bash
git add -A src
git commit -m "feat(frontend): render every route inside a sky-and-ground scene"
```

---

### Task 3: CopyButton and ServiceRow

**Files:**
- Create: `src/lib/components/CopyButton.svelte`, `src/lib/components/CopyButton.test.ts`
- Create: `src/lib/components/ServiceRow.svelte`, `src/lib/components/ServiceRow.test.ts`
- Modify: `src/lib/components/ServiceIcon.svelte`

**Interfaces:**
- Produces:

```ts
// CopyButton.svelte: a 44 × 44 px icon button
interface Props {
  value: string;
  label: string;                 // accessible name at rest
  tone?: 'muted' | 'inherit';    // icon colour: --text-muted, or the parent's colour. Default 'muted'
}

// ServiceRow.svelte: same props as ServiceItem.svelte
interface Props {
  serviceId: string;
  displayName: string;
  result: TargetResult | null;   // null while the service has not answered
  index?: number;
  isSource?: boolean;
  isPreferred?: boolean;
}

// ServiceIcon.svelte
let { id, size = 20 }: { id: string; size?: number } = $props();
```

`ServiceIcon` colours itself: the brand colours move from the `.row[data-service-id=…]` rules in `ServiceItem.svelte` into a map in `ServiceIcon`, applied as inline `color`, with `var(--overlay0)` for an unknown id. `ServiceItem.svelte` is not edited; Task 6 deletes it.

- [ ] **Step 1: Write the failing `CopyButton` test**

With `navigator.clipboard.writeText` mocked as in `ServiceItem.test.ts`:

```ts
it('copies the value and says so in its name', async () => {
  const { getByRole, findByRole } = render(CopyButton, {
    props: { value: 'https://tidal/track/2', label: 'Tidal-Link kopieren' }
  });
  await fireEvent.click(getByRole('button', { name: 'Tidal-Link kopieren' }));
  expect(navigator.clipboard.writeText).toHaveBeenCalledWith('https://tidal/track/2');
  expect(await findByRole('button', { name: 'Kopiert' })).toBeInTheDocument();
});

it('reports a copy that failed', async () => {
  // writeText rejects
  expect(await findByRole('button', { name: 'Fehlgeschlagen' })).toBeInTheDocument();
});
```

Run: `pnpm vitest run src/lib/components/CopyButton.test.ts`
Expected: FAIL.

- [ ] **Step 2: Build `CopyButton.svelte`**

It uses `createCopyFeedback` and destroys it on teardown. The icon is the copy glyph at rest, a check mark while `copied`, a cross while `copyFailed`; `aria-label` is `label`, then `$t('copied')` or `$t('failed')`.

Run the test. Expected: PASS.

- [ ] **Step 3: Write the failing `ServiceRow` tests**

```ts
const ok = { status: 'ok' as const, url: 'https://tidal/track/2' };
const low = {
  status: 'ok_low' as const, url: 'https://tidal/track/9', title: 'Nightcall (Live)', artists: ['Kavinsky'],
  alternatives: [
    { status: 'ok_low' as const, url: 'https://tidal/track/10', title: 'Nightcall (Edit)', artists: ['Kavinsky'], confidence: 0.61 },
    { status: 'ok_low' as const, url: 'https://tidal/track/11', title: 'Nightcall (Remix)', artists: ['Kavinsky'], confidence: 0.4 }
  ]
};
const props = { serviceId: 'tidal', displayName: 'Tidal' };
```

- `links the name to the service and hides the address`: with `ok`, `container.querySelector('a.link')` has `href` `https://tidal/track/2`, `target="_blank"`, text containing `Tidal`; `queryByText('https://tidal/track/2')` is null; a button named `Tidal-Link kopieren` exists; the root has `data-service-id="tidal"` and no `aria-busy`.
- `opens the app when deep links are on`: with `useDeepLinks.set(true)` the `href` is `tidal://track/2`. Reset the store afterwards.
- `marks the source and the preferred service`: `isSource` shows `quelle`, `isPreferred` shows `mein dienst`.
- `names the matched title for an inexact match`: with `low`, `Nightcall (Live) · Kavinsky` is in the document and carries the title `Ungenaue Übereinstimmung`.
- `lets the user pick another match`: with `low`, the button `2 weitere` has `aria-expanded="false"`; a click shows three `menuitemradio` entries; a click on the one containing `Nightcall (Edit)` closes the menu, sets the link's `href` to `https://tidal/track/10`, and the copy button then writes that URL.
- `offers no other matches without alternatives`: with `low` minus `alternatives`, no button matches `/weitere/`.
- `prints no title for an exact match`: with `ok` plus `title: 'Nightcall'`, `queryByText(/Nightcall/)` is null.
- `waits for a service that has not answered`: with `result: null` the root has `aria-busy="true"`, and there is neither a link nor a button.

Run: `pnpm vitest run src/lib/components/ServiceRow.test.ts`
Expected: FAIL.

- [ ] **Step 4: Build `ServiceRow.svelte`**

Carry over the script of `ServiceItem.svelte` (candidates, picked index, the reset effect, deep links). The layout is a three-cell grid, `1fr auto auto`: the link (icon, name and note on one line, matched title on a second), the "n more" toggle, the `CopyButton`. The alternatives menu spans the full row below. `n` is `result.alternatives.length`; the toggle's `aria-label` is `$t('other_matches')`. Sizes are in the spec under "Ground: the services". The row animation `row-in` with the `--i` stagger carries over to the row itself.

Run the test. Expected: PASS.

- [ ] **Step 5: Verify and commit**

Run: `pnpm check && pnpm test`
Expected: both pass.

```bash
git add src/lib/components
git commit -m "feat(frontend): add service rows with one tap target and an icon copy button"
```

---

### Task 4: Row planning and ResultServices

**Files:**
- Create: `src/lib/resultRows.ts`, `src/lib/resultRows.test.ts`
- Create: `src/lib/components/ResultServices.svelte`, `src/lib/components/ResultServices.test.ts`

**Interfaces:**
- Consumes: `ServiceRow`, `CopyButton` (Task 3); `formatLinksText` from `#lib/deepLinks.ts`.
- Produces:

```ts
// resultRows.ts
export interface RowPlan {
  rows: Array<{ id: string; result: TargetResult | null; isSource: boolean }>;
  notFound: string[];
  failed: Array<{ id: string; message: string | null }>;
}
export function planRows(input: {
  sourceService: string;
  sourceUrl: string;
  targets: ConvertResponse['targets'];
  pending: string[];
  preferred: string | null;
  hidden: string[];
  order: string[];
}): RowPlan;

// ResultServices.svelte
interface Props { result: ConvertResponse; pending?: string[] }
```

Rules of `planRows`, in this order:

1. The first row is the source: `{ id: sourceService, result: { status: 'ok', url: sourceUrl }, isSource: true }`.
2. Candidates are `pending` and the keys of `targets` without duplicates, without the source and without hidden ids.
3. Candidates are sorted with the preferred id first, then by position in `order`; ids missing from `order` keep their relative position after the others.
4. A candidate without a result yet is a row with `result: null`.
5. `ok` and `ok_low` are rows, except the preferred id with status `ok`, which is left out.
6. `not_found` goes to `notFound`, `error` to `failed` with its message or `null`.

- [ ] **Step 1: Write the failing `planRows` tests**

```ts
const targets = {
  spotify: { status: 'ok' as const, url: 'https://spotify/track/1' },
  tidal: { status: 'ok_low' as const, url: 'https://tidal/track/2' },
  apple_music: { status: 'not_found' as const },
  bandcamp: { status: 'error' as const, message: 'timeout' }
};
const base = {
  sourceService: 'deezer', sourceUrl: 'https://deezer/track/3', targets,
  pending: [] as string[], preferred: null as string | null, hidden: [] as string[], order: [] as string[]
};
const ids = (plan: RowPlan) => plan.rows.map((row) => row.id);
```

- `lists the source first and sets aside services without a link`: `ids` is `['deezer', 'spotify', 'tidal']`, `rows[0]` is `{ id: 'deezer', result: { status: 'ok', url: 'https://deezer/track/3' }, isSource: true }`, `notFound` is `['apple_music']`, `failed` is `[{ id: 'bandcamp', message: 'timeout' }]`.
- `keeps a service that has not answered as a row`: `pending: ['qobuz']` adds `{ id: 'qobuz', result: null, isSource: false }` as the last row.
- `leaves out the preferred service when its match is exact`: `preferred: 'spotify'` gives `['deezer', 'tidal']`.
- `keeps the preferred service first when its match is inexact`: `preferred: 'tidal'` gives `['deezer', 'tidal', 'spotify']`.
- `lists the source once when it is the preferred service`: `preferred: 'deezer'` gives `['deezer', 'spotify', 'tidal']`.
- `drops hidden services from the rows and from the rest`: `hidden: ['spotify', 'apple_music']` gives `['deezer', 'tidal']` and an empty `notFound`.
- `follows the stored order`: `order: ['tidal', 'spotify']` gives `['deezer', 'tidal', 'spotify']`.
- `reports a failure without a message`: a target `{ status: 'error' }` yields `message: null`.

Run: `pnpm vitest run src/lib/resultRows.test.ts`
Expected: FAIL.

- [ ] **Step 2: Implement `planRows`**

Run the test. Expected: PASS, 8 tests.

- [ ] **Step 3: Write the failing `ResultServices` tests**

Use a result with source `deezer` (with `isrc: 'GBK3W2600417'`, `upc: '0602465091174'`), the `targets` above, and `services.set` with names for deezer, spotify, tidal, apple_music and bandcamp. Reset `preferredService`, `hiddenServices`, `serviceOrder` and `services` before each test.

- `shows a row per service that has a link`: the `[data-service-id]` elements are `deezer`, `spotify`, `tidal`, in that order.
- `names the services without a link in one line`: the text `Nicht bei Apple Music · Bandcamp fehlgeschlagen` is in the document, and its element's `title` contains `timeout`.
- `has no such line when everything matched`: with only `ok` targets no element has the class `fold`.
- `falls back to service ids while the services are unknown`: with `services.set({})` the line reads `Nicht bei apple_music · bandcamp fehlgeschlagen`.
- `copes with nothing matched`: with seven `not_found` targets there is one row, `deezer`, and the line names all seven.
- `shows every matched service without a preferred one`: `preferredService` is `null`, both `spotify` and `tidal` rows exist.
- `copies all links as a list`: a click on `Alle Links kopieren` writes `formatLinksText(result, name)` to the clipboard, and the button then reads `Kopiert`.
- `copies an identifier`: a click on the button `ISRC GBK3W2600417` writes `GBK3W2600417`, and the button then reads `ISRC GBK3W2600417 · Kopiert`. A source without `isrc` and `upc` renders neither button.

Run: `pnpm vitest run src/lib/components/ResultServices.test.ts`
Expected: FAIL.

- [ ] **Step 4: Build `ResultServices.svelte`**

It derives the plan from `result`, `pending` and the `preferredService`, `hiddenServices` and `serviceOrder` stores, and renders `ServiceRow` per row with `index` for the stagger and `isPreferred` from the store. The line of services without a link is `p.fold`: the parts `fold_not_on` and `fold_failed`, each with its names joined by `, `, joined by ` · `, and it wraps. The list and the line share a container with `columns: 2 320px`, `column-gap: 40px`, and rows that do not break across columns. The footer and identifier logic moves over from `ResultCard.svelte:63-83` and `:153-195`. Sizes are in the spec.

Run the test. Expected: PASS.

- [ ] **Step 5: Verify and commit**

Run: `pnpm check && pnpm test`

```bash
git add src/lib/resultRows.ts src/lib/resultRows.test.ts src/lib/components
git commit -m "feat(frontend): list matched services and fold the rest into one line"
```

---

### Task 5: Record, ResultHero and the share button

**Files:**
- Create: `src/lib/components/Record.svelte`
- Create: `src/lib/components/ResultHero.svelte`, `src/lib/components/ResultHero.test.ts`
- Modify: `src/lib/components/ShareButton.svelte`, `src/lib/components/ShareButton.test.ts`

**Interfaces:**
- Consumes: `CopyButton` (Task 3); `preferredLink`, `toDeepLink`, `accentFor`, `hslCss`, `loadCoverHue`.
- Produces:

```ts
// Record.svelte: root element svg.record, class spinning while it plays
interface Props { spinning?: boolean }

// ResultHero.svelte
interface Props {
  result: ConvertResponse;
  share?: import('svelte').Snippet<[ConvertResponse]>;
}
```

`ResultHero` markup contract: `div.hero` contains `div.stage` (the record, then the cover) and `div.meta` (an `h1`, artists, album, then `div.actions`). `.actions` has the class `has-open` when the Open bar is shown, and renders the `share` snippet as its last child.

`ShareButton` reads its idle colours from `--share-bg` and `--share-fg`, falling back to `--accent-text` and `--accent-contrast`. Its root `.share` has the class `expanded` in the states `done` and `error`.

- [ ] **Step 1: Write the failing `ResultHero` tests**

Port every test of `ResultCard.test.ts` to `ResultHero.test.ts` with these changes:

- The cover-colour tests read `document.documentElement.style.getPropertyValue('--tint')` instead of `--moon` and no longer look for a `.card`. Their names become `tints the page with the colour of the cover`, `keeps the normal accent when the cover gives no colour`, `gives the accent back when the result goes away`.
- The album tests stay. Add `expect(getByText('auf')).toBeInTheDocument()` to the first.

Add:

```ts
it('titles the page with the track', () => {
  const { getByRole } = render(ResultHero, { props: { result } });
  expect(getByRole('heading', { level: 1, name: 'Nightcall' })).toBeInTheDocument();
});

it('copies the link of the preferred service from the open bar', async () => {
  preferredService.set('tidal');
  useDeepLinks.set(true);
  const { getByRole, container } = render(ResultHero, { props: { result } });
  expect(getByRole('link', { name: 'In Tidal öffnen' })).toHaveAttribute('href', 'tidal://track/2');
  await fireEvent.click(getByRole('button', { name: 'Tidal-Link kopieren' }));
  expect(navigator.clipboard.writeText).toHaveBeenCalledWith('https://tidal/track/2');
  expect(container.querySelector('.actions')).toHaveClass('has-open');
});

it('leaves the share button its accent without a preferred service', () => {
  const { container } = render(ResultHero, { props: { result } });
  expect(container.querySelector('.actions')).not.toHaveClass('has-open');
});
```

The copy button writes the web URL, not the deep link. Mock `navigator.clipboard.writeText` as `ShareButton.test.ts` does, and reset `useDeepLinks` after the test.

Run: `pnpm vitest run src/lib/components/ResultHero.test.ts`
Expected: FAIL.

- [ ] **Step 2: Build `Record.svelte`**

An `aria-hidden` SVG with `viewBox="0 0 100 100"`, drawn as the spec's "Sky: the hero" describes, all in `var(--accent-text)` except the hole in `var(--sky)`. Groove strokes use `vector-effect: non-scaling-stroke`. `.spinning` rotates it once every 2.6 s, linear, around its centre.

- [ ] **Step 3: Build `ResultHero.svelte`**

Move over from `ResultCard.svelte`: the hue effect, the preview audio, the open-link derivations, and the title, artists and album markup. Changes:

- The tint effect sets and removes `--tint` on `document.documentElement`. Nothing is set on the component's own element.
- With a preview, the cover is one `button.cover` wrapping the image and the badge, labelled `preview_play` or `preview_stop`. Without one it is the plain image.
- The Open bar is a `div.open` holding the link and a `CopyButton` with `tone="inherit"`, `label` from `copy_service_link` and `value` set to the web URL.
- `.actions.has-open` sets `--share-bg: var(--surface0)` and `--share-fg: var(--text)`.
- `.stage` is positioned and not animated. The entry animation runs on the cover and on `.meta`. The record is absolutely positioned at `z-index: -2` with the offsets from the spec, taken from custom properties that the 860 px media query overrides.
- From 860 px `.hero` is a row, vertically centred, with a column gap of record offset plus record size minus cover size plus 32 px.

Run the test. Expected: PASS.

- [ ] **Step 4: Change `ShareButton.svelte`**

The idle and loading button is 48 px high with the share icon before the label. The copy, QR and send buttons get `min-height: 44px`. Add the `expanded` class and `flex-basis: 100%` for it. Add to `ShareButton.test.ts`:

```ts
it('takes the full width once the link exists', async () => {
  // same convert mock as 'fetches share-id on click and displays short link'
  expect(container.querySelector('.share')).not.toHaveClass('expanded');
  await fireEvent.click(getByRole('button', { name: /teilen/i }));
  await findByText('https://example.com/c/ab3x9k');
  expect(container.querySelector('.share')).toHaveClass('expanded');
});
```

Run: `pnpm vitest run src/lib/components/ShareButton.test.ts`
Expected: FAIL before the change, PASS after.

- [ ] **Step 5: Verify and commit**

Run: `pnpm check && pnpm test`

```bash
git add src/lib/components
git commit -m "feat(frontend): add the result hero with the record as its moon"
```

---

### Task 6: Put the result on the scene

**Files:**
- Modify: `src/routes/+page.svelte`, `src/routes/page.test.ts`
- Modify: `src/routes/c/[shortId]/+page.svelte`, `src/routes/c/[shortId]/page.test.ts`
- Modify: `src/lib/components/Skeleton.svelte`; create `src/lib/components/Skeleton.test.ts`
- Modify: `src/lib/components/english.test.ts`, `src/lib/i18n.ts`
- Delete: `ResultCard.svelte`, `ResultCard.test.ts`, `ServiceItem.svelte`, `ServiceItem.test.ts`, `ServiceList.svelte`, `ServiceList.test.ts` in `src/lib/components/`

**Interfaces:**
- Consumes: `Scene` (Task 2), `ResultServices` (Task 4), `ResultHero` (Task 5).
- Produces: `Skeleton` with `interface Props { part: 'sky' | 'ground' }`. In `+page.svelte` a derived `view: 'loading' | 'error' | 'playlist' | 'batch' | 'search' | 'result' | 'start'` with the precedence of today's `{#if}` chain, `start` being the case where none of the others applies. Task 7 fills the `start` branch.

- [ ] **Step 1: Change the tests first**

`page.test.ts`:

- In `shows the item at once and fills in each service as it answers`, the last assertion on tidal changes, because a service that was not found no longer has a row:

```ts
await waitFor(() => expect(container.querySelector('[data-service-id="tidal"]')).toBeNull());
expect(await findByText('Nicht bei tidal')).toBeInTheDocument();
```

- Add:

```ts
it('puts the track in the sky and its services on the ground', async () => {
  convert.mockResolvedValue(response('Nightcall'));
  page.set({ url: new URL('http://localhost/?url=https%3A%2F%2Fdeezer%2Ftrack%2F3') });
  const { container, findByRole } = render(Page);
  await findByRole('heading', { level: 1, name: 'Nightcall' });
  expect(container.querySelector('.scene')).toHaveAttribute('data-variant', 'result');
  expect(container.querySelector('.sky h1')).toHaveTextContent('Nightcall');
  expect(container.querySelector('.sky input')).not.toBeNull();
  expect(container.querySelector('.ground [data-service-id="deezer"]')).not.toBeNull();
});
```

`c/[shortId]/page.test.ts`: add that `42-mal geöffnet` is inside `.ground`, the heading inside `.sky`, and that `.sky` contains no `input`.

`Skeleton.test.ts`: `part: 'sky'` renders an element with `aria-busy="true"` named `Lädt …`; `part: 'ground'` renders four `.bar` elements inside an `aria-hidden` container.

`english.test.ts`: `labels a result row` renders `ServiceRow` with `{ status: 'ok', url: 'https://tidal/track/2' }` and `isSource`, and expects `source` and a button named `Copy Tidal link`. `labels the open button on the card` renders `ResultHero`.

Run: `pnpm test`
Expected: the changed and new tests FAIL.

- [ ] **Step 2: Wire the home page**

The scene's variant is `result` for the views `result` and `loading`, `start` for `start`, otherwise `plain`.

- Sky: the input wrap, then `Skeleton part="sky"` while loading, or `ResultHero` with the existing share snippet for a result.
- Ground: `Skeleton part="ground"`, `ErrorPanel`, `PlaylistView`, `BatchResults`, `SearchResults` or `ResultServices` by view. The `start` branch stays empty until Task 7.

The `.home` wrapper and its gap go away; the input wrap keeps `position: relative`.

- [ ] **Step 3: Wire the share page**

Variant `result` once loaded, `plain` on error. Sky: `AutoOpen` when it applies, then the hero or the sky skeleton. Ground: the services and then the open count, or the ground skeleton, or the error panel.

- [ ] **Step 4: Split the skeleton**

Shapes are in the spec under "Loading". The cover block keeps `view-transition-name: cover`. Neither part has a card background.

- [ ] **Step 5: Remove what is no longer used**

Delete the six files listed above and the keys `copy_link` and `not_found` from both locales in `i18n.ts`.

Run: `grep -rn -e "ResultCard" -e "ServiceItem" -e "ServiceList" -e "'--moon'" -e "var(--moon," -e "copy_link" -e "t('not_found')" src`
Expected: no output.

- [ ] **Step 6: Verify and commit**

Run: `pnpm check && pnpm test && pnpm build`
Expected: all pass.

```bash
git add -A src
git commit -m "feat(frontend): show results as hero in the sky and services on the ground"
```

---

### Task 7: Start view

**Files:**
- Create: `src/lib/components/StartHeadline.svelte`, `src/lib/components/ServiceStrip.svelte`, `src/lib/components/RecentCovers.svelte`
- Create: `src/lib/components/start.test.ts`
- Modify: `src/lib/components/InputBar.svelte:84-101`
- Modify: `src/routes/+page.svelte`, `src/routes/page.test.ts`

**Interfaces:**
- Consumes: `history` store, `services` and `serviceOrder` stores, `ServiceIcon` with `size` (Task 3), the home page's existing `pick(detail)`.
- Produces:

```ts
// StartHeadline.svelte: no props. An h1 with start_headline and an aria-hidden svg.moon with two circles.
// ServiceStrip.svelte: no props. div.strip[role="img"] labelled with works_with, or nothing.
// RecentCovers.svelte
interface Props { onselect?: (detail: { url: string; thumb?: HTMLElement }) => void }
```

- [ ] **Step 1: Write the failing component tests**

In `start.test.ts`, clearing `history` with `clearHistory()` and resetting `services` and `serviceOrder` before each test:

- `RecentCovers`
  - `renders nothing without history`: the container is empty.
  - `shows the newest eight`: after ten `addHistory` calls with distinct URLs there are eight buttons, and the first is the entry added last.
  - `converts the cover that is chosen`: a click on the button named `Nightcall` calls `onselect` with `url` set to that entry's `sourceUrl` and `thumb` set to its `.thumb` element.
  - `draws a plain tile for an entry without a cover`: `coverUrl: null` yields a `.thumb.placeholder` and no `img` inside that button.
- `ServiceStrip`
  - `names the services it shows`: with tidal and deezer in the store and `serviceOrder` `['deezer', 'tidal']`, the image is named `Funktioniert mit Deezer, Tidal` and holds two `svg.service-icon`.
  - `renders nothing while the services are unknown`: with `services.set({})` the container is empty.
- `StartHeadline`
  - `states what the page is for`: a level-1 heading `Schick Musik an Leute, die eine andere App nutzen.`; `svg.moon` is `aria-hidden` and has two circles.

Add to `page.test.ts`:

```ts
it('shows the start view until something is asked', async () => {
  const { container, getByRole, findByRole, queryByRole } = render(Page);
  expect(container.querySelector('.scene')).toHaveAttribute('data-variant', 'start');
  expect(getByRole('heading', { level: 1, name: /Schick Musik/ })).toBeInTheDocument();
  expect(getByRole('link', { name: 'Setup' })).toHaveAttribute('href', '/setup');

  convert.mockResolvedValue(response('Nightcall'));
  page.set({ url: new URL('http://localhost/?url=https%3A%2F%2Fdeezer%2Ftrack%2F3') });
  await findByRole('heading', { level: 1, name: 'Nightcall' });
  expect(queryByRole('heading', { name: /Schick Musik/ })).toBeNull();
});

it('converts a recent cover again', async () => {
  addHistory({ sourceUrl: 'https://deezer/track/3', title: 'Nightcall', artists: ['Kavinsky'], coverUrl: null, timestamp: 1 });
  convert.mockResolvedValue(response('Nightcall'));
  const { getByRole } = render(Page);
  await fireEvent.click(getByRole('button', { name: /Nightcall/ }));
  await waitFor(() => expect(convert.mock.calls[0][0]).toBe('https://deezer/track/3'));
});
```

The header is not part of the page component, so the `Setup` link found here is the one in the hint line. Earlier tests in this file fill the history store through the page, so add `clearHistory()` to the file's `beforeEach`.

Run: `pnpm vitest run src/lib/components/start.test.ts src/routes/page.test.ts`
Expected: FAIL.

- [ ] **Step 2: Build the three components**

Sizes and positions are in the spec under "Start page". Decisions it leaves open:

- `StartHeadline`: the block is positioned; the moon is absolute at `z-index: -2`.
- `ServiceStrip`: the ids are the store's keys sorted by `serviceOrder`, unknown ones last in store order.
- `RecentCovers`: a `ul.recent` labelled with `$t('recent')`. On a phone it is a flex row with `overflow-x: auto`, scroll snapping and a right margin of `calc(-1 * var(--pad))` so it bleeds off the edge. From 860 px items six to eight are hidden. Each button is `--cover` wide; its accessible name is title and artists.

- [ ] **Step 3: Put them on the home page**

In the `start` view the sky is headline, input wrap, strip, and the ground is `RecentCovers` with `onselect={pick}` followed by `p.setup-hint`. The hint splits `$t('start_setup_hint', { setup: '|' })` at `|` and puts a link to `/setup` with the text `$t('setup')` between the halves.

`InputBar`: the placeholder and the resting search icon use `--placeholder`.

- [ ] **Step 4: Verify and commit**

Run: `pnpm check && pnpm test`

```bash
git add -A src
git commit -m "feat(frontend): add a start view with headline, services and recent covers"
```

---

### Task 8: Browser checks for result and start

**Files:**
- Create: `tests/e2e/fixtures.ts`, `tests/e2e/moonrise.spec.ts`
- Modify: `playwright.config.ts`

**Interfaces:**
- Produces, for Task 9:

```ts
// tests/e2e/fixtures.ts
export const COVER: string;          // data:image/svg+xml of a 100 × 100 orange square, usable as img src
export const SERVICES: ServicesResponse;          // the eight services
export function result(overrides?: Partial<ConvertResponse['source']>, targets?: ConvertResponse['targets']): ConvertResponse;
export async function mockApi(page: Page, opts?: {
  convert?: ConvertResponse;         // answered on /api/v1/convert/stream as source, target and done events
  search?: SearchResponse;
  convertStatus?: number;            // answer the stream with this status and an error body instead
}): Promise<void>;                   // also answers /api/v1/services
export async function seed(page: Page, opts: {
  theme: 'dark' | 'light';
  preferred?: string;
  history?: HistoryEntry[];
}): Promise<void>;                   // writes linkhop:theme, linkhop:preferred, linkhop:history in an init script
export const PHONE = { width: 390, height: 844 };
export const DESKTOP = { width: 1280, height: 800 };
```

The default `result()` is the track of the reference renders: source spotify with `COVER` as artwork, a preview URL, ISRC and UPC; tidal, deezer, apple_music and youtube_music `ok`; soundcloud `ok_low` with a title and three alternatives; qobuz `not_found`; bandcamp `error`.

- [ ] **Step 1: Let the suite run without Playwright's own browser**

In `playwright.config.ts` add `launchOptions: { executablePath: process.env.E2E_CHROMIUM || undefined }` to `use`. A machine on which Playwright's Chromium cannot start sets `E2E_CHROMIUM` to a system Chromium.

- [ ] **Step 2: Write the fixtures and the spec**

The spec mocks every `/api/` request, so it needs only the dev server: start `pnpm dev` and run with `E2E_BASE_URL=http://localhost:5173`.

For each theme, with `seed({ theme, preferred: 'tidal' })` and the default `mockApi`:

- `result fits a phone screen`: at `PHONE`, after `/?url=…` shows the heading. The Share button's bounding box ends at or above 844. `document.documentElement.scrollWidth <= 390`. Every `[data-service-id] a.link` and every button inside a row is at least 44 px high. There are five rows: spotify, deezer, apple_music, youtube_music, soundcloud. The text `Nicht bei Qobuz · Bandcamp fehlgeschlagen` is visible.
- `result fits a desktop screen`: at `DESKTOP`. `scrollHeight <= 800`. The cover's right edge is left of the heading's left edge. The first and the last row have different `x`.
- `start fits a phone screen`: at `PHONE` with five history entries that use `COVER`. The headline and the input are inside the viewport, and four cover buttons pass `toBeInViewport()`, the fourth only in part; `scrollWidth <= 390`.
- `start fits a desktop screen`: at `DESKTOP`. Five cover buttons share one `y`; `scrollHeight <= 800`.
- Each of the four runs axe with `wcag2a` and `wcag2aa` and expects no critical or serious violation, then saves a full-page screenshot to `test-results/moonrise/<phone|desktop>-<result|start>-<theme>.png`.

Once, in the dark theme at `PHONE`:

- `a long title wraps`: `result({ title: 'N'.repeat(80) })`, then `scrollWidth <= 390`.
- `nothing matched`: seven `not_found` targets, then one row, the line naming seven services, and `scrollWidth <= 390`.
- `the record stays behind the cover and the ridges`: `getComputedStyle` of `.record` reports `z-index` `-2`, and no ancestor up to `.scene` reports a `transform`, `filter` or `opacity` other than `none` and `1`, or a `z-index` other than `auto`.

- [ ] **Step 3: Run it and fix what it finds**

Run: `E2E_BASE_URL=http://localhost:5173 pnpm exec playwright test moonrise`
Expected: PASS. A failure here is a defect in Tasks 1 to 7; fix it in the component, not in the assertion.

- [ ] **Step 4: Commit**

```bash
git add tests/e2e playwright.config.ts src
git commit -m "test(frontend): check the Moonrise layout in a browser"
```

---

### Task 9: Other views lose their card

**Files:**
- Modify: `src/lib/components/ErrorPanel.svelte`, `SearchResults.svelte`, `BatchResults.svelte`, `PlaylistView.svelte` (style blocks)
- Modify: `src/routes/setup/+page.svelte` (style block)
- Modify: `tests/e2e/moonrise.spec.ts`

**Interfaces:**
- Consumes: `mockApi`, `seed`, `PHONE` (Task 8).

- [ ] **Step 1: Write the failing checks**

Add to `moonrise.spec.ts`, for each theme at `PHONE`:

- `search results sit on the ground`: `mockApi` with three search results, then `/?q=nightcall`. The `section.results` element has a transparent `background-color` and `box-shadow: none`; each result button is at least 44 px high; axe passes; screenshot `phone-search-<theme>.png`.
- `an error sits on the ground`: `mockApi({ convertStatus: 400 })`, then `/?url=https://not-a-music-service.example/xyz`. The `role="alert"` element is inside `.ground`, has a transparent background and no shadow; axe passes; screenshot `phone-error-<theme>.png`.
- `setup blocks sit on the ground`: `/setup`. Every `.block` has a transparent background and no shadow; the heading is inside `.sky`; axe passes; screenshot `phone-setup-<theme>.png`.

Run: `E2E_BASE_URL=http://localhost:5173 pnpm exec playwright test moonrise`
Expected: the six new tests FAIL on background or shadow.

- [ ] **Step 2: Remove the cards**

In each of the five files the outer container loses `background: var(--base)`, `box-shadow` and its own padding; inner rows keep their hover surface. Buttons and rows in these views get `min-height: 44px`. In `BatchResults` and `PlaylistView` look for the same three properties on the outer `section`, on headers and on the export bar. Muted text that ends up in the sky on the setup page uses `--text-soft`.

- [ ] **Step 3: Run the checks**

Run: `E2E_BASE_URL=http://localhost:5173 pnpm exec playwright test moonrise`
Expected: PASS.

Run: `pnpm check && pnpm test`
Expected: both pass.

- [ ] **Step 4: Commit**

```bash
git add src tests/e2e
git commit -m "feat(frontend): set search, batch, playlist, error and setup on the ground"
```

---

### Task 10: Compare with the reference and finish

**Files:**
- Modify: whatever the comparison turns up.

- [ ] **Step 1: Full run**

Run: `pnpm check && pnpm test && pnpm build`
Run: `E2E_BASE_URL=http://localhost:5173 pnpm exec playwright test moonrise`
Expected: all pass.

- [ ] **Step 2: Compare the screenshots with the reference renders**

Open each of the eight `test-results/moonrise/<phone|desktop>-<result|start>-<theme>.png` next to its counterpart in `docs/superpowers/specs/assets/2026-12-29-moonrise/`. Check, in this order: the horizon sits directly under the actions (result) or under the covers (start); the record is cut by the first ridge and covered by the cover; the two-column list on desktop; text colours on the ridges in the light theme. Differences listed in the spec under "Where the build differs from the renders" are expected. Fix every other difference in the component and rerun Step 1.

- [ ] **Step 3: Run the existing smoke suite against a backend**

`tests/e2e/smoke.spec.ts` needs the backend. Where one is available run `pnpm test:e2e`; otherwise leave it to CI and say so in the pull request.

- [ ] **Step 4: Commit any fixes**

```bash
git add -A src tests
git commit -m "fix(frontend): close the gaps to the Moonrise reference"
```

Skip the commit when Step 2 found nothing.

### Task 11: Pull request, merge and release

Merge and release were approved together with this plan on 2026-12-29, on the condition that CI is green. Nothing here needs another confirmation. Rolling the release out to a cluster is not part of the approval.

**Files:**
- Modify: `frontend/package.json` (`version`)
- Modify: `helm/linkhop/Chart.yaml` (`version`, `appVersion`)

- [ ] **Step 1: Open the pull request**

Push `feat/moonrise-redesign` and open a pull request against `master` titled `feat(frontend): Moonrise redesign`. The description says what changes for a visitor, links the spec, lists the points from "Where the build differs from the renders", and says whether the smoke suite ran locally or only in CI. Attach the phone and desktop result screenshots in both themes.

- [ ] **Step 2: Wait for CI**

Run: `gh pr checks --watch`
Expected: every check passes. Fix a failing check on the branch and wait again. Do not merge with a failing or skipped required check.

- [ ] **Step 3: Merge**

Run: `gh pr merge --merge --delete-branch`
Then `git switch master && git pull --ff-only`, and remove the local branch with `git branch -d feat/moonrise-redesign`.

- [ ] **Step 4: Release v0.6.0**

Follow the v0.5.0 release (commit `274c889`): set `"version": "0.6.0"` in `frontend/package.json` and `version: 0.6.0`, `appVersion: "0.6.0"` in `helm/linkhop/Chart.yaml`.

```bash
git add frontend/package.json helm/linkhop/Chart.yaml
git commit -m "chore: release v0.6.0 (helm chart 0.6.0, appVersion 0.6.0)"
git push origin master
git tag -s v0.6.0 -m "release v0.6.0"
git push origin v0.6.0
gh release create v0.6.0 --title v0.6.0 --verify-tag --notes-file <notes>
```

The commit body and the release notes describe the redesign in the form of the v0.5.0 notes (`gh release view v0.5.0`), with the pull request number. The `helm` workflow publishes chart `linkhop-0.6.0` from the push to `master`; do not create that tag by hand.

- [ ] **Step 5: Check the release**

Run: `gh run list --limit 6` until the `frontend`, `backend` and `helm` runs for the release have finished.
Expected: all succeed, `gh release list --limit 2` shows `v0.6.0` and `linkhop-0.6.0`, and the images `linkhop-frontend:0.6.0` and `linkhop-backend:0.6.0` exist on GHCR.
