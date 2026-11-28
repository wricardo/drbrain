# Styling

The suite shares one design system — one set of tokens and components — with each
game re-colouring it from its own artwork, in light and dark. Tailwind utilities
handle local layout. This document is the reference for the mechanics and the
exact values. The source of truth is always the CSS:

| file | owns |
|---|---|
| [`web/packages/ui/src/tokens.css`](../web/packages/ui/src/tokens.css) | `--db-*` design tokens, per-game accents and brand, `.db-*` component classes |
| [`web/src/app.css`](../web/src/app.css) | Tailwind import order, page canvas, focus ring, suite layout (`suite-main`, `game-landing`) |
| [`web/src/lib/dark.css`](../web/src/lib/dark.css) | the suite dark base: Tailwind step remap for every game |
| [`web/src/lib/<game>/app.css`](../web/src/lib/motor/app.css) | that game's ramps (light **and** dark), board/component palette |
| [`web/src/app.html`](../web/src/app.html) | theme pre-paint script, `theme-color` meta, dark canvas |

If this document and the CSS disagree, the CSS wins — then fix one of them.

## Tokens

Every colour decision goes through a token or a Tailwind utility. No raw hex in
a component.

### Surfaces, ink, and lines

| token | light | dark |
|---|---|---|
| `--db-page` | `#f7f7fc` | `#0e0f24` |
| `--db-surface` | `#fff` | `#171936` |
| `--db-ink` | `#191735` | `#eef2ff` |
| `--db-muted` | `#575670` | `#b4bcdc` |
| `--db-line` | `#deddec` | `#343a66` |
| `--db-control` | `#8b88a2` | `#7a81a9` |
| `--db-brand` | `#5038c8` | `#bcb2ff` |
| `--db-brand-hover` | `#3e27ad` | `#d5cdff` |
| `--db-tint` | `#eeebff` | `#29234f` |
| `--db-focus` | `#603fda` | `#baadff` |
| `--db-danger` | `#a62448` | `#ffadc0` |
| `--db-success` | `#146444` | `#91e5c2` |
| `--db-solid` | `#5038c8` | per game¹ |
| `--db-solid-hover` | `#3e27ad` | per game¹ |
| `--db-solid-ink` | `#fff` | per game¹ |

