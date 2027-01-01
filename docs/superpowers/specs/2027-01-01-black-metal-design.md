# Black Metal colors for linkhop

Date: 2027-01-01
Status: approved 2027-01-01

## Why

linkhop, tidalwave and paul.wtf share one look: ridgelines, a moon, JetBrains
Mono, a frame with concave corners. Until now they also shared Catppuccin.
Paul's desktop has moved to Black Metal (Bathory), and the three sites follow.

All three get the same rule: **only what gives light has a color.** In linkhop
that is the cover. The start page is black and grey. Once a song is found, its
cover colors the record, the play button and the logo, as it already does
today. Without the blue around it, that color is the only one on the page.

## Goals

- The dark theme uses Black Metal, the light theme a neutral grey counterpart.
- Text has a contrast of at least 4.5:1, parts of a graphic at least 3:1, in
  both themes.
- Every hover, selected and pressed state can still be seen.

## Non-goals

- No change to layout, type, spacing, radii, routes, stores or the backend,
  except for the colors of the Discord embed (`#C1C1C1`) and the link preview
  image, which takes the dark values.
- The theme switch keeps its three settings and its storage key
  (`linkhop:theme`, auto/dark/light).
- Service logos keep their brand colors.
- No exception for grey covers. They give a grey record.

It would be a failure if the page looked switched off: a button nobody
recognizes as one, or a hover that does nothing.

## Approaches

| | What | Cost |
|---|---|---|
| **A (chosen by Paul)** | All three sites change, dark and light | linkhop loses its blue as a mark of its own |
| B | Only the homepage changes | The family falls apart, and the homepage shows blue and mauve previews in black windows |
| C | Black Metal as an extra theme everywhere | Three palettes to maintain, and few visitors would see it |

## Colors

All in `frontend/src/lib/theme/tokens.css`. Token names stay.

| Token | Dark | Light |
|---|---|---|
| `--crust`, `--mantle` | `#000000` | `#d6d6d6` |
| `--base` | `#121212` | `#ececec` |
| `--surface0` | `#222222` | `#c4c4c4` |
| `--surface1` | `#333333` | `#b0b0b0` |
| `--overlay0` (decoration only) | `#444444` | `#8c8c8c` |
| `--overlay2` | `#999999` | `#5a5a5a` |
| `--subtext0` | `#999999` | `#4a4a4a` |
| `--subtext1` | `#aaaaaa` | `#3c3c3c` |
| `--text` | `#c1c1c1` | `#121212` |
| `--accent` | `#c1c1c1` | `#121212` |
| `--accent-text` | `var(--tint, var(--accent))` | `var(--tint, var(--accent))` |
| `--accent-contrast` | `var(--crust)` | `var(--base)` |
| `--success` | `#5f8787` | `#2a5555` |
| `--warning` | `#fbcb97` | `#5e4300` |
| `--error` | `#e78a53` | `#7a340a` |
| `--placeholder` | `var(--subtext0)` | `var(--subtext1)` |
| `--sky` | `var(--crust)` | `var(--crust)` |
| `--ridge-1` to `--ridge-4` | `#1c1c1c` `#141414` `#0b0b0b` `#000000` | `#bdbdbd` `#c9c9c9` `#dadada` `#e6e6e6` |
| `--disc` | 0.16 | 0.12 |
| `--shadow-card` | `0 0 0 1px var(--surface1)` | `0 0 0 1px var(--surface1)` |

Tokens that are not listed keep their value. A shadow cannot be seen on black,
so floating menus get a thin edge instead. The grey controls on the ridges (input
bar, quiet share button, short link and the buttons beside it) get the same edge,
because `--surface0` on the back ridge is only 1.07:1 in dark and 1.08:1 in
light. For the same reason the skeleton of the cover block starts at
`--surface1` in both themes.

Lowest contrast of the critical text colors on the surfaces they stand on: dark
`#999999` on `#222222` 5.6, `#e78a53` on `#222222` 6.2. Light `#3c3c3c` on
`#c4c4c4` 6.3, `#7a340a` on the back ridge `#bdbdbd` 4.8.

