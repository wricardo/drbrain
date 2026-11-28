# PixiJS asset pipeline

Turns a model-generated sprite sheet into PixiJS assets: chroma-key the flat background,
snap the art to an exact pixel grid, slice the frames, and pack `spritesheet.png` +
`spritesheet.json`.

It is the practical half of the "Gemini as an asset factory" workflow: the model only has to
produce a clean grid on a flat colour, and this script makes the output exact.

```
raw sheet (magenta bg)  ->  key  ->  nearest resize  ->  hard alpha  ->  frames/  ->  atlas
```

## Install

```bash
cd tools/pixi-assets
npm install
```

The package is standalone; it is not part of the root npm workspace and does not touch the web
build.

## Run

```bash
node tools/pixi-assets/build-assets.mjs \
  --input raw/van-walk.png \
  --out assets/van \
  --grid 4x1 \
  --frame 64 \
  --animation walk \
  --fps 8
```

Minimal case only needs `--input` and `--out`; the defaults assume a 4×1 sheet of 64×64 cells
on `#FF00FF`.

## What it does, in order

1. **Key.** Pixels whose RGB distance to `--key` is within `--tolerance` become fully
   transparent. Default mode is `flood`: only background connected to the sheet border is
   removed, so magenta inside the art (a pink parcel, a magenta sign) survives. `--mode global`
   keys every match and is only safe for clean sheets.
   A magenta-lean guard (`r − g ≥ 20` and `b − g ≥ 20`) stops a loose tolerance from eating
   grey or white areas; disable with `--no-key-guard` if the key is not magenta.
2. **Snap.** The sheet is resized to exactly `cols × frameW` by `rows × frameH` using
   nearest-neighbour, so no new colours or half-pixels appear. Semi-transparent pixels are then
   forced to `0` or `255` (`--alpha-threshold`, default 96). Magenta cast is pulled out of
   fringe pixels before that. Use `--smooth` for painted/vector art: bilinear resize and soft
   alpha are kept.
3. **Slice.** The grid becomes `frames/frame_0.png … frame_N.png`. All frames share one crop
   box, computed over every frame, so trimming never changes relative motion between frames.
4. **Bleed.** Transparent pixels next to art copy their neighbours' colour (alpha stays 0). This
   prevents dark or magenta halos when the atlas is sampled with linear filtering.
5. **Pack.** `free-tex-packer-core` writes `spritesheet.png` + `spritesheet.json`. The JSON is
   post-processed with bottom-centre pivots, an `animations` entry, and grid metadata.

Bottom-centre pivot means the vehicle's wheel line sits on the tile's bottom edge, so a car does
not float after trimming or resizing.

## Output

```
assets/van/
  frames/frame_0.png … frame_N.png   individual frames (RGBA, hard alpha)
  spritesheet.png                    packed atlas
  spritesheet.json                   Pixi JsonHash + animations + meta
  manifest.json                      source, grid, crop box, key stats, frame list
```

Re-running only replaces `frames/`, `spritesheet.*` and `manifest.json`; other files in `--out`
are left alone.

## Options

| flag | meaning | default |
|---|---|---|
| `--input <file>` | source sheet | required |
| `--out <dir>` | output directory | required |
| `--grid <CxR\|C>` | columns × rows | `4x1` |
| `--frame <WxH\|W>` | final cell size | `64x64` |
| `--animation <name>` | key in `spritesheet.json` `animations` | `walk` |
| `--fps <n>` | recorded in `manifest.json` / `meta` | `8` |
| `--key <hex>` | flat background colour | `#FF00FF` |
| `--no-key` | preserve source alpha and colours (for opaque terrain or existing transparency) | keying enabled |
| `--tolerance <0-441>` | RGB distance still keyed | `90` |
| `--mode <flood\|global>` | border-connected vs every match | `flood` |
| `--no-key-guard` | drop the magenta-lean check | guard on |
| `--no-despill` | keep magenta fringe | despill on |
| `--alpha-threshold <n>` | snap alpha below n to 0 | `96` |
| `--smooth` | bilinear resize, keep soft alpha | off (pixel snap) |
| `--no-trim` | keep the full cell | trim on |
| `--no-bleed` | skip edge colour bleed | bleed on |
| `--no-pack` | stop after `frames/` | pack on |
| `--padding <n>` | atlas padding | `2` |
| `--max-size <n>` | atlas max width/height | `2048` |

## Using the atlas in PixiJS v8

```ts
import { AnimatedSprite, Assets, Sprite } from 'pixi.js';

const sheet = await Assets.load('/assets/van/spritesheet.json');

const van = new AnimatedSprite(sheet.animations.walk);
// Pixi does not apply the JSON `pivot` automatically — set the anchor explicitly.
van.anchor.set(sheet.meta.anchor.x, sheet.meta.anchor.y);
van.animationSpeed = sheet.meta.fps / 60;
van.play();
container.addChild(van);

// Static frame
const still = new Sprite(sheet.textures['frame_0']);
still.anchor.set(sheet.meta.anchor.x, sheet.meta.anchor.y);
```

Scale sprites with `van.scale.set(tileSize / sheet.meta.cellSize.w)` rather than resizing the
source, and keep `texture.source.scaleMode = 'nearest'` when the art is pixel art.

## Generator prompt that pairs with this script

```
Generate a 2D pixel art sprite sheet of a delivery van, arranged in a clean 3x1 vertical grid
with equal spacing, no gutters between cells. Top-down view, nose pointing NORTH (up) in every
cell, 3 animation states: idle, carrying a parcel, stranded (desaturated). Crisp 16-bit style,
no anti-aliasing, no outlines, solid flat #FF00FF magenta background, no ground shadows, no
text, no labels, no borders.
```

For the non-pixel 2.5D city sheets in [the asset prompt](../../docs/delivery-pixijs-asset-prompt.md),
run with `--smooth` so the soft shading survives; the keying and packing steps are identical.
Those sheets are top-down and north-facing as well, because the game data has no vehicle heading.

## Limits

- It does not call an image model and it does not remove backgrounds from photos; it keys a
  known flat colour.
- It assumes no gutters between cells. A sheet with separator lines needs `--no-trim` plus
  pre-cropping, or a regenerated sheet.
- Trimming uses one shared box; a sprite that legitimately leaves the frame in one pose is
  clamped by the cell bounds, not extended.
- Keying is RGB-distance based. A wildly inconsistent generator background (gradients, vignettes)
  needs `--mode global` and a higher tolerance, and may still leave halos; fix the prompt first.
