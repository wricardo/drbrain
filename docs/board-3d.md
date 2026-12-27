# Mazes, Motor Programming and Delivery: 3D boards

Status: implemented. 3D is the default on the Mazes play page, on every Motor board
(`/motor/play/[id]`, `/motor/watch/[id]`, `/motor/map/[id]`) and on Delivery's live session and
replay pages, with a persisted 2D option and a fallback on WebGL failure. Tesla keeps its own scene
(`docs/tesla-3d-view.md`) and shares the 3D/2D toggle. Music Region has no board.

Not covered here:

- **Mazes** `/mazes/multi`, `/mazes/watch` cells and the map editor stay 2D; only `/mazes/play/[id]`
  gets the 3D board.
- **Motor** the editor and thumbnails (`MiniGrid`) stay 2D.
- **Delivery** keeps its 2D HTML map and its opt-in PixiJS renderer behind the same `Map renderer`
  select (`3D city`, `2D tiles`, `2D PixiJS prototype`); the map editor stays 2D.
- **Music Region** is engraved sheet music (VexFlow), not a spatial board; a 3D view would not
  represent the game.

## Shared Three.js core

`web/src/lib/board3d/` holds the generic parts extracted from the Tesla scene:

| File | Responsibility |
|---|---|
| `scene.ts` | Instanced board scene: orthographic camera pitched 65° north-up, 25x25-tile `InstancedMesh` chunks, on-demand rendering (0 frames while idle), per-theme lights, ground and kit albedo, token glide queue, blocked nudge, blob shadow, follow/overview camera, reduced-motion snap, context-loss hook, dispose. |
| `SceneHost.svelte` | Reserves the board box, imports the game renderer lazily (so 2D players never fetch Three.js), shows the loading placeholder and the `Whole map` / follow button, and reports errors. |
| `BoardModeToggle.svelte`, `mode.ts` | The shared `3D / 2D` segmented control and localStorage persistence (`drbrain-<game>.board`). Used by Tesla, Mazes and Motor. |
| `tint.ts` | `dimTint`, used for spent keys. |
| `tools/asset_kit.py` | Shared Blender builders: vertex-coloured `Piece`, gapped floor slab, cookie, key, closed/open doors, ring, arrowhead token, trail disc, seven-segment digits, GLB export and triangle/height/bounds checks. |

`SceneTheme` controls only lighting, background/ground colour and an `albedo` multiplier applied to
the kit's vertex colours; dark themes therefore darken the fixed kit albedo instead of needing a
second kit. The canvas follows the `dark` class on `<html>`.

Anything the game can place is a `Placement` (`piece`, tile `x`/`y`, optional quarter `turns`,
optional instance `tint`). The token glides across adjacent tiles (up to `glideSteps`, 2 for a
conveyor carry) and snaps on a jump, teleport, level change, reset or reduced motion.

## Mazes

- **Kit**: `tools/mazes-assets/build.py` → `web/src/lib/mazes/scene/mazes-kit.glb`
  (1,788 triangles, 127 KB). Pieces: `Floor_A/B`, `Start`, `Finish` (cookie), `StairsUp`,
  `StairsDown`, `Portal_1`–`Portal_9` (white ring and digit, tinted per digit; dark hole), `Key`
  and `DoorClosed`/`DoorOpen` (white parts tinted per lock letter), `Trail`, `Miner`, `Ring`.
- **Mapping** (`web/src/lib/mazes/scene/board.ts`): in Mazes `.` is **void** (not walkable) while
  `o` and every special glyph are walkable. Only walkable cells get a floor tile, so void reads as
  a gap. Keys dim and doors open/dim from `keysHeld`; portals use `PORTAL_COLORS`; a rejected move
  shows `Ring` around the miner and nudges it; the miner scales to 0.7 on stairs.
- **Page** (`web/src/routes/mazes/play/[id]/+page.svelte`): the toggle sits above the board and
  before the Tower; in 3D the `<Board>` SVG is replaced by `Board3D` fed from the existing replay
  frame (`view`, `remembered`, `game`, `lastEvent`, `facing`). Level changes and tower peeks snap;
  a remembered level hides the miner. Clicking a neighbouring tile to step is 2D-only; the d-pad
  and arrow keys work in both.

## Motor Programming

