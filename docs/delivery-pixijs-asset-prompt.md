# Delivery map — asset generation prompt (nano-banana)

Paste **the master prompt + one sheet prompt** at a time into nano-banana. Generate one sheet per
call; the master style block must be repeated in every call so the sheets match.

After generating, key/snap/slice/pack the sheet with
[`tools/pixi-assets`](../tools/pixi-assets/README.md) (`node build-assets.mjs --input … --out …`).

---

## MASTER STYLE BLOCK (paste first, every time)

```
Top-down 2.5D game art for a calm, editorial city delivery game. Flat vector shapes with soft,
limited shading — no photorealism, no 3D render, no outlines heavier than 1.5px, no gradients
except a single soft vertical falloff on vehicles. Terrain tiles must meet seamlessly at their
edges with no transparent padding. For markers and vehicles use transparent padding as specified
below; no cast shadows crossing the tile edge; no baked text, numbers, letters, logos, UI, buttons,
watermarks or grids in the image. Consistent light source from the upper-left. Muted, desaturated
palette so the map reads as a background behind UI.

Palette (light theme, use exactly):
map base #E2E8F0, road #E8EBEE, road marking #B6BEC7, ground/soil #E8DCC4, water #7CC4E8,
building body #B6C2D9, building roof edge #8E9DB5, depot blue #2563EB, charger teal #0E7490,
kitchen brown/amber #92400E, customer violet #7C3AED, success green #047857, danger red #DC2626,
warm warning #92400E, ink #1E1B4B, delivery van yellow #EAB308.

Output: PNG, transparent background for sprites, 2x scale (each 32px tile drawn at 64×64), all
sprites axis-aligned and centred. Give markers and vehicles 2px transparent padding inside each
64×64 cell; terrain fills its cell to the edges and overlays may reach their cell edges. Grid the
sheet as labelled in the prompt; do not add cell borders or labels to the sheet.
```

## DARK THEME VARIANT BLOCK (append for every sheet, so both themes exist)

```
Repeat the identical artwork, same layout, same shapes, as a night version using:
map base #131D2F, road #1B2740, road marking #46587A, ground #241F18, water #1F4A63,
building body #26364F, building roof edge #38506F, depot #60A5FA, charger #22D3EE,
kitchen #FBBF24, customer #A78BFA, success #34D399, danger #F87171, ink #E8F0FC.
Do not lighten the tile fills into glowing neon; keep it a dim city at night with the accent
colours as the only saturated elements.
```

---

## SHEET 1 — Terrain tiles (light + dark)

```
Generate a 4×4 sprite sheet of 64×64 seamless top-down city tiles.

Row 1: road (plain asphalt, subtle grain), road-with-centre-dashes horizontal, road centre
intersection, road corner. Row 2: paved ground/dirt plot, water (gentle two-tone ripple, no
foam edge, designed to tile in any direction), building roof A (flat industrial roof with two
skylights), building roof B (residential roof with a small vent). Row 3: depot pad (blue
painted concrete with a white bay rectangle, no text), charging pad (teal with a painted
lightning glyph built from geometry — not a text character), kitchen tile (warm awning strip
along one edge), customer house tile (violet door step and small path). Row 4: bike-lane tile
(teal surface with a white bicycle pictogram drawn as vector geometry), street works (asphalt
with diagonal hazard hatching and two small cones), unexplored fog (soft grey-blue cloud
texture, no hard edge), empty/neutral base tile.

Make each road variant interlock: the plain road must tile to itself in all directions, the
dashes must align across tile edges, and the corner/intersection must meet plain road edges.
No text, no arrows, no labels.
```

Slicing (the renderer selects one sprite per map glyph; keep this mapping):
`terrain-road`, `terrain-road-h`, `terrain-road-cross`, `terrain-road-corner`,
`terrain-ground`, `terrain-water`, `terrain-building-a`, `terrain-building-b`,
`terrain-depot`, `terrain-charger`, `terrain-kitchen`, `terrain-customer`,
`terrain-bike-lane`, `terrain-works`, `terrain-fog`, `terrain-base`.

## SHEET 2 — Site markers (drawn over terrain)

```
Generate a 4×2 sheet of 64×64 transparent site markers, each designed to sit on top of the
matching terrain tile and stay readable at 16–32 px: depot bay marker (blue canopy corner),
charger unit (teal pillar with lightning bolt geometry), kitchen storefront (amber awning and
one chimney), customer house waiting (violet porch light glowing), customer house idle (same
house, light off, desaturated), building service door (grey), works barrier (small red/white
striped barrier), neutral plot marker.

Every marker must read by shape alone, not by colour alone. No text about pickups or orders.
```

## SHEET 3 — Delivery vehicles (the most important sheet)

