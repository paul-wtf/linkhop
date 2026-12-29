# Moonrise redesign of the frontend

Date: 2026-12-29
Status: design approved, ready for implementation planning

## Why

On a phone the result of a conversion is about 1,400 px tall. The Share
button sits below the last service row, more than a screen down. Each row
leads with a raw URL, the Copy button is 27 px high, and the start page is
an input field on an empty wallpaper. The wallpaper itself, four ridgelines
and a moon, does no work: on a portrait phone the moon is outside the
visible area.

Moonrise gives the wallpaper a job. The ridgelines divide every page into a
sky and a ground. The sky holds what you asked for, the ground holds what
came back. On a result the record behind the cover takes the moon's place,
in the colour of the cover.

## Scope

Frontend only. No API change, no new dependency, no change to routes,
stores, the service worker or the manifest. The Zen design system stays:
Catppuccin Mocha and Latte, JetBrains Mono everywhere, no borders, radii
16/10/8, the mantle frame with concave corners and the 56 px header bar.

## Reference renders

Eight renders of the approved design are in
`assets/2026-12-29-moonrise/`: `phone-result`, `phone-start`,
`desktop-result` and `desktop-start`, each as `-dark.png` and `-light.png`.
Phone is 390 × 844, desktop 1280 × 800, both at 2× scale. Track, cover,
identifiers and recent entries in them are invented.

The renders are the reference for layout and colour. Where this text and a
render disagree, this text wins. The known differences are listed under
"Where the build differs from the renders".

## The scene

Every route renders inside one `Scene`. A scene has two sections.

The sky has the sky colour and ends in a band of four ridgelines. The band
is anchored to the bottom of the sky, so the horizon always sits directly
under the sky's content, at any viewport size.

The ground has the colour of the front ridge and fills the rest of the
viewport height.

Both sections centre their content in one column of at most 800 px. The
header shell uses the same column, so the logo lines up with the content.

### Layers

The scene is one stacking context. Decoration sits below the content by
negative `z-index`: the record and the start-page moon at -2, the ridge
band at -1. Content needs no `z-index` at all. The record therefore dips
behind the first ridge while the cover stays in front of it.

This only works while no element between the record and the scene root
creates its own stacking context. Entry animations go on the cover and the
text block separately, never on a common ancestor.

### Variants

The scene takes a variant that sets the sky's padding and the height of the
ridge band.

| Variant | Used for | Sky top | Sky bottom | Ridge band |
|---|---|---|---|---|
| `start` | empty home page | 28 px | 140 px | 280 px |
| `result` | track, album, artist, and its loading state | 16 px | 28 px | 190 px |
| `plain` | search, batch, playlist, error, setup | 16 px | 48 px | 120 px |

From 860 px viewport width:

| Variant | Sky top | Sky bottom | Ridge band |
|---|---|---|---|
| `start` | 56 px | 76 px | 150 px |
| `result` | 32 px | 56 px | 150 px |
| `plain` | 32 px | 56 px | 150 px |

On a phone the band is tall enough to run behind the title and the
actions, so the cover stands on the first ridge.

### Ridge band

One SVG, `viewBox="0 0 1600 150"`, `preserveAspectRatio="none"`, at least
900 px wide and centred, clipped to the sky. Four closed paths from back to
front:

```
M0 55 L140 24 L300 49 L470 5 L640 44 L820 14 L990 47 L1160 20 L1330 51 L1470 32 L1600 54 L1600 150 L0 150 Z
M0 87 L180 55 L340 80 L520 47 L720 83 L900 55 L1090 88 L1280 62 L1440 87 L1600 67 L1600 150 L0 150 Z
M0 118 L200 88 L380 112 L580 83 L790 117 L1000 91 L1210 118 L1420 95 L1600 114 L1600 150 L0 150 Z
M0 146 L240 126 L460 142 L700 123 L950 144 L1200 126 L1430 142 L1600 131 L1600 150 L0 150 Z
```