## States that today differ only by color

The accent is now the same color as the text, so a hover that turns text into
the accent changes nothing until a cover is there. Text links underline on
hover instead, which is what the secondary buttons already do
(`text-underline-offset: 3px`):

- `ServiceRow.svelte`, the service name
- `ResultServices.svelte`, the button
- `AutoOpen.svelte`, the button
- `routes/setup/+page.svelte`, `.back`

`.copy-all` in `ResultServices.svelte` is underlined already. Its line gets
2 px thick on hover.

Hover that also changes the background (theme switch, preferences) already
works. So does the icon in the input bar, which goes from muted to text.

Filled buttons brighten on hover with `brightness(1.12)`. Nobody sees that on
`#121212`, nor on the `#222222` of the share button. No single filter works for
black, grey and every cover color, so these buttons get a ring instead: 2 px
`--accent-text`, 2 px away, the same ring they show on keyboard focus. paul.wtf
treats hover and focus alike too. This replaces the four `brightness(1.12)` in
`InputBar`, `ResultHero` (twice) and `ShareButton`. A hovered recent cover gets
the same ring, and around the play badge the 2 px between badge and ring are
filled with `--bg`, so that cover artwork cannot swallow the ring.

A pressed filled button drops to 80 % opacity, since a brightness filter turns
`#121212` into `#111111`, which nobody can see.

On black, `--mantle` is the color of the ground. The `pre` blocks on the setup
page and the menu of other matches therefore use `--surface0`, and the hovered
or selected entry in that menu uses `--surface1`.

## Cover color

`coverColor.ts` darkens or lightens the cover color until it reaches 4.5:1
against the hardest surface. Those two constants change:

- dark: `#121212`, renamed from `MOCHA_MANTLE` to `DARK_SURFACE`
- light: `#d6d6d6`, renamed from `LATTE_CRUST` to `LIGHT_SURFACE`

The light one is needed. With today's constant the worst hue reaches only 4.1:1
on the new ground. The algorithm stays.

## Outside the tokens

- `src/app.html`: `theme-color` becomes `#000000` and `#d6d6d6`. The dark one
  also gets `media="(prefers-color-scheme: dark)"`. Without it a browser takes
  the first tag in every case, so the light one has never been used.
- `static/manifest.webmanifest`: `background_color` and `theme_color` become
  `#000000`.
- `static/favicon.svg` and `scripts/generate-icons.mjs`: `#c1c1c1` tile with
  `#000000` letters. The three PNG icons are generated again with the script.
- `ShareButton.svelte`: the QR code becomes `#000000` on `#ececec`, in both
  themes as before, because scanners read inverted codes badly.
- `Skeleton.svelte` and the head of `tokens.css`: comments that name Catppuccin.
- `README.md`: the line about the Catppuccin theme.

## Error cases

- No cover, a grey cover, or a host without CORS headers: no tint, and the page
  stays grey. That is the intended look.
- An installed app keeps its old icon until the browser fetches the manifest
  again. Nothing to do.

## Tests

- `coverColor.test.ts`: new surfaces (`#121212`, `#d6d6d6`) and label colors
  (`#000000`, `#ececec`). With the old constant the light case has to fail.
- `tokens.test.ts` already checks a list of text and surface pairs in both
  themes. It has to pass, and gains `--text-muted` on `--surface0`.
- `tests/e2e/moonrise.spec.ts` already measures contrast and runs axe. It has to
  pass unchanged.
- A new e2e test compares a service name and the filled buttons before and during
  hover, with and without a cover color, in both themes, and expects the line or
  the ring.
- Looked at in a real browser: start page, result, search, error and setup, each
  dark and light, at 390 and 1280 px.

## Order

linkhop comes first, since it is the smallest change and tries out the values.
tidalwave follows, then paul.wtf. Each repo gets one pull request.

## Left to the builder

How commits are split.