```
Generate a sprite sheet of top-down delivery vehicles, all facing NORTH (up), each drawn inside
a 64×64 cell with a 2px transparent margin. Every vehicle points the same way and is centred in
its cell; there are no side, rear or diagonal views in this sheet.

Layout: 3 rows × 4 columns.
Row 1: one north-facing pose per class — scooter, cargo bike, van, truck.
Row 2: the same four vehicles with a small amber "carrying" parcel marker attached to the roof
or cargo box.
Row 3: the same four vehicles in a muted red #DC2626 "stranded" tint (desaturated body, no glow,
no warning icon).

Class design:
1. Scooter — compact two-wheeler seen directly from above, rider not visible, teal body #0E7490,
   a small insulated cargo box behind the seat, narrow footprint.
2. Cargo bike — bicycle frame with a front cargo crate, teal-green #0F766E, thinner silhouette
   than the scooter, handlebar and crate readable from above.
3. Van — short panel van, delivery yellow #EAB308 body, slate #1E1B4B roof strip, a small blue
   side panel #234D9E, front windscreen visible as the northmost edge.
4. Truck — longer box truck, deeper blue #234D9E cab, light grey #B6C2D9 box body, two rear
   doors at the south end, clearly longer than the van.

Because north is the only view, orientation must be obvious from the silhouette alone: windscreen
or handlebars at the top of the cell, cargo box and rear doors at the bottom.

Rules: the vehicle must read correctly at 32px; keep the silhouette clearly different per class
(scooter narrow, bike with crate, van short and tall, truck long); wheels visible on the left and
right sides; no headlight cones, no motion blur, no text, no licence plates, no driver faces.
```

## SHEET 4 — Overlays, effects and icons

```
Generate a 5-column × 4-row sheet of 32×32 logical cells (each drawn at 64×64) with these
transparent overlay sprites, in row-major order:

Row 1: selection ring (soft rounded-square outline, 2px, neutral ink); hover ring (thinner,
lower opacity); route dot (small circular node); route arrow head (simple chevron); destination pin.
Row 2: stop-number disc (blank white circle with a thin ink ring; code renders the number);
cargo badge dot (amber); assigned badge dot (sky blue); pending badge dot (red); fleet number
tab (blank rounded ink rectangle, no digits).
Row 3: storm (soft dark cloud and rain streaks at 40% opacity, full-tile overlay); festival
(small bunting flags and confetti, warm, full-tile overlay); power outage (crossed-out lightning
inside a circle, red); kitchen strike (pause bars inside a circle, amber); build ghost valid
(dashed emerald outline).
Row 4: build ghost invalid (dashed red outline); build ghost checking (dashed neutral outline);
three completely transparent empty cells.

All overlays must be shape-distinct, work on both light and dark map backgrounds, and contain
no text, no digits and no UI chrome.
```

## SHEET 5 — Water animation (optional polish)

```
Generate a 4-frame horizontal strip of the same 64×64 water tile, each frame a subtle ripple
shift of the previous, so the four frames loop seamlessly. Same palette as sheet 1 water.
No large waves, no foam, no reflections of buildings, no sun glints.
```

## SHEET 6 — Map presentation extras (optional)

```
Generate three 512×512 transparent PNGs: (a) soft inner vignette for the map viewport,
5% opacity edges only; (b) a faint paper-grain overlay tile 256×256 that tiles seamlessly at
3% opacity; (c) a rounded 24px corner mask shape for the map card. No colour, no text.
```

---

## File naming to deliver

```
tiles/        terrain-<name>.png (+ -dark.png)
markers/      site-<name>.png (+ -dark.png)
vehicles/     <class>.png, <class>-carrying.png, <class>-stranded.png   (all north-facing)
overlays/     <name>.png
water/        water-<1..4>.png
presentation/ vignette.png, grain.png, map-corner-mask.png
```

## Pipeline settings per sheet

Run each sheet through `tools/pixi-assets` with these values (`--smooth` keeps the soft 2.5D
shading; drop it only for pixel art):

| sheet | `--grid` | `--frame` | `--animation` |
|---|---|---|---|
| terrain (4×4) | `4x4` | `32` | `terrain` |
| site markers (4×2) | `4x2` | `32` | `markers` |
| vehicles (3×4) | `4x3` | `32` | `vehicles` |
| overlays (5×4) | `5x4` | `32` | `overlays` |
| water (4×1) | `4x1` | `32` | `water` |

Vehicle frames come out as `frame_0..3` = scooter, cargo bike, van, truck; `frame_4..7` are the
carrying variants and `frame_8..11` the stranded ones.

Use `--no-trim` to preserve the full tile or overlay cell, including the three empty overlay
cells. The pipeline names frames in row-major order; overlay frames `0..16` follow the list
above and `17..19` are empty. Check the generated atlas retains those empty frames.

## Constraints the renderer imposes (do not violate)

- One sprite per 32×32 map tile; vehicles must fit fully inside one tile (no tile overflow).
- Vehicles are single-pose: top-down, north-facing only. The map data carries no heading, so
  do not supply side or rear views the renderer cannot use.
- Transparent PNG only. No baked shadows that assume a neighbouring tile.
- No text, digits, letters or icons-as-characters; all labels and numbers stay in DOM/HTML.
- Shape-first differentiation: colour alone is not an acceptable cue (accessibility floor).
- Keep silhouettes readable at 14–32 px, since the tile size is responsive.
- Same sheet layout between light and dark so code can swap by filename.

## Generation order recommendation

1. Sheet 1 terrain, light then dark — validate tiling before anything else.
2. Sheet 3 vehicles — the strongest visual payoff; check the 32 px read.
3. Sheet 4 overlays — needed by the prototype's status layers.
4. Sheet 2 markers, then 5 water, then 6 presentation extras.
