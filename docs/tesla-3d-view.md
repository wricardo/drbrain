# Tesla Road Trip: 3D board

Status: implemented and the default on the play page, with a 2D option. Not yet measured on a real phone.

## Goal

A 3D board for `/tesla/watch/[id]`, seen from above, built from Blender models and rendered with
Three.js. It draws the same live session as the current board. The Go engine stays the only authority:
the 3D view never simulates, predicts or decides a move.

In scope: the board on the play/spectate page, for owners and spectators, with and without fog, for
every shipped and community map.

Out of scope: rules, GraphQL schema or backend changes; `/tesla/multi`, the editor and map thumbnails;
click-to-drive; free camera orbit; sound.

## What exists today

**Play page.** `web/src/routes/tesla/watch/[id]/+page.svelte` (about 1,500 lines) holds everything: data,
input, animation, HUD, and an HTML `<table>` board with one `<td>` per tile and emoji glyphs. The HUD
(battery, parks, d-pad with crash warnings, reset, fog password, AI prompt, result modal) is separate
markup and is shared by both boards. This describes the page before the 3D board.

**Playground.** `../threejsplayground` proves the Blender-to-browser path on Blender 5.3.1 and
Three.js 0.188.0.

| Playground piece | Use here |
|---|---|
| Headless `build.py`: helpers, materials, geometry assertions, GLB export, Cycles preview | Reuse the pattern |
| Asset contract: 1 Blender metre = 1 Three.js unit, stable node names, export models only | Adopt |
| `batch_export_geometry` (merge static surfaces by material) | Adopt, taken further: one mesh per piece |
| `AssetStore` ownership rules (shared resources, explicit dispose) | Keep the rules; one GLB does not need the class |
| `scene-player.js`, timelines, `SkeletonUtils.clone` per occurrence | Skip: a board has up to 10,000 tiles and needs instancing |
| Continuous render loop, import map | Skip: render on demand, bundle with Vite |
| House and robot models | Skip: wrong scale and subject |

The playground repository has no commits yet, so its files currently exist only on disk. Commit it
before relying on it as a reference.

**Precedent.** Delivery already has an opt-in GPU board (`docs/delivery-pixijs-prototype.md`,
`web/src/lib/delivery/PixiMap.svelte`): lazy import, fallback to the existing map on error, render on
demand, reduced-motion snapping. This design follows the same shape.

## Constraints that drive the design

1. **Homes, parks and chargers are drivable.** The car stops on them and crosses them in any direction.
   A house or tree in the middle of the tile would swallow the car.
2. **Easy maps are open asphalt.** On `easy`, `easy_highway`, `easy_trapped_park` and
   `switchback_ridge`, 95-100% of drivable tiles belong to a 2x2 or larger open area. Drawing a road
   junction on each tile would look like a grid of crossings.
3. **Size range is 10x10 to 100x100.** `century_city` has 10,000 tiles, 5,800 of them buildings.
4. **Fog is a rule, not an effect.** Fogged tiles must be absent from the scene, not merely covered.
5. **Arrow keys are screen directions.** North must stay up, so the camera never rotates.

## Visual design

**Look.** Toy-scale desert town matching `web/static/art/tesla.webp`: white car, terracotta ground, cream
road markings, cacti. Tile meaning keeps the current hues (home red, park green, charger yellow, water
blue) and always pairs them with a shape. Buildings use muted clay so they do not compete with home red.

**Camera.** Orthographic, north up, pitched 65 degrees from the horizon. Orthographic keeps every tile the
same size and makes occlusion constant across the screen; a perspective camera would hide more road near
the top edge.

**Scale.** 1 tile = 4 m. The car is 2.9 x 1.5 m. A cross-shaped corridor 1.9 m wide stays clear through
every drivable tile, leaving four 1.05 m corners for props.

**Height limit.** An object of height `h` hides `h / tan(65°)` of ground to its north. To keep the next
tile's corridor visible, that must stay under 1.05 m, so nothing exceeds **2.25 m**. Props in the two
southern corners of a drivable tile stay under 0.4 m, because the corridor is directly behind them.

### Tile kit

One file, `tesla-kit.glb`, one mesh per piece, one shared material with vertex colours (no textures).

