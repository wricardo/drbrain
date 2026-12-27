# Delivery PixiJS prototype

## Goal and boundary

Evaluate PixiJS as a presentation layer for real Delivery sessions, not as a second game engine. The 2D HTML map was the default when this prototype was written; **3D city** is now the default (see `docs/board-3d.md`). Choose **Map renderer → 2D PixiJS prototype** on a live session or replay; choose **2D tiles** to unmount it. No session, GraphQL, generated code, or backend changes are required.

The first experiment deliberately keeps existing HTML hit targets, vehicle badges, routes, selection rings, order indicators, kitchen queues, customer relationships/win-back, disruptions, build previews, and controls. Pixi replaces terrain and vehicle artwork beneath those layers. This preserves interactions and accessible labels instead of rebuilding them in a canvas. It is **not a DOM-reduction or performance claim**. Keyboard behavior remains the existing map/page behavior, not a new spatial-navigation scheme.

## Research findings and decisions

Research checked against PixiJS 8.23.0 (the installed dependency starts at this version).

| Concern | Evidence and prototype decision |
| --- | --- |
| Svelte/SSR | Pixi v8 uses async `Application.init`. Import Pixi only inside a synchronous `onMount` callback's async initializer. Check disposal after import and init; destroy a successfully initialized late result without attaching its canvas. Never destroy an application while init is pending. [Application](https://pixijs.com/8.x/guides/components/application), [versioned source](https://raw.githubusercontent.com/pixijs/pixijs/v8.23.0/src/app/Application.ts), [Svelte lifecycle](https://svelte.dev/docs/svelte/lifecycle-hooks) |
| Renderer | Prefer WebGL; no WebGPU requirement, physics, worker, or game-engine wrapper. Initialization/context loss exposes an error and retains/restores the current map. [Renderers](https://pixijs.com/8.x/guides/components/renderers) |
| Scene graph | Separate terrain and fleet containers; stable vehicle nodes keyed by ID. Reuse `GraphicsContext` geometry by terrain glyph and vehicle class/state. Move nodes rather than rebuilding vehicle geometry per frame. Terrain rebuilds only when normalized rows/dimensions or theme change. Car digits normalize to road for terrain invalidation because server rows overlay cars. [Graphics](https://pixijs.com/8.x/guides/components/scene-objects/graphics), [performance](https://pixijs.com/8.x/guides/concepts/performance-tips) |
| Assets | Start with local vector geometry: no external art download, asset cache, font atlas, or spritesheet dependency. A later art pass can replace contexts with atlas-backed sprites without changing authoritative state. Text and semantic badges stay HTML; no per-tick canvas text rasterization. [Text](https://pixijs.com/8.x/guides/components/scene-objects/text/canvas) |
| Animation | Absolute `performance.now()` interpolation of confirmed, adjacent positions only. First appearance and discontinuous/multi-tile moves snap; no invented route, diagonal shortcuts, extrapolation, or local simulation. Repeated snapshots at the same target do not restart animation. Existing `moveMs` supplies duration, capped at 600 ms. |
| Idle/battery | Private application, `autoStart: false`, manual renders on updates; RAF runs only while a vehicle is interpolating. Hidden-page and reduced-motion handling snap to confirmed positions. No backend pause command. [Application](https://pixijs.com/8.x/guides/components/application), [page visibility](https://developer.mozilla.org/en-US/docs/Web/API/Page_Visibility_API), [reduced motion](https://developer.mozilla.org/en-US/docs/Web/CSS/@media/prefers-reduced-motion) |
| Resize/high DPI | Match the existing reactive map tile size and explicit map dimensions, `autoDensity: true`, DPR capped at 2. Parent sizing already tracks window resize, so no second competing resize policy. The built-in ResizePlugin should not be assumed to observe arbitrary element layout changes. [ResizePlugin source](https://raw.githubusercontent.com/pixijs/pixijs/v8.23.0/src/app/ResizePlugin.ts) |
| Theme | Read resolved existing Delivery CSS palette tokens; rebuild shared geometry when the root theme changes. No duplicated hex palette. |
| Input | Keep HTML hit targets and handlers; canvas is pointer-transparent and `aria-hidden`, scene `eventMode = 'none'`. Preserve stacked-car cycling, command permission checks, tooltips, and native focus handling. Avoid a second overlapping accessibility tree. [Events](https://pixijs.com/8.x/guides/components/events), [accessibility](https://pixijs.com/8.x/guides/components/accessibility) |
| Cleanup | Cancel RAF; disconnect observers and media/visibility/context listeners; destroy scene consumers before owned shared graphics contexts. Do not destroy globally shared textures. [Resource management](https://pixijs.com/8.x/guides/concepts/garbage-collection) |
| Camera | No `pixi-viewport` dependency: initial framing and map scrolling remain unchanged. A transformed camera cannot be added independently of the retained DOM overlay coordinates. [Viewport API](https://viewport.pixijs.io/api/) |

## Prototype architecture

`Map.svelte` owns the opt-in selector and readiness/error state. The existing map stays visible until the first successful Pixi render. `PixiMap.svelte` owns browser-only GPU lifecycle, cached geometry, vehicle reconciliation, and render-only interpolation. Snapshot data flows downward only; canvas code issues no mutations.

The normal HTML tile art becomes transparent after readiness; it retains labels, hover titles and click actions. HTML vehicle icons/backgrounds are hidden while their focusable buttons, selection outlines, numbers, assignment/cargo cues and auto-run labels remain. The fallback is the actual existing renderer, not a fake canvas state.

## Full-page preview

With the Pixi renderer selected, **Full page** turns the map card into a viewport overlay and
recomputes the tile size from the window alone (no HUD/side-panel reservation), so the whole city
fits at the largest size available. Escape or the same button exits; body scroll is locked while
open. The mode closes automatically if the renderer falls back or changes. It enlarges the same
live map — HTML hit targets and overlays stay aligned because they share the tile size.

## Acceptance and evaluation

The prototype must load real session data, retain the current default, switch both ways without resetting a session, render revealed terrain/vehicles without exposing fog, reflect theme/viewport changes, preserve gameplay actions, and leave no canvas behind when disabled. Evaluate desktop and mobile, both themes, manual movement and streamed ticks, repeated toggling, and reduced motion. Existing map regressions cover customer/order/disruption/build behavior; browser inspection covers WebGL integration.

Known experimental tradeoffs: the full HTML map remains mounted, terrain is rebuilt as a layer when revealed geometry changes, retained DOM rings may differ slightly in animation timing from RAF vehicles, sprites are schematic rather than final vehicle artwork, DPR is chosen at mount, and no new pan/pinch camera is introduced. Do not infer a speedup from GPU rendering alone.

A production cutover would require measured frame/CPU/memory and bundle costs on representative cities, deliberate spatial keyboard navigation, one world-coordinate input surface, and migrated semantic overlays before deleting HTML tiles. For Pixi input, use one hit area and `event.getLocalPosition(world, point)`; do not multiply mapped coordinates by DPR. A pan/zoom experiment also needs coordinated overlay transforms, pointer-cancel/up-outside handling, non-gesture zoom/reset controls, and scroll-friendly touch behavior. These are evaluation criteria, not hidden requirements of this isolated POC.

## Validation on 2026-11-26

- Isolated browser harness loaded real session `80c10517e15394a7` from the running backend using a compatible minimal query. Actual WebGL terrain and fleet were inspected at 1440 × 900 and 390 × 844 in light and dark themes. Mobile document width stayed 390 px. Disabling removed the canvas (0); enabling restored exactly 1.
- A real `deliveryMoveCar` followed by one running server tick moved `car_1` from `(3,3)` to `(3,2)`; the refreshed snapshot rendered successfully. The QA session was left paused at tick 1. Repeated snapshot reload was exercised. This was not a subscription or complete gameplay-flow test.
- The temporary route/harness was removed after inspection. No backend restart, code generation, or shared production web-build replacement was performed.
- `npm run check` failed with 27 errors and one warning from the shared workspace: missing generated Delivery types/fields, an undefined `closures` reference in the existing map legend, and unrelated test typing. It reported no diagnostic in `PixiMap.svelte`.
- Focused `Map.test.ts` and `MapLateMechanics.test.ts`: all 15 tests stop at the existing undefined `closures` reference. That unrelated source was left untouched.
- The actual live page's create-session request returned HTTP 400 against the running backend; the source queries and running schema differ. Full integrated gameplay, renderer fallback on actual GPU loss, reduced-motion emulation, and subscription-driven animation therefore remain unverified. Browser harness proof establishes the isolated renderer, not full integration readiness.
