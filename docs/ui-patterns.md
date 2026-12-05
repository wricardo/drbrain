# Page and copy patterns

Tokens and palettes live in `styling.md`. This file covers how pages are laid out and how they read.

## Page anatomy

Every game uses the same page types. Games vary the content, not the frame.

| Page | Frame |
| --- | --- |
| Landing (`/game`) | `Hero` (title, one accent word, one sentence, one primary + one secondary action) → pick-a-map list → recent sessions. Play must be one click. |
| List (maps, sessions, cities, runs) | `PageHeader` → one toolbar row (search, filters, count) → grid or table. Loading, empty and error states use `Skeleton` / `EmptyState`. |
| Detail (a map, a city) | `PageHeader` with the name → facts panel → one primary action. |
| Live session | Compact context, board and controls get the space. No hero. |
| Manual (`/learn`) | `Hero` → same section order in every game: The game, A worked example, Tiles/Board, Rules, Controls, Tips. |

Rules:
- Wrap content in `db-container`. No per-page `max-w-*` / `px-*` containers.
- Colour comes from `--db-*` tokens or the game accent. No hard-coded hex or `text-indigo-950` / `text-gray-*`.
- Buttons are `Button`, inputs are `Input`/shared input styles. Rounded-lg, not pill-shaped.
- One primary action per section. Create-something actions live in the `PageHeader` actions slot.
- Starting a session never opens a modal. Defaults apply; custom sessions come from the API.

## Navigation

Tabs use the same names in every game, in this order, skipping what a game lacks:
Play, Maps, Sessions, Leaderboard, How it works, Editor. Game-specific tabs (Analytics, Cities, Progress) go between Sessions and How it works. Admin tools are not in the public tabs.

## Titles

`<page> · <Game> · drbrain`, built with `gameTitle(gameId, page)` from `@drbrain/ui/title`. Landing: `<Game> · drbrain`.

## Copy

- Sentence case everywhere. Buttons and tabs are verbs or nouns: "Play", "New map", "Browse maps", "Retry".
- Headlines are short, concrete and end with a full stop: "Visit every park." Not "Unleash your journey".
- Descriptions are one or two plain sentences about what the page does or what the player does. Name real things (chargers, treats, orders), not "experiences".
- Error: say what failed and what to do next. "Could not load maps. Try again." Never expose raw error text alone.
- Empty: say why it is empty and offer the next action. "No maps match "x"" + Clear search.
- No emoji as decoration, no marketing adjectives (seamless, powerful, epic), no exclamation marks, no invented stats.
- Counts and status are plain: "3 of 12 sessions". Use `·` only to separate short facts.

## Colour mapping used when restoring old screens

These legacy values map onto the tokens above; keep new work on the token side.

| Legacy | Token |
| --- | --- |
| `#393c41`, `#171a20`, `text-gray-900` | `--db-ink` |
| `text-gray-500`, `text-gray-600`, `text-slate-600` | `--db-muted` |
| `#e8e8e8`, `border-gray-200/300` | `--db-line` (form controls: `--db-control`) |
| `bg-white` | `--db-surface` |
| `#f7f7f7`, `bg-gray-50` | `--db-page` |
| `bg-gray-100/200` | `--db-tint` |
| accent hexes, `text-indigo-700` links | `--db-accent` / `--db-accent-wash` |
| red errors | `--db-danger` |
| greens | `--db-success` |
| `rounded-full` buttons, `rounded-2xl` cards | `rounded-lg` controls, `rounded-[var(--db-radius)]` cards |

Board and map-tile palettes stay literal: they carry game information, not chrome.
