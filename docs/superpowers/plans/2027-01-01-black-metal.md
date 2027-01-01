# Black Metal colors for linkhop: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** linkhop is black and grey in dark, neutral grey in light, and the cover is the only thing that brings color.

**Architecture:** The palette lives in `tokens.css`, so most of the change is values. States that were visible only through the accent color get an underline or a ring. The cover tint keeps its algorithm and measures against the new surfaces.

**Tech Stack:** SvelteKit 3, Svelte 5, CSS custom properties, vitest, Playwright with axe

**Spec:** `docs/superpowers/specs/2027-01-01-black-metal-design.md`

## Global Constraints

- All paths are relative to `frontend/` unless they start with `../`. All commands run in `frontend/`.
- Branch `feat/black-metal`. No change to layout, routes, stores or the backend, and no new dependency.
- Text has at least 4.5:1, parts of a graphic at least 3:1, in both themes.
- Service logos keep their brand colors. The theme switch keeps `linkhop:theme` with auto/dark/light.
- No comments that retell the code. New comments are English.
- Conventional Commits, signed. No tool or AI attribution anywhere.

## Local setup

`pnpm install --frozen-lockfile` once. The e2e specs in `moonrise.spec.ts` mock the API, so a dev server is enough:

```bash
pnpm vite dev --port 4342 --strictPort &
E2E_BASE_URL=http://localhost:4342 E2E_CHROMIUM="$CHROME_PATH" pnpm test:e2e moonrise
```

`smoke.spec.ts` needs the real backend and runs in CI. Before Task 1, run `pnpm test`, `pnpm check` and the e2e command once and write down the result, so an old failure is not mistaken for a new one.

## Review Focus

1. Hovering the share button while the open bar is beside it: it is grey, not accent, and still has to show a ring. (Task 2)
2. A cover with a very dark or very pale hue in light: the button label stays at 4.5:1. (Task 1)
3. No cover at all: every button and link still reacts to hover. (Task 2)
4. The system is light and the browser asks for a theme color: it gets the light one. (Task 1)
5. An error message on the back ridge in light: readable. (Task 1)

---

### Task 1: Palette and cover color

**Files:**
- Modify: `src/lib/theme/tokens.css:1-145`, `src/lib/coverColor.ts:6-9,91-107`, `src/app.html:11-12`
- Test: `src/lib/theme/tokens.test.ts`, `src/lib/coverColor.test.ts:41-60`

**Interfaces:**
- Produces: the token values from the spec. No new token names. `coverColor.ts` keeps all its exports.

- [ ] **Step 1: Write the failing tests**

In `tokens.test.ts`, extend the pair list and add two tests:

```ts
  ['--text-muted', ['--ground', '--mantle', '--surface0']],
```

```ts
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
```

In `coverColor.test.ts`, the `accentFor` test measures against `#121212` and `#d6d6d6` as surfaces and `#000000` and `#ececec` as labels.

- [ ] **Step 2: Run them and see them fail**

Run: `pnpm vitest run src/lib/theme src/lib/coverColor.test.ts`
Expected: FAIL in "has a neutral palette", in the theme-color test, and in `accentFor` for light with a ratio near 4.1.

- [ ] **Step 3: Change the values**

- `tokens.css`: the full table under "Colors" in the spec, for both blocks. Tokens that are not in the table stay. Rewrite the head of the file in English: it names Black Metal (Bathory), the rule "only the cover has a color", and why the aliases exist. Rewrite the comment above `--text-muted` in light, which quotes Latte numbers.
- `coverColor.ts`: `MOCHA_MANTLE` becomes `DARK_SURFACE` (`#121212`), `LATTE_CRUST` becomes `LIGHT_SURFACE` (`#d6d6d6`).
- `app.html`: `#000000` with `media="(prefers-color-scheme: dark)"`, `#d6d6d6` with the light one.

- [ ] **Step 4: Run all unit tests and the type check**

Run: `pnpm test && pnpm check`
Expected: PASS, 0 errors.

- [ ] **Step 5: Run the e2e spec**

Run: the e2e command from "Local setup"
Expected: PASS. axe and the hover contrast checks run in both themes.

- [ ] **Step 6: Commit**

```bash
git add src/lib/theme src/lib/coverColor.ts src/lib/coverColor.test.ts src/app.html
git commit -m "feat(theme): switch to the Black Metal palette"
```

### Task 2: Hover that can be seen