- **Kit**: `tools/motor-assets/build.py` → `web/src/lib/motor/scene/motor-kit.glb`
  (1,800 triangles, 127 KB). Pieces: `Floor_A/B`, `Rock`, `Conveyor` (arrow plate), `Mirror`
  (slash path; a backslash is the same piece rotated 90°), `Portal_1`–`Portal_9` (lime ring and
  digit), `Key`, `DoorClosed`/`DoorOpen`, `Treat` (cookie), `Trail`, `Robot`, `Ring`.
- **Mapping** (`web/src/lib/motor/scene/board.ts`): checked floors with seams for the whole map;
  conveyors, mirrors, keys, doors and portals from the structured map fields; keys dim and doors
  open when `vm.openDoors` holds the letter; remaining treats and the blocked `Ring` are markers;
  the trail is the deduped `vm.visited` list.
- **Board panel** (`web/src/lib/motor/components/BoardPanel.svelte`): the toggle and `Board3D` live
  in the shared board column, so play, watch and map preview all get 3D and share the same saved
  choice.

## Delivery

- **Kit**: `tools/delivery-assets/build.py` → `web/src/lib/delivery/scene/delivery-kit.glb`
  (1,743 triangles, 149 KB). Pieces: `Road`, `RoadMark` (dashes for straight runs; turns 1 for
  east-west), `Lane`, `LaneMark`, `Ground`, `Water`, `Hidden` (unexplored tile), `Pavement`,
  `Building_A`–`Building_E` (heights 2.2–4.6 m, windows), `Depot`, `Charger`, `Kitchen`,
  `House` (customer waiting), `HouseIdle`, `Works`, and four vehicles facing north: `Scooter`,
  `Van`, `Truck`, `Bike` (cargo bike).
- **Mapping** (`web/src/lib/delivery/scene/board.ts`): the server's glyph rows drive the terrain.
  Unexplored `?` becomes `Hidden`; car digits 1–9 are normalized back to the site beneath them (or
  road) so moving cars never rebuild terrain; roads get centre markings only on straight runs;
  building variants are picked from position only, so they cannot leak hidden map data.
- **Projection**: `boardTopPad`, `tileTop`, `tileHeight`, `boardBox` and `projectTile` describe the
  orthographic 65°-pitched, north-up camera in CSS pixels. The board box is
  `city.width * TILE` wide and `topPad + city.height * TILE * SIN` tall, reserving room for building
  tops above row 0.
- **Renderer** (`web/src/lib/delivery/scene/renderer.ts`, `Board3D.svelte`): instanced terrain on a
  single base slab, one mesh per piece, one ground-plane blob shadow and per-vehicle material;
  vehicles glide one adjacent step over `min(moveMs, 600)` and turn the short way, snap on longer
  jumps, first appearance, reduced motion or a hidden tab; stranded cars tint red; the base slab,
  hidden tiles, lights and kit albedo follow light/dark; renders on demand (0 idle frames);
  raycasts tall pieces first and the ground plane otherwise so clicks select the tile the roof stands
  on. The canvas is the pointer surface; hover sets the tile or car tooltip.
- **Overlays kept in HTML** (`Map.svelte`): car buttons carry the fleet digit, `AUTO`, carrying /
  assigned dot, stack count and selection outline; customer satisfaction rings (churned rings stay
  clickable for win-back), site dots and fleet numbers, kitchen queue badges, disruption overlays,
  build ghost, highlight ring, and the planned-route SVG are positioned with the shared projection
  helpers, so they line up with the 3D tiles in every mode. Multi-tile jumps snap the car badge to
  match the scene. 2D fallback on WebGL failure or context loss keeps the saved choice; `Try 3D
  again` retries.
- **Page**: live session and replay pass `initialRenderer="3d"` and `storageKey="drbrain-delivery.renderer"`
  to `Map.svelte`; the select remembers the chosen renderer. Car badges use a fixed dark ink so they
  stay readable in the dark theme.

## Architecture

```mermaid
flowchart LR
  WS[live session snapshot] --> P[page / BoardPanel]
  P --> H[HTML HUD, controls, legend]
  P --> T[existing 2D board: Board.svelte / Grid.svelte]
  P --> S[Board3D.svelte wrapper -> SceneHost]
  S --> R[game renderer.ts]
  R --> M[game board.ts: state -> placements]
  R --> C[lib/board3d/scene.ts]
  K[game-kit.glb] --> C
  C --> GL[WebGL canvas]
```

## Behaviour