| Piece | Content | Triangle cap |
|---|---|---|
| `Road_Plain` | Asphalt, no markings | 12 |
| `Road_Straight`, `Road_Corner`, `Road_Tee`, `Road_Cross`, `Road_End` | Asphalt, cream markings, kerbs | 80 |
| `Arrow` | Painted arrow, one instance per allowed direction | 12 |
| `Home` | Red pad with house symbol; small house in a north corner, mailbox in a south corner | 250 |
| `Charger` | Yellow pad with bolt symbol; charging post in a north corner | 200 |
| `Park` | Green pad; trees in the north corners, shrubs in the south corners | 300 |
| `ParkMarker` / `ParkDone` | Raised golden marker when unvisited / painted check when visited | 60 |
| `Building_A` to `Building_D` | Low adobe blocks filling the tile, up to 2.25 m | 120 |
| `Water` | Recessed flat surface | 12 |
| `Trail` | Strip joining two tile centres | 2 |
| `Hazard` | Impact marker for crashes and rejected moves | 60 |
| `Car` | White car with a dark glass roof and a clear front | 2,500 |

**Choosing a road piece.** Build a mask from the four drivable neighbours. If the tile belongs to any fully
drivable 2x2 block, use `Road_Plain`; otherwise pick the piece and rotation from the mask. A neighbour
hidden by fog counts as unknown: use `Road_Plain` rather than drawing a kerb that claims there is a wall.
An unrecognised tile type is drawn as road, as today.

**One-way roads.** `allowedDirections` limits both entering and leaving a tile. Draw an arrow for each
listed direction, on `Road_Plain`, so painted lanes never contradict the arrows.

**Buildings.** Variant and rotation come from a hash of `(x, y)`, so they are stable between renders and
reveal nothing about the map.

**Themes.** One kit for both. Light and dark change only the lights, the ground and the hidden-tile colour,
set in `THEMES` in `renderer.ts`. The canvas follows the `dark` class on `<html>`.

## Behaviour

| State | 3D treatment | Source |
|---|---|---|
| Successful move | Drive one tile, turning during the first part of the step | New successful entries in `currentMoves` |
| Rejected move (one-way) | Short nudge, then return; `Hazard` flash on the tile | Existing `blockedCell` |
| Crash | Lunge towards the obstacle and stop; `Hazard` on that side | `gameOver` with `Hit:` in `message`; direction from the last move |
| Out of battery | Car dims in place | `gameOver`, `battery <= 0` |
| Move limit reached | Car stops, no crash effect | `gameOver` without victory, crash or empty battery |
| Park visited | `ParkMarker` replaced by `ParkDone` | `visitedParks` |
| Charging | One short pulse on the pad | Battery rises to full on a home or charger |
| Win in fog | Whole map appears | Existing automatic grid load |
| Reset | Snap to start, clear trail, restore markers | `resetCount` increases |

Numbers, warnings and messages stay in the HTML HUD. No text is drawn in the canvas.

**Motion.** 160 ms per tile. Bulk moves arrive as several updates or one jump, so confirmed steps enter a
queue that speeds up to finish within about a second. Snap instead of animating on first load, reset,
hidden tab, reduced motion, more than 50 queued steps (the bulk-move maximum), or, in fog, a step that
starts outside the visible window. The car never moves before the server confirms.

**Camera framing.** Show the whole map when tiles are at least 28 CSS px wide; otherwise follow the car at
28 px. A "Whole map" button toggles between the two on large maps. This applies to phones too: a 390 px
screen shows about 13 tiles across.

**Fog.** Hidden ground is one flat slab the size of the map, below water level. Only tiles received from the
server become instances. `nearbyGrid` reports off-map cells as buildings, so `windowCells` clips to the map
before the scene is built. As in 2D, tiles are hidden again once the car moves away, while the trail of the
player's own moves stays.

## Architecture

```mermaid
flowchart LR
  WS[teslaSessionUpdated] --> P[watch page: confirmed state]
  M[move / reset response] --> P
  P --> H[HTML HUD and controls]
  P --> T[BoardTable.svelte]
  P --> S[Board3D.svelte]
  S --> B[board.ts: tiles to pieces]
  S --> Q[motion.ts: moves to steps]
  B --> R[renderer.ts: Three.js]
  Q --> R
  K[tesla-kit.glb] --> R
```

| File | Responsibility |
|---|---|
| `web/src/lib/tesla/components/BoardTable.svelte` | Current table, extracted unchanged |
| `web/src/lib/tesla/scene/Board3D.svelte` | Lifecycle, resize, theme, error reporting |
| `web/src/lib/tesla/scene/board.ts` | Pure: cells to piece, rotation, variant, visited |
| `web/src/lib/tesla/scene/motion.ts` | Pure: state changes to animation steps |
| `web/src/lib/tesla/scene/renderer.ts` | The only file importing `three`; loaded with `import()` |
| `web/src/lib/tesla/scene/tesla-kit.glb` | Generated kit, committed |
| `tools/tesla-assets/build.py` | Authoritative Blender source, run headless |