**Files:**
- Modify: `src/lib/components/ServiceRow.svelte:183`, `ResultServices.svelte:172`, `AutoOpen.svelte:71`, `InputBar.svelte:119-121`, `ResultHero.svelte:230-232,290`, `ShareButton.svelte:174-177` (all in `src/lib/components/`), `src/routes/setup/+page.svelte:120`
- Test: `tests/e2e/moonrise.spec.ts`

**Interfaces:**
- Consumes: the palette from Task 1.

- [ ] **Step 1: Write the failing e2e test**

Inside the existing loop over both themes, on the desktop size. Use `mockApi`, `result` and `seed` as the neighboring tests do, once with `COVER` and once with a result without a cover:

```ts
const ring = (el: Locator) =>
  el.evaluate((node) => {
    const { outlineStyle, outlineWidth, outlineOffset } = getComputedStyle(node);
    return [outlineStyle, outlineWidth, outlineOffset];
  });
```

Test name: `` `hover shows on buttons and links, ${withCover ? 'with' : 'without'} a cover` ``. Assertions:

- the go button, `.open`, and the share button beside it: `ring` is not `['solid', '2px', '2px']` before hover and equals it during hover
- `.badge`: the same while its cover is hovered
- a `.service-name`: `text-decoration-line` is `none` before and `underline` during hover of its link
- `.copy-all`: `text-decoration-thickness` is `2px` during hover
- the three rings have the color of `--accent-text`

- [ ] **Step 2: Run it and see it fail**

Run: the e2e command with `-g "hover shows"`
Expected: FAIL, the outline style is `none`.

- [ ] **Step 3: Implement**

- Filled buttons (`.go`, `.badge` on `.cover:hover`, `.open`, `.primary`): replace `filter: brightness(1.12)` with `outline: 2px solid var(--accent-text); outline-offset: 2px;`. Keep the `:disabled` guards and the `:active` rules. Where `transition: filter` no longer serves anything, remove it.
- Text (`.link:hover .service-name`, the buttons in `ResultServices` and `AutoOpen`, `.back`): add `text-decoration: underline; text-underline-offset: 3px;` on hover.
- `.copy-all:hover`: `text-decoration-thickness: 2px`.

- [ ] **Step 4: Run unit and e2e tests**

Run: `pnpm test && pnpm check`, then the e2e command without a filter
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add src tests
git commit -m "feat(theme): show hover with a ring or an underline"
```

### Task 3: Icons, manifest and QR code

**Files:**
- Modify: `static/favicon.svg`, `static/manifest.webmanifest`, `scripts/generate-icons.mjs:31`, `static/icon-192.png`, `static/icon-512.png`, `static/icon-maskable-512.png`, `src/lib/components/ShareButton.svelte:227-228`, `src/lib/components/Skeleton.svelte` (comment), `../README.md:57`

- [ ] **Step 1: Change the colors**

- Favicon and icon script: tile `#c1c1c1`, letters `#000000`.
- Manifest: `background_color` and `theme_color` `#000000`.
- QR code: `background: #ececec; fill: #000000;`.
- README: "**Black Metal** in dark, neutral grey in light, with `prefers-color-scheme` auto-detect and a manual toggle; the cover brings the color".

- [ ] **Step 2: Generate the PNG icons**

Run: `BROWSER_BIN="$CHROME_PATH" node scripts/generate-icons.mjs`
Expected: three changed files. Open all three: grey tile, black "lh", transparent corners on the first two, full square on the maskable one.

- [ ] **Step 3: Check that nothing of the old palette is left**

Run:

```bash
git grep -niE 'catppuccin|mocha|latte|#(11111b|181825|1e1e2e|89b4fa|e6e9ef|eff1f5|dce0e8|1e66f5)' -- . ../README.md ':!*.lock' ':!pnpm-lock.yaml'
```

Expected: no output.

- [ ] **Step 4: Build and commit**

Run: `pnpm build`
Expected: success.

```bash
git add static scripts src ../README.md
git commit -m "feat(theme): match icons, manifest and QR code"
```

### Task 4: Look at the result

- [ ] **Step 1: Take screenshots with the dev server and the mocks from `tests/e2e/fixtures.ts`**

Start page, result with a colorful cover, result with a grey cover, search, error and setup, each dark and light, at 390 and 1280 px. The script is throwaway and stays out of the repo.

- [ ] **Step 2: Check each picture**

Buttons look like buttons, the ridge can be told from the sky, the record has the color of the cover, and floating menus have an edge. Fix what does not hold and run the tests of the task it belongs to again.

- [ ] **Step 3: Run everything once more**

Run: `pnpm test && pnpm check && pnpm build`, then the e2e command
Expected: PASS.