| State | 3D treatment |
|---|---|
| Successful move | Glide one tile (Mazes 120 ms, Motor 160 ms; conveyor carry up to 2 tiles) and turn the short way |
| Blocked move | Short nudge in the attempted direction + `Ring` on the token tile |
| Teleport / stairs / level peek / reset / first load | Snap / rebuild terrain, no glide |
| Key picked / door opened | Key dims, door swaps to `DoorOpen` |
| Treat collected / park reached | Marker removed / updated |
| Theme change | Lights, ground and kit albedo follow `dark` |
| Reduced motion or hidden tab | Snap per update; no glide or nudge |
| Large boards | Follow the token at 28 CSS px per tile with a `Whole map` / `Follow the …` button |
| WebGL unavailable or context lost | Message shown, 2D board rendered, saved choice untouched; `3D` retries |

## Verification

Unit tests: `web/src/lib/mazes/scene/board.test.ts`, `web/src/lib/motor/scene/board.test.ts`,
`web/src/lib/delivery/scene/board.test.ts`, `web/src/lib/board3d/mode.test.ts`. Regression gates: `npm run check` (0 errors, 0 warnings),
`npm test` (103 files / 817 tests at the time of writing), `just build-web`.

Headless Chrome on the built server (1440x900 and 390x844, light and dark):

- **Mazes** `first_steps`: 17 draw calls / 1,132 triangles on load, 0 frames during 0.9 s idle,
  95 frames for the 9-move win; blocked message; reset; 2D choice survives reload with no
  `mazes-kit` request; ten 2D/3D switches leave one canvas; no-WebGL and context-loss fallback with
  retry; reduced motion draws 8 frames for 4 moves; `lost_garden` on a 390 px screen shows the
  follow camera and `Whole map` button; `pipe_dream` renders numbered, tinted portals.
- **Motor** `key_garden`: 23 draw calls / 1,416 triangles on load, 0 idle frames, 97 frames for the
  9-step win (key pick, door open, treat); retry/reset; 2D reload fetches no `motor-kit`; fallback
  and retry; reduced motion draws 15 frames for the 9 steps; `belt_ladder` (conveyors, mirrors,
  rocks) and `portal_hop` (numbered portals) render; `crown` (32x32) follows the robot and its
  whole map is 19 draw calls / 1,948 instances; `/motor/map/key_garden` also renders 3D.
- **Tesla** smoke after switching its toggle to the shared component: 3D loads, 2D switches, back
  to 3D leaves one canvas.
- **Delivery** `city` (34x25) and `saopaulo` (40x40): 3D default, 44/52 draw calls, 0 frames and 0
  draw calls over 1.3 s idle, light/dark, 1440 and 390 px; full-page on a 390 px screen fits the
  whole board (320x295, no overflow). Raycast hover picks road, building (also above the roof),
  kitchen and fog tiles; clicking a road with ROUTE_PLANNER plans a 5-tile route and the
  planned-route SVG aligns; running the clock moves the car 4 tiles east over 141 animated frames
  while its badge and scene stay together; assigning an order draws both endpoint highlight rings,
  site dots and the fleet chip in 3D; the replay page opens in 3D too. Ten renderer switches leave
  one canvas in 3D and none in 2D; a 2D choice survives reload without fetching `delivery-kit.glb`;
  no-WebGL and context loss fall back to 2D with the saved choice untouched and `Try 3D again`
  restores the canvas; reduced motion draws 5 frames for a one-step clock run where normal motion
  draws continuously; spectator links render 3D.

## Rebuilding the artwork

```bash
blender --background --factory-startup --python-exit-code 1 --python tools/mazes-assets/build.py
blender --background --factory-startup --python-exit-code 1 --python tools/motor-assets/build.py
blender --background --factory-startup --python-exit-code 1 --python tools/delivery-assets/build.py
```

The builds fail if a piece exceeds its triangle cap, its height limit (2.0 m for Mazes/Motor,
5.0 m for Delivery) or its tile bounds.
The GLBs are generated; never edit them by hand.

## Limits

- Not measured on a real phone; only viewport, device pixel ratio and reduced-motion emulation were
  used.
- Mazes click-to-step on a neighbouring tile remains 2D-only (keyboard and d-pad drive the 3D board).
- The 2D boards remain the accessible, text-described views; the toggle/select precedes the board in
  tab order.
- Delivery's 3D canvas is the pointer surface; tile labels remain in the 2D tiles renderer. The
  mobile layout keeps the 2D-sized minimum tile and scrolls horizontally until `Full page` fits the
  whole city.