All four are opaque. The fixed full-viewport wallpaper goes away.

## Tokens

New layout tokens: `--column: 800px`, `--gutter: 16px` (24 px from 860 px),
`--pad: calc(var(--frame) + var(--gutter))` and
`--shell: calc(var(--column) + 2 * var(--pad))`.

New and changed colour tokens:

| Token | Dark | Light |
|---|---|---|
| `--sky` | `var(--crust)` | `var(--crust)` |
| `--ground` | `var(--ridge-4)` | `var(--ridge-4)` |
| `--ridge-1` to `--ridge-4` | unchanged | `#cfd5e0`, `#d6dbe5`, `#e2e6ed`, `#eff1f5` |
| `--text-soft` | `var(--subtext1)` | `var(--text)` |
| `--placeholder` | `var(--subtext0)` | `var(--text)` |
| `--warning` | unchanged | `#7d5200` |
| `--error` | unchanged | `#b00c30` |
| `--accent-text` | `var(--tint, var(--accent))` | `var(--tint, #0a54e8)` |
| `--disc` | `0.16` | `0.18` |
| `--groove` | `0.22` | `0.3` |
| `--moon-outer`, `--moon-inner` | `0.1`, `0.12` | `0.1`, `0.12` |

### Why the light theme changes

Light ridges used to get darker towards the front. With content on the
ground that puts body text on `#b0b7c7`, where `--text` reaches 3.97:1 and
muted text 3.11:1. The new ridges get lighter towards the front and end in
Latte base. Measured contrast with the new values:

| Text | On | Ratio |
|---|---|---|
| `--text` | sky, ridges 1 to 4, mantle, surface0 | 5.17 to 7.06 |
| `--text-muted` | ground | 5.53 |
| `--warning` `#7d5200` | ground | 6.03 |
| `--error` `#b00c30` | ridge 1, ground | 4.84, 6.31 |
| `--accent-text` `#0a54e8` | sky, mantle | 4.61, 5.01 |

Today's light `--warning` `#df8e1d` reaches 2.31:1 on base, and today's
light `--error` `#d20f39` reaches 3.68:1 on the back ridge. In the dark
theme today's placeholder colour reaches 4.45:1 on surface0, which is why
`--placeholder` exists.

`--text-muted` in the light theme reaches only 4.24:1 on ridge 1 and 4.05:1
on surface0. Secondary text in the sky uses `--text-soft`, and
`--text-muted` is for the ground.

## The tint

A result takes its accent from the cover, as today. `accentFor` keeps the
cover's hue and adjusts lightness until the colour is readable. The tint
now applies to the whole page instead of the card: the result writes
`--tint` on the document root and removes it when it goes away. The logo,
the Convert button, the Open button, focus rings and the record follow it.
`--moon` is no longer used.

Because the tint is now text on the header and the sky, `accentFor`
measures against the hardest surface it appears on: mantle `#181825` in
the dark theme and crust `#dce0e8` in the light theme, both at 4.5:1. A
label in `--accent-contrast` on a tinted button then reaches at least
5.2:1.

A cover without a usable colour, or one whose host sends no CORS headers,
leaves the default accent in place.

## Header

The shell is `--shell` wide with `--pad` on both sides. The settings and
theme buttons are 44 × 44 px circles, and the Setup link is 44 px high.

## Start page

The home page shows the start view while there is no result, search,
batch, playlist, error or request in flight.

Sky, top to bottom:

1. The headline, an `h1`: "Send music to people who use a different app."
   26 px on a phone in a block at least 306 px high, 40 px and at most
   520 px wide from 860 px, with 88 px below it.
2. The moon behind the headline: two circles in `--accent` at
   `--moon-outer` and `--moon-inner`, the inner one two thirds of the
   outer. 208 px wide at `right: -4px; top: 118px` on a phone, 300 px at
   `right: 0; top: -16px` from 860 px. Its lower edge goes behind the
   first ridge.