Decisions:

- **Plain Three.js, no Svelte wrapper.** One canvas with an imperative lifecycle; a component layer adds a
  dependency without removing code.
- **Instancing.** One `InstancedMesh` per piece per 25x25-tile chunk, so off-screen parts of large maps are
  culled. Only visited parks, the trail and the fog window change after load.
- **Render on demand.** Frames are drawn only during animation, resize, theme or state changes. The shadow
  map updates only when terrain changes; the car uses a simple blob shadow.
- **Import the GLB through Vite (`?url`).** That puts it under `/_app/immutable/`, which `spa.go` caches
  permanently. Files in `web/static` are revalidated on every load.
- **Asset source lives in drbrain**, beside `tools/pixi-assets`. The playground is a reference, not a
  dependency.
- **The result dialog waits for the car.** The board reports the move count it has finished drawing.
- **The page passes confirmed state to the 3D board**, not `animatedPos`. In 3D mode the page skips its own
  table animation timers.
- **3D is the default.** A "Board: 3D / 2D" control switches without touching the session and remembers the
  choice. A placeholder of the same size shows while the 3D chunk and kit download. WebGL failure, context loss or a failed
  download returns to 2D with a message, without overwriting the remembered choice.

### Data changes

No schema change. Add `visitedParks { id }` to the page's state query, subscription, and move and reset
documents, and match it to cell `id`. Drop any update whose `totalMoves` or `resetCount` is lower than the
current one: both only increase, and a move reaches the page through both the mutation and the
subscription.

### Accessibility

The canvas is `aria-hidden`. The existing live region (battery, parks, outcome) and labelled d-pad stay. The
2D table remains the accessible per-tile view. Because 3D is the default, the switch must come before the
board in tab order and say that 2D is the per-tile view for screen readers.

## Issues fixed along the way

1. **Visited parks could be stale in 2D** after loading mid-run and resetting. Both boards now use `visitedParks`.
2. **Crashes over a map edge were marked wrongly.** Negative coordinates were not parsed, and past the south or
   east edge no marker was drawn. In 2D the car now carries the marker; in 3D it sits on the edge.
3. **Reaching the move limit was titled "Crashed".** It now has its own title and status.

## Budgets

| Item | Budget | Measured |
|---|---|---|
| Three.js chunk | 160 KB gzip, loaded on the play page unless 2D is chosen | 158 KB |
| `tesla-kit.glb` | 500 KB | 112 KB, 1,597 triangles |
| Draw calls, whole `century_city` | 200 | 160 |
| Triangles, whole `century_city` | 1.2 M | 0.49 M |
| Frames while idle | 0 | 0 |
| Pixel ratio | Capped at 2 | 2 on a 3x screen |

## Rebuilding the artwork

```bash
blender --background --factory-startup --python tools/tesla-assets/build.py
```

The build fails if a piece breaks its triangle cap, the height limit or the clear corridor.
`tools/tesla-assets/preview.py` renders any map JSON from the exported kit without starting the app.

## Verification

`board.test.ts` and `motion.test.ts` cover road shapes, arrows, fog edges, off-map clipping, and when moves
animate or snap. When changing the renderer, also check in a browser at 1440 px and 390 px, light and dark:

- `classic`, `one_way_city` (arrows) and `century_city` (size): a win, a crash, a one-way rejection and a reset.
- Fog: nothing drawn outside the window, and the whole map after a win.
- A spectator watching a bulk move, and reduced motion.
- Ten 2D/3D switches leave one canvas in 3D and none in 2D; blocked WebGL and context loss fall back to 2D.

## Risks

| Risk | Response |
|---|---|
| Tile types are harder to read than in 2D | Painted symbols; 2D remains available |
| `century_city` is slow on phones | Follow camera and chunk culling; not yet measured on a real phone |
| Kit and Blender source drift apart | GLB is only ever generated by `build.py`; never edited by hand |

## Decisions

Made by the owner on 2026-12-25.

1. **Default board: 3D**, with an option to use 2D.
2. **Fog memory: none.** Tiles behind the car are hidden again, as today.
3. **Reference map: `classic`.** The look test renders it. The setting stays the desert town.