¹ `.dark` in `lib/dark.css` sets no `--db-solid*`; each game re-points them in
its own dark palette, because a dark brand is a light tint that cannot carry
white text (see [Per-game dark palette](#per-game-dark-palette)). Only Motor
also overrides `--db-danger`/`--db-success` for dark; the other four reuse the
suite values above.

Meaning, not decoration:

- `--db-page` canvas, `--db-surface` cards/dialogs/nav, `--db-line` separation,
  `--db-control` visible interactive boundaries.
- `--db-brand` is the **suite** action colour (primary buttons, prose links).
  `--db-tint` is its wash.
- `--db-accent` / `--db-accent-wash` are the **game's** colour: game name in the
  nav strip, selected tab, `.db-kicker`, the hero's italic line. Never use the
  accent for a destructive or success action.
- `--db-danger` and `--db-success` are feedback only.

### Shape, space, type

| token | value |
|---|---|
| `--db-radius` | `14px` |
| `--db-radius-lg` | `22px` (hero, dialogs) |
| `--db-shadow` | `0 2px 4px #23204a06, 0 10px 32px #23204a09` |
| `--db-shadow-raised` | `0 12px 36px #23204a1c` (menus, dialogs only) |
| `--db-space` | `clamp(16px, 4vw, 48px)` |
| `--db-content` | `1320px` |
| `--db-title` | `clamp(2.25rem, 4.2vw, 4.25rem)` |
| `--db-motion` | `160ms ease-out` (forced to `0ms` under reduced motion) |
| `--db-sans` | `system-ui, -apple-system, 'Segoe UI', sans-serif` |
| `--db-serif` | `Georgia, 'Times New Roman', serif` — hero italic only |

### Per-game accent

Each game owns one hue, sampled from its artwork in `web/static/art/<game>.webp`.
The **light** half lives in `tokens.css`; the **dark** half lives in that game's
own `lib/<game>/app.css`, because it has to sit next to the game's dark ramp.

Light palette, in `tokens.css` on `[data-game='<id>']`:

| game | art source | accent | accent wash | brand | brand hover | tint | focus | solid | solid hover |
|---|---|---|---|---|---|---|---|---|---|
| mazes | violet maze, golden route | `#5537c1` | `#ede7ff` | `#5537c1` | `#45279f` | `#ede7ff` | `#6b46d8` | `#5537c1` | `#45279f` |
| motor | green robot, mint board | `#14634f` | `#e1f3ec` | `#14634f` | `#105043` | `#e1f3ec` | `#14634f` | `#14634f` | `#105043` |
| tesla | terracotta desert, white car | `#962d26` | `#fbeae5` | `#962d26` | `#7a231d` | `#fbeae5` | `#b23a31` | `#962d26` | `#7a231d` |
| delivery | blue city, yellow van | `#234d9e` | `#e7eeff` | `#234d9e` | `#1c3f82` | `#e7eeff` | `#2f60bd` | `#234d9e` | `#1c3f82` |
| music | orange-gold score | `#79490b` | `#faf0db` | `#79490b` | `#623a08` | `#faf0db` | `#96590e` | `#79490b` | `#623a08` |

In light, `brand` and `solid` happen to equal the accent, but they are separate
tokens on purpose — in dark they diverge.

Because every game re-points `--db-brand`, `--db-tint` and `--db-focus` as well
as the accent, the shared chrome follows the game: the header brand dot, prose
links, quiet-button text, the nav highlight and `.db-kicker` are all the game's
hue, not the collection indigo.

### Per-game dark palette

Each game re-points the full surface set in its own file, under both selectors
(see [Scope](#scope-both-the-wrapper-and-html)):

| token | mazes | motor | tesla | delivery | music |
|---|---|---|---|---|---|
| `--db-page` | `#0d0a1a` | `#0c1512` | `#14100e` | `#0b1220` | `#14100a` |
| `--db-surface` | `#15112b` | `#131f1b` | `#1d1815` | `#111a2b` | `#1e1811` |
| `--db-ink` | `#ece7fb` | `#e8f7f0` | `#f6ece5` | `#e8f0fc` | `#f6ecdc` |
| `--db-muted` | `#b0a6cc` | `#a9c6ba` | `#c4b0a5` | `#a7b8d4` | `#c8b49a` |
| `--db-line` | `#2f2752` | `#26403a` | `#3b302a` | `#24334c` | `#3a2f22` |
| `--db-control` | `#7d70a3` | `#6f938a` | `#8d7a6e` | `#6b81a3` | `#8d7a61` |
| `--db-accent` | `#b492ec` | `#98e2c9` | `#e8836b` | `#7cb0f5` | `#e5aa60` |
| `--db-accent-wash` | `#2a2158` | `#1c3e3a` | `#3a211b` | `#16273f` | `#33260f` |
| `--db-brand` | `#b492ec` | `#98e2c9` | `#e8836b` | `#7cb0f5` | `#e5aa60` |
| `--db-brand-hover` | `#c9aef5` | `#b7efdb` | `#f09b86` | `#a3c8f8` | `#efc286` |
| `--db-tint` | `#2a2158` | `#1c3e3a` | `#3a211b` | `#16273f` | `#33260f` |
| `--db-focus` | `#b492ec` | `#98e2c9` | `#e8836b` | `#7cb0f5` | `#e5aa60` |
| `--db-solid` | `#5537c1` | `#1f7a5b` | `#962d26` | `#234d9e` | `#79490b` |
| `--db-solid-hover` | `#6446d4` | `#24896a` | `#ac392f` | `#2c5fbc` | `#8f580e` |
| `--db-solid-ink` | `#fff` | `#f2fbf7` | `#fff` | `#fff` | `#fff` |

The pattern: **dark accents are the light tints, dark solids stay the light
accents.** A game's dark accent has to pass as *text* on its dark surface (hence
light), while its solid button fill still has to carry white text (hence dark).
Motor is the only game whose dark accent is a different hue family — mint
`#98e2c9` — which is why its `--db-solid` drops to `#1f7a5b`.

Measured against each game's own `--db-surface`, all five dark palettes clear
WCAG AA: ink ≥ 15:1, muted ≥ 8:1, accent ≥ 6.6:1.

## Component classes

Prefer these over hand-rolled equivalents. Each is defined once in `tokens.css`
or `app.css`; do not restate their properties locally.

| class | use |
|---|---|
| `.db-container` | content width + fluid gutters; every page section |
| `.db-panel` | grouped surface: border, radius, surface fill, shallow shadow |
| `.db-button` | action; `data-variant="secondary"` / `"quiet"` for lower priority |
| `.db-input` | text field; `aria-invalid="true"` borders with danger |
| `.db-heading` | fluid display heading |
| `.db-kicker` | small uppercase game/context label, accent coloured |
| `.db-text-link` | link inside prose |
| `.db-avatar` | round initials chip |
| `.db-lift` | hover transition for cards that respond |
| `.game-landing` | landing page spacing; its primary button takes `--db-accent` |

Wrap in the component when one exists: `Button`, `Card`, `Input`, `Modal`,
`Toast`, `Hero`, `GameNav`, `Header`, `Footer`, `EmptyState`, `Skeleton`,
`ConnectionBadge`, `GameCard`, `AiPromptCard` from `@drbrain/ui/components/*`.

**Shared components must not hardcode a game hue.** Those that vary per game take
a `tone` prop whose **default is `'accent'`**, which reads
`--db-accent`/`--db-accent-wash` (and `--db-solid` for fills). `'tesla'` is the
only named tone, because Tesla speaks its own monochrome language. This is why
`AiPromptCard`, `ConnectionBadge` and `ShortcutsDialog` have no `indigo-*`: a
game added later is themed for free, and no game can fall back to the collection
indigo. Never add a `tone` branch that returns a Tailwind colour family unless
the game genuinely cannot express itself with the accent tokens.

`.db-button` fills with `--db-solid` / `--db-solid-hover` and writes
`--db-solid-ink` on top, not `--db-brand`: in dark each game's brand is a light
tint (fine as text, useless as a fill behind white text), so the solid fill is a
separate, darker token. Every game re-points the three together.

## Tailwind colour steps

The UI is written in Tailwind utilities (`bg-indigo-50`, `text-indigo-950`,
`border-emerald-400`). One rule makes the palettes predictable:

> **50–300 are washes and borders. 400–700 are solid fills. 800–950 are ink.**

That rule is why a game can be re-coloured by re-pointing a ramp instead of
editing every class (see below), and it is why dark mode remaps only some
steps — 400–700 keeps its light values so buttons and progress bars still read
on dark.

Follow it in new code: a fill that carries text uses 400–700; text uses
800–950; a tint behind text uses 50–300.

## Re-pointing a ramp

Every game's screens — including the shared `@drbrain/ui` components — are
written in Tailwind step utilities. A game gets its hue by **re-pointing those
ramps inside its own scope** instead of editing hundreds of class names. Mazes
and Motor both do this:

```css
/* web/src/lib/motor/app.css — Motor is green */
[data-game='motor'] {
  --color-indigo-50: #eef7f3;
  /* … 100–500 … */
  --color-indigo-600: #14634f;
  --color-indigo-950: #062a23;
}

/* web/src/lib/mazes/app.css — Mazes is violet */
[data-game='mazes'] { --color-indigo-600: #5537c1; /* … */ }
```

Because Tailwind emits `background-color: var(--color-indigo-50)`, every
existing utility in that subtree becomes the game's hue. Use this technique to
give a game a colour:

1. Sample the hue from the game's artwork, then build an 11-step ramp honouring
   the 50–300 / 400–700 / 800–950 rule.
2. Declare it on `[data-game='<id>']` in the game's own CSS file, never globally.
3. Add a dark block (`.dark[data-game='<id>'], .dark [data-game='<id>']`) that
   re-points the same ramp, the `--db-*` surface tokens, and the `--board-*`
   palette in that game's hue. A game with no dark block falls back to the suite
   indigo, which looks like another game's theme — so the block is not optional.
4. Leave the other games' ramps alone — suite indigo is the collection default.

Tesla is the exception: its screens use literal hexes
(`text-[#393c41]`, `border-[#e8e8e8]`) rather than a ramp, so
`lib/tesla/app.css` overrides those arbitrary-value classes for dark instead.

#### Scope: both the wrapper and `<html>`

`[data-game]` sits on the game layout's wrapper div (`suite-game`) **and** on
`<html>` while a game route is open. The root layout
(`web/src/routes/+layout.svelte`) sets it from `current` in an `$effect`, so it
survives client-side navigation between games.

Two copies are needed because the header and footer render *outside* the game
wrapper. Every game's dark block therefore lists both selectors — the compound
one matches `<html>`, which carries `dark` and `data-game` together:

```css
.dark[data-game='motor'],      /* <html> carries both */
.dark [data-game='motor'] {    /* the wrapper div */
```

Omitting the compound selector leaves the shared header and footer in suite
indigo while the game page is themed — a split-brain visible on any game whose
hue is not indigo.

Rules of thumb:

- Re-point a **whole ramp** only when a game owns the surface. Otherwise change
  the specific classes.
- Keep semantically warm/hot colours meaningful: `rose` stays destruction,
  `amber` stays warnings, and the cookie treat stays orange in every game.
- When a tile family no longer matches the game hue, change the utility at the
  source (`instructions.ts`, `recursion.ts`, tile maps) rather than adding a
  third ramp.
- Any `--board-*` (or other component palette) block belongs inside
  `[data-game='<id>']`. An unscoped `:root` or `.dark` block paints every
  game's board — the bug that made Mazes' board render Motor's green.

## Dark mode

**Dark mode is suite-wide.** The pre-paint script in `src/app.html` applies
`dark` to `<html>` from `localStorage['drbrain-motor-programming.theme']` or the
OS setting, on every route, before first paint. `web/src/lib/motor/theme.ts`
holds the same logic for runtime and `theme.test.ts` runs the inline script
against it — **change both together.**

Each game then supplies its own dark palette; without one it keeps suite indigo.

| file | supplies on dark |
|---|---|
| `web/src/lib/dark.css` | the suite base: Tailwind step remap for `indigo`/`slate`, `.bg-white`, text-step fixes, form controls |
| `web/src/lib/<game>/app.css` | that game's `--db-*` surfaces + `--db-solid*`, its ramp remap, and any `--board-*`/component palette |
| `web/packages/ui/src/tokens.css` | `.db-*` component classes and **light** accents only; its one dark block is Motor's `--db-*` surfaces |

The five game files and `dark.css` all contribute; `tokens.css` does not hold a
per-game dark palette (Motor's lives in `tokens.css` because it predates the
split — treat it as the exception, not the pattern).

Load order matters: `app.css` imports every game file first and `lib/dark.css`
last, so a game's scoped block (equal specificity, later in the cascade) wins
over the suite base. Keep the game file before `dark.css` in the import list.

| mechanism | effect |
|---|---|
| `.dark { --color-indigo-*: …; --color-slate-*: … }` | the shared step remap for all surfaces and text |
| `.dark [data-game='x'] { … }` | that game's own surfaces and ramp |
| `.dark .text-indigo-600 { … }` | a step used as both text and fill needs an explicit text value |
| `.dark .bg-white { background: … }` | white surfaces become the card colour |
| `.dark input, select, textarea` | native widgets get a dark field |

- Native controls, `color-scheme`, and the `theme-color` meta must all follow the
  resolved theme (`applyTheme` does this).
- Never add a dark rule that only works because of declaration order alone. Match
  or exceed the specificity of what you override, and put the block last within
  its file.

### Adding a game theme

A new game needs both halves; a light-only block means its dark mode silently
inherits suite indigo.

1. Sample the hue from `web/static/art/<game>.webp`.
2. **Light, in `tokens.css`** — one block on `[data-game='<id>']` setting
   `--db-accent`, `--db-accent-wash`, `--db-brand`, `--db-brand-hover`,
   `--db-tint`, `--db-focus`, `--db-solid`, `--db-solid-hover`.
3. **Light ramp, in `lib/<game>/app.css`** — re-point the Tailwind families the
   screens use (`indigo`, plus `amber`/`stone` for Music, `gray` for Tesla) with
   the 50–300 / 400–700 / 800–950 rule.
4. **Dark, in the same `lib/<game>/app.css`** — one block listing both
   `.dark[data-game='<id>'], .dark [data-game='<id>']` and setting the full
   surface set from the [dark palette table](#per-game-dark-palette), the dark
   ramp, and any `--board-*`/component palette. Follow the dark rule: accent =
   light tint, solid = light accent.
5. **Literal-hex screens** — if the screens use arbitrary values rather than a
   ramp (Tesla: `text-[#393c41]`, `border-[#e8e8e8]`), override those utilities
   in the dark block instead of adding a ramp.
6. **Import order** — the game's file must be imported in `web/src/app.css`
   *before* `lib/dark.css`.
7. **Verify** both themes at 1440 px and 390 px, sample computed values, and
   navigate to every other game to confirm nothing bled across scopes.

## Gameplay palettes

Board and in-game colours carry meaning; keep that meaning stable and always
pair colour with a shape, glyph, or text so it is not the only cue.

Motor and Mazes keep their board vocabulary in `--board-*` custom properties
(`lib/<game>/app.css`), one light block and one dark block, both scoped inside
`[data-game='<id>']`:
`tile-a`/`tile-b`, `trail`, `rock`, `robot`, `conveyor`, `mirror`, `portal`,
`lock-a|b|c` (+ `-ink`), `door-*`. A key and the door it opens share a lock tone
(`lib/motor/tiles.ts`). Add a new board element by adding a `--board-*` pair to
both blocks, never a raw colour in the SVG. Mazes' board follows the same
pattern (`--board-wall`, `--board-wall-shine|edge`, `--board-tile-a|b`,
`--board-start` + `-ink`, `--board-up|down`, `--board-miner` + `-outline`,
`--board-trail` + `-opacity`, `--board-bump`), so its thumbnails and the board
agree:

| element | mazes light | mazes dark |
|---|---|---|
| tile checker | `#f2ecfc` / `#e7dcfa` | `#1a1533` / `#221c42` |
| wall / shine / edge | `#c4b0e8` / `#e6dcf8` / `#a68ddb` | `#3d3270` / `#52428f` / `#574a94` |
| trail (art's golden route) | `#ffad43` @ .5 | `#ffad43` @ .6 |
| start pad / ink | `#f59e0b` / `#5a3100` | `#f59e0b` / `#2a1a00` |
| stairs up / down | `#22c55e` / `#b23a31` | `#4ade80` / `#fb7185` |
| miner | `#5537c1` | `#b492ec` |

The trail keeps the artwork's golden orange in both themes — it is the route the
player follows, not chrome, so re-hueing it with the violet walls would lose the
only warm accent on the board.

Delivery declares its map terrain in a Tailwind `@theme` block
(`web/src/lib/delivery/app.css`) — `--color-road`, `--color-ground`,
`--color-water`, `--color-depot`, `--color-charger`, … — so panels and the map
share the same names. Accents there are dark enough to pass as text on white and
to carry white text as a fill.

Those `--color-*` names carry map meaning only. Anything that identifies a
*selection* in the game UI — the ring around the selected car, the selected
order's rail, the active filter pill — uses `--db-accent`, because a semantic
colour borrowed for chrome reads as that thing: a teal selection ring on the
map is indistinguishable from a charger, which uses the same teal one row down
in the legend.

## Accessibility floor

- WCAG AA: 4.5:1 for normal text, 3:1 for large text and essential control
  boundaries/indicators. Check light, dark, selected, hover, focus, and error.
- Focus is the shared `:focus-visible` ring using `--db-focus`; do not remove it.
- Touch targets aim for 44 × 44 CSS px (hence `min-height: 44px` on buttons and
  nav links).
- Respect `prefers-reduced-motion`; the global rule zeroes transitions, so never
  make a transition the only status cue.
- Pair colour with text or shape — the board, key/door tones, and connection
  badge all do.

## Verify

1. `cd web && npm run check && npm test && npm run build` (Node 22).
2. Open the route in a real browser at 1440 px and 390 px, in **both** themes.
   Check the top of the page and the whole flow below it.
3. Sample the computed values when changing tokens — `getComputedStyle` on the
   real element, not trust in the CSS. Ramp remaps fail silently.
4. Navigate to another game and confirm its hues are untouched — a `:root` or
   `.dark` block that escaped its `[data-game]` scope shows up here first.