3. The input bar.
4. A strip with the icon of every service the backend reports, 20 px each,
   16 px apart, 14 px below the input. It is one image for assistive
   technology: "Works with Spotify, Tidal, …".

Ground:

1. The recent conversions as covers, newest first, at most eight. Each is
   a button with the cover, the title in bold and the artists below it,
   both cut with an ellipsis. Choosing one converts it again, with the
   same view transition the history dropdown uses. An entry without a
   cover gets a plain tile in `--surface0`.
   On a phone the covers are 100 px, sit in one row that scrolls sideways
   and bleeds off the right edge, and are lifted by their own height so
   they stand on the horizon with their titles on the ground. From 860 px
   they are 136 px with 30 px between them, the first five are shown, and
   the row is lifted by 44 px.
2. One line that points to the setup page: "Bookmarklet, shortcuts and
   browser search are under Setup."

With an empty history the ground shows only that line.

The history dropdown under the input stays as it is.

The placeholder shrinks to "Paste a link or search", so it is no longer cut
off on a phone, and uses `--placeholder`.

## Result

The card is gone. A result is split over the two sections.

### Sky: the hero

The input bar comes first and keeps the converted URL.

The cover is 140 px on a phone and 220 px from 860 px, radius 10. When the
source has a preview, the whole cover is the play button and carries a
28 px badge in the tint at its lower right corner. The 44 px minimum for
touch targets holds without a larger badge.

The record sits behind the cover and to its right. It is a disc in the
tint at `--disc` opacity, five grooves at 89, 78, 67, 56.5 and 45.7 % of
its radius stroked in the tint at `--groove`, a solid label in the tint at
32.6 % and a hole in the sky colour. One 60° arc on the second groove is
drawn at twice the opacity, so the rotation is visible while the preview
plays. The record is 184 px at `left: 124px; top: -14px` relative to the
cover on a phone, and 260 px at `left: 150px; top: -20px` from 860 px.
Artists and results without artwork get no record, as today.

Title, artists and album follow: on a phone below the cover, from 860 px
beside it, starting 32 px right of the record's edge. The title is an
`h1`, 24 px on a phone and 34 px from 860 px, weight 700. Artists and the
album line use `--text-soft`. The album line reads "on *Album*", with the
album linking to its own conversion when the source gives a URL.

The actions sit under the text, 48 px high, 8 px apart:

- Open: one tinted bar. Its left part is the link "Open in *service*", its
  right part a 44 px copy button for the same link. It appears when a
  preferred service is set and has a match, as today.
- Share: icon and label. Next to an Open bar it is a secondary button on
  `--surface0`. Without one it keeps the accent.

After a short link is created, the share area takes the full width under
the Open bar and shows the link with Copy, QR code and Send, as today.

### Ground: the services

One row per service that has a link: icon in the brand colour, name in
bold, and on the right a 44 px copy button. The row is at least 48 px
high. The icon and name are the link to the service; the URL itself is no
longer printed. The row keeps `data-service-id` and the link keeps the
class `link`.

The source comes first and carries the note "source". The other services
follow in the user's order with the preferred one first, as today. Hidden
services stay hidden.

The preferred service leaves the list when it has an exact match and is
not the source, because the Open bar already carries its link and its copy
button. With an inexact match it stays in the list, so its alternatives
remain reachable.

An inexact match shows the matched title and artists under the name in
`--warning`, cut with an ellipsis. When the backend sent alternatives, a
text button "*n* more" sits before the copy button and opens the existing
list of alternatives below the row. Choosing one changes the row's link.
The Open bar keeps pointing at the first match.

While a service has not answered, its row shows icon, name and a shimmer,
and is marked busy.

Services without a link do not get a row. They are named in one line under
the list: "Not on Qobuz · Bandcamp failed". The line wraps. The error
messages of failed services are the line's tooltip. There is no retry; see
"Out of scope".

Under the list: "Copy all links" as a text button on the left, and ISRC
and UPC as quiet buttons on the right that copy their value.

From 680 px column width the rows run in two columns with 40 px between
them.

### Loading

The skeleton follows the same split: a cover-sized block, two lines and a
48 px bar in the sky, four row-high bars on the ground.

### Shared link page

`/c/<id>` shows the same hero and services without the input bar. The
auto-open countdown sits at the top of the sky. The open count stands at
the end of the ground.

## Other views

Search results, batch results, playlists and errors render on the ground
of a `plain` scene with the input bar alone in the sky. They keep their
content and behaviour and lose their card: no `--base` background, no
shadow, no outer padding. The setup page puts its back link and heading in
the sky and its blocks on the ground, and the blocks lose their card in
the same way.

## Text

New and changed strings, English and German:

| Key | English | German |
|---|---|---|
| `input_placeholder` | Paste a link or search | Link einfügen oder suchen |
| `album` | on | auf |
| `copy_formatted` | Copy all links | Alle Links kopieren |
| `start_headline` | Send music to people who use a different app. | Schick Musik an Leute, die eine andere App nutzen. |
| `start_setup_hint` | Bookmarklet, shortcuts and browser search are under {setup}. | Bookmarklet, Kurzbefehle und Browser-Suche stehen unter {setup}. |
| `works_with` | Works with {names} | Funktioniert mit {names} |
| `copy_service_link` | Copy {name} link | {name}-Link kopieren |
| `fold_not_on` | Not on {names} | Nicht bei {names} |
| `fold_failed` | {names} failed | {names} fehlgeschlagen |
| `more_matches` | {n} more | {n} weitere |

`copy_link` and `not_found` are no longer used and are removed.

## Accessibility

- Every control is at least 44 × 44 px.
- Body text reaches 4.5:1 on every surface it sits on, in both themes.
- Copy buttons are icon-only. Each names its service ("Copy Tidal link"),
  and its accessible name changes to "Copied" or "Failed" for 1.5 s after
  a press.
- Ridges, moon, record and the play badge are hidden from assistive
  technology.
- The record's rotation and all entry animations stop under
  `prefers-reduced-motion`, through the existing global rule.

## Where the build differs from the renders

- The renders show a Retry link in the line of unmatched services. It is
  not built.
- The renders' setup line reads "Share sheet, bookmarklet and shortcuts".
  The setup page has no share-sheet section, so the line names what is
  there.
- The renders place the logo 16 px from the edge on a phone. The build
  aligns it with the content at 26 px.
- The renders draw service icons as coloured tiles. The build keeps the
  existing single-colour glyphs in brand colours.
- The "*n* more" control is drawn inline after the matched title. The
  build puts it in its own cell before the copy button, because a button
  cannot sit inside the row's link.
- The record's brighter arc is not in the renders.

## Directions that were not chosen

Three directions were drawn for the phone result and start page.

"Tidy" kept the card and the fixed wallpaper and only reordered the
result: actions above the list, one tap target per row, unmatched services
folded into a line. Moonrise takes all three of those changes and adds the
scene. Tidy was the fallback if the scene had not worked in the light
theme.

"One answer" laid the result out by who is looking: the sender gets a
short link to copy, the recipient is asked once where they listen. It
needs a short link for every conversion, while today one is created only
on Share, and it changes what the product does more than how it looks. It
stays a possible later step.

Within Moonrise, two things were decided while drawing the desktop and
light versions. The ridges became part of the scene instead of a fixed
background, because a fixed horizon ends up behind the service list on a
short viewport and above the cover on a tall one. And the light ridges
were reversed instead of darkening the text, because the Latte text
colours are fixed by the palette.

## Out of scope

- Retry for failed services. The backend stores a finished conversion in
  its cache together with the failed targets, so asking again returns the
  same failure until the entry expires. A retry needs a backend change
  first.
- A hero in the sky for playlists and batches.
- A short link for every conversion, or a view for recipients that asks
  where they listen.
- Changes to the history dropdown, the settings panel and the content of
  the setup page.
