# DrBrain Delivery

A catalogue of cities with an endless-escalation delivery game on top. You run a
courier business: customers order from kitchens (pickup), your cars carry the
food across the grid (dropoff) on a limited battery, and a checking account that
always has bills due decides how long you last. Demand always exceeds supply, so
the core skill is triage: what to serve, what to decline, and which customers and
districts to keep happy. Each tier of the city adds one new decision; after the
authored tiers the city keeps growing procedurally under stacking ascension
modifiers until even a strong player or agent goes bankrupt. The score is how far
you got and how well you ran the business.

Four builtin cities ship (`city`, `saopaulo`, `saopaulo2`, `sandbox`); players can create,
publish and start sessions on their own cities. You start with one scooter and
drive it by hand, one tile at a time, through the dashboard or the API; as you
grow, licensed automation takes over the driving and then the dispatching (see
§"Progression").

See [IDEA.txt](IDEA.txt) for the original design. This README tracks what
actually exists.

## Status

What exists today:

- **Triage.** Queue depth follows the visible customers and the pressure curve,
  never the size of your fleet. You choose what to serve and what to decline
  (`deliveryDeclineOrder`), and customer satisfaction, per-district reputation
  and win-back reward or punish those choices.
- **Tiers and mechanics.** Each shipped city climbs eleven authored tiers; every
  tier unlocks named mechanics (`engine/mechanics.go`) and reveals a district.
  Tier 0 is a tutorial. After the last authored tier, generated districts with
  ascension modifiers continue forever (§"Endless city").
- **Pressure.** One scalar, `P`, drives demand, cooldowns, deadlines, rewards,
  costs and disruptions (§"Pressure").
- **Economy.** Wages, maintenance, rent, credit and interest are active from tier
  0. A standard run ends in bankruptcy, a relaxed run never does, and
  `deliveryRetire` ends a run on demand.
- **Score.** Tier, net capital including fleet resale, and the on-time rate,
  frozen when the run ends and ranked on a public leaderboard
  (§"Progression").
- **Automation.** Two separately bought licences, via `deliveryBuyLicense`
  (§"Route planner and auto-run"): `ROUTE_PLANNER` (drive-to) and `AUTOPILOT`
  (auto-run). Assignment is always manual; once assigned, an autopilot car
  drives itself.
- **Content.** Kitchen preparation, express, bulk, cold-chain, scheduled, batch
  and VIP orders, daily rush hours, vehicle access rules, contracts,
  infrastructure builds, depot cargo transfer and forecast disruptions.
- **Platform.** GraphQL API with owner tokens, session persistence with rehydrate
  and a per-session ticker, a replayable tick log, history projections, a
  SvelteKit dashboard, and an offline harness (`sim`, `perfect`, `oracle`,
  `beam`, `escalation`) for balance evidence.

GraphQL only (no REST). The canonical schema is `graph/schema.graphqls` at the
repository root; `games/delivery/graph/schema.graphqls` is generated from it and
must not be edited. `go run ./cmd/gentypes -check` fails if the TypeScript client
types are stale. Frontend: 0 svelte-check errors/warnings, plus a headless-Chrome
test that verifies rendering, keyboard driving, and that nothing is clipped.

Concurrency lives in `game/session`, not the engine: the engine is
single-threaded and mutex-free, sessions serialise access through `Do(fn)` and
own the ticker goroutine. That is what keeps every game rule testable without
racing.

Known defects, with the measurements that reproduce them, are recorded in
[docs/known-issues.md](docs/known-issues.md). Owner and status live in the
`drbrain-delivery` beads board (`bd list`), not here — this README describes how
the game works, not what is currently broken.

Client types are generated from the schema by `cmd/gentypes`
(`web/src/lib/graphql-types.ts`), so the TypeScript cannot drift from the server.

**All content is intended to be reachable.** Every shipped tier can be reached
from a fresh start by meeting its requirements, and every tier opens districts,
vehicle classes and mechanics that are actually usable;
`TestEveryTierIsReachable`, `TestEveryMechanicIsUnlockedByTierTen` and
`TestRevealedDistrictsBecomeReachable` guard that for all four shipped maps.
Not built: MCP tools (deliberately skipped).

## Progression

The job changes as the city grows:

- **Courier.** One scooter and a few customers: you assign orders, queue steps
  and watch the battery yourself. Tier 1 adds paid charging; tier 2 of the
  default city adds decline, customer satisfaction, district reputation and the
  route-planner and autopilot licences.
- **Fleet.** Vans, trucks and e-cargo bikes make the fleet bigger than you can
  drive by hand. The route-planner licence lets a car take a destination; the
  autopilot licence, which builds on it, means assign → drive → deliver happens
  without steering: your attention goes
  to which car takes which order and which orders to decline. Deciding that is
  the game: nothing assigns orders for you.
- **Operator.** Tier 10 of the default city widens the problem: contracts,
  infrastructure and hub-and-spoke transfers, cold-chain and scheduled work, and
  which districts to grow into. The licence is bought with `deliveryBuyLicense`
  once a tier unlocks it.

Progression is automatic and free. Each tier opens by itself the first tick its
requirements are met (§"Tiers"), so the ladder is a schedule you keep up with
rather than a purchase you save for. Pressure combines the tier with the time
spent in it, and costs rise with it, so waiting does not freeze difficulty and
money stays scarce at every stage. New districts,
customers and kitchens spread the work across the city; after tier 10 each tier
generates one more district (§"Endless city").

A **run** is one session from tick 0 until it ends. In standard mode (the
default) it ends in bankruptcy when, at a month boundary, the balance is below the
negative credit limit after bills (§"Credit, bankruptcy and run results").
`deliveryRetire` ends a run on demand. Relaxed mode, chosen with
`deliveryCreateSession(mode: RELAXED)` and immutable afterwards, has no interest
and no bankruptcy; it is flagged on the score and ranked separately. Once a run is
over the world is frozen: reads still work and every mutation fails with
`GAME_OVER`.

The **score** rewards the tier you reached, the capital you built (fleet resale
included) and your on-time rate; it is frozen as `finalScore` when the run ends.
The formula is the Score bullet of §"Engine rules encoded so far". The
**leaderboard** ranks finished runs per city, mode and optionally exact seed
(§"History projections"). The same seed gives the same city, so a retry on the
exact seed is a fair comparison for humans and agents alike.

## Pressure

`P = tier + pressure.alpha_per_month × (tick − tier start tick) / ticks_per_month`.
The tier start tick is the last applied tier's tick (0 at tier 0); the snapshot's
`pressure` is derived, not saved separately. Buying a tier resets its time term,
so a long stay can make the pre-purchase P higher than the next tier's starting P.
Pressure keeps growing after the last authored tier.

Each curve in `pressure.curves` evaluates
`clamp(base + per_p × P, min, max)`:

| Curve | Effect |
|---|---|
| `target_per_customer` | Target live orders: `max(1, round(visibleCustomers × curve(P)))`, independent of fleet size and with no separate hard cap. |
| `cooldown_scale` | Scales each customer's base cooldown and jitter; the resulting interval has a 1-tick floor. |
| `deadline_slack` | Route-time multiplier used to quote order deadlines. |
| `reward_multiplier` | Multiplies the base reward before quantity and distance adjustments. |
| `cost_multiplier` | Scales operating costs and infrastructure build prices. |
| `disruption_rate` | Expected disruption count per configured window. |

`pressure.max_spawns_per_tick` bounds ordinary spawning toward the target, with
distinct eligible customers in a tick; forced-first and anti-dead-air spawning
remain. Each eligible kind evaluates its weight and optional size ceiling
directly at P; no quantity-band progress remains. Individual curves can
saturate at their configured bounds even while P continues to rise.

To add a curve, add a typed field to `CurvesConfig`, explicit validation and a
default in `engine/testconfig_test.go`; consumers use typed helpers rather than
string lookup. City JSON migration converts previous pacing settings before
strict decoding, including cities stored in PostgreSQL.

The default city (`maps/city.json`, 34×25) climbs eleven authored tiers, one new
mechanic each; a tier's district is where that mechanic is on show. Tier 0 is a
tutorial: one scooter, one kitchen and two customers in a 10×10 old town, with
the rest of the map hidden. Economy, credit and bankruptcy are on from tier 0,
so money matters from the first minute. A tier is eligible once its `min_tick`,
`min_deliveries` and `min_reputation` are met, and it applies itself for free on
that tick.

| Tier | Title | Needs (tick / deliveries / rep) | Unlocks | Opens |
|---|---|---|---|---|
| 0 | Old Town | — | economy, credit | depot, Pizza Palace, 2 customers |
| 1 | River Charge | 240 / 5 / – | charging purchase | riverside, charger, pharmacy, 2 customers |
| 2 | Harbour Gate | 700 / 20 / 3.0 | decline, satisfaction, district reputation, route planner | bridge, harbour, fish market, 3 customers |
| 3 | Market Row | 1200 / 45 / 3.5 | express orders, vehicle modifications | market quarter, **van** class |
| 4 | Food Court | 1900 / 80 / 3.5 | kitchen prep time and throughput | two single-slot kitchens |
| 5 | Downtown | 2700 / 130 / 3.5 | bulk orders, vehicle access rules | downtown (bike lanes, peak truck ban), **truck** class |
| 6 | Business District | 3600 / 190 / 3.5 | daily rush hours (calendar) | offices |
| 7 | Industrial Park | 4600 / 260 / 3.8 | contracts, kitchen economics | warehouses, canteen |
| 8 | Freight Yard | 5700 / 340 / 3.8 | infrastructure builds, cargo transfer | second depot `d_yard`, **e-cargo bike** class |
| 9 | The Hills | 6900 / 430 / 4.0 | forecast disruptions | hills with rough ground |
| 10 | Operations Centre | 8200 / 530 / 4.0 | cold-chain, scheduled, batch and VIP orders, procedural growth | depot bays |

After tier 10 the city grows by one generated district per tier, each with its
own ascension modifier (see §"Procedural growth"). Both São Paulo maps carry the
same blocks and the same eleven tiers but unlock mechanics in their own order
(São Paulo II compresses the arc around its three districts) and must reach every
mechanic by tier 10; `TestEveryMechanicIsUnlockedByTierTen` enforces it for all
four maps, and `TestDefaultCityFollowsTheEpicArc` pins the default city's order.

Vehicle classes are gated by tier grants and fleet size is money-limited: the
depot accepts any number of cars. The run starts with one scooter; every
additional vehicle, including a second scooter ($250), is bought.

| Class | Hold | Price | Opens at | Notes |
|---|---|---|---|---|
| Scooter | 4 | $250 | start | 1–3 boxes |
| Van | 24 | $600 | tier 3 | multi-order loads |
| Truck | 40 | $2100 | tier 5 | 30–40 boxes; no rough ground; banned from downtown at rush hour |
| E-cargo bike | 10 | $450 | tier 8 | rides bike lanes, ignores street works |

## The UI

The shared SvelteKit app lives in `web/`; the delivery routes are
`web/src/routes/delivery/`. From the repository root:

```bash
just build-web     # npm run build -> web/build
just restart       # regenerate schema, rebuild web + binary, serve detached
```

Then open http://127.0.0.1:8181/delivery/ (the root `justfile` defaults to port
8181; `just port=8081 restart` changes it). The server refuses to start on a port
already in use rather than deferring to the process holding it.

- **Start screen** lists your saved cities with tick, deliveries, reputation and
  money, or says plainly that there are none yet.
- **Drive** with `w a s d`, the arrow keys, or the on-screen D-pad (so mouse and
  touch work). A direction key queues one step for the selected car; the clock
  applies it on the next tick.
- **The clock is the only thing that advances the world.** Sessions start paused,
  so nothing moves until you pick `1×`, `2×` or `4×` in the header. Queue steps
  for each car first, then resume the clock: all of them resolve together, one
  queued step per tick. There is no manual tick in the UI or the API.
- **`c`** cycles cars (Shift+C goes backwards), **`p`** pauses/resumes.
- **The `clear` link** next to the queued count drops the selected car's queue
  when traffic or a closure invalidates the plan.
- **[cities]** is a button in the header, not a key: it saves and returns to the
  picker.
- **Clicking an order** outlines its kitchen and customer on the map, so you can
  see where the job actually goes.
- The city map uses storefront, house, charger and depot icons. Red marks a
  customer's unassigned order; blue marks an assignment awaiting pickup and
  amber marks cargo in transit. Customers with both unassigned and active
  assigned orders show both indicators. Unexplored tiles remain impassable.
- The assigned fleet number appears at the kitchen until pickup and at the
  customer until delivery. Shared locations list all relevant fleet numbers.
- The whole dashboard fits the viewport: panels scroll internally, the page
  never does.
- **How to play** (`/delivery/how-to-play`) is the player-facing guide: the core
  loop, every action with its app control and mutation, and the clock, map,
  order, battery, money, reputation, tier, fleet, mode, economy and automation
  rules. It loads the selected city's `cityConfig`, so its numbers (prices,
  rewards, operating costs, resale, tier ladder and district pay model) follow
  the map.
- **Panels follow the unlocked mechanics**: orders (assign, decline), tiers
  (requirements and what is still outstanding), districts and satisfaction,
  economy and credit, the monthly report and ledger, contracts, the disruption
  forecast, build toolbar, cargo transfer and automation (licences and rules).
  Win-back is on the map, and **Retire** is in the header. A finished run shows
  its frozen score and offers a new run, an exact-seed retry and analytics.
- **Leaderboard** (`/delivery/leaderboard`) filters by city, mode, seed and
  finished-only.
- **[analytics]** overlays up to six saved sessions on one tick axis: cash,
  delivered boxes, reputation, a wall-clock timing series, fleet size and a
  per-vehicle-class census, order counters and per-tick levels (open,
  unassigned, carrying, on-time streak), and money-flow by category including
  the wage/maintenance/rent split of operating costs. It reads the indexed
  history projection, not the live session, so the last point can lag by one
  autosave interval. Reputation before the ledger migration has no history and
  starts at the session’s current value; the per-tick levels and the fleet
  census start at the first tick recorded after their tables existed.

**Sessions start paused.** A live clock would expire orders while the player was
still reading the screen. Unpausing is available but off by default; agents and
spectators can drive the clock at 1×/2×/4×.

This holds for a **loaded** city too: restoring a save that was running comes
back paused, and the client opts in to the clock explicitly. Verified against a
live server — create, `setSpeed(2)`, save, unload, reload reports
`paused: true, speed: 0`.

The UI is optional. Without `web/build` (or with `DRBRAIN_STATIC_DIR` pointing at
a missing directory) the server runs API-only and logs which directory it looked
in — the game is fully playable over HTTP either way.
Car prices are served by the API (`car_classes`), never hardcoded in the client.

### Verifying the UI

```bash
cd web && npx vitest run src/lib/delivery/Map.test.ts   # map rendering + keyboard driving
```

This is not a screenshot test. It dispatches real key events and asserts the
car's on-screen position changed, so a broken keybinding fails the check. It
also fails on console errors, failed requests, a page that scrolls (panels
should scroll, not the document), or a bottom panel clipped by the viewport.

## History projections

`platform_sessions` remains the authoritative session snapshot: one JSON payload
per session, loaded and saved as one aggregate. The payload carries the city
document the run was created from (`city_config`), so a reload rebuilds the same
geography even if the catalogue city was edited or republished afterwards.
Payloads written before that field existed fall back to the catalogue once and
are frozen by their next save. Analytics must not parse that
bytea on every request, so the save path also maintains indexed derived tables:

|table|contents|
|---|---|
|`delivery_sessions`|current city/account, tick, money, reputation, ledger watermarks and run mode/seed/tier/score/end state|
|`delivery_cash_entries`|append-only checking-account rows keyed by `(session_id, seq)`|
|`delivery_order_history`|one row per order, keyed by `(session_id, order_id)`|

The projection runs after a successful save or autosave and is best-effort:
history failure never turns a saved session into an error. Cash is incremental
by `seq`; orders are upserted only when their signature changes. A reload seeds
both watermarks from the tables, so a restart does not replay the whole ledger.
Terminal orders never regress to an open state.

Analytics also charts the decisions this game is made of, so a player can tell
whether a trade-off paid: `NET_WORTH` and `SCORE` are per-tick levels captured by
the tick hook (`delivery_order_ticks.net_worth`/`score`, migration 019), and one
spend/income series exists per lever — `VEHICLE_UPGRADE_SPEND`, `LEASE_SPEND`,
`GIG_SHARE_SPEND`, `INSURANCE_SPEND` against `INSURANCE_COVERED`,
`BUSINESS_SPEND` against `BUSINESS_INCOME`, `GUARANTEE_BONUS` and `SURGE_BONUS`.
They are cash-kind sums, so a new ledger kind is charted without a new table. The
`decisions` chart group on the analytics screen is where they are shown.

Rebuild the derived tables from the authoritative payloads at any time:

```bash
DRBRAIN_DATABASE_URL=... drbrain backfill-delivery-history --dry-run
DRBRAIN_DATABASE_URL=... drbrain backfill-delivery-history
```

The public `delivery { leaderboard(cityId: "city") { rank sessionId score seed } }`
query reads this projection. `mode` defaults to `STANDARD` (relaxed runs rank
separately), `finishedOnly` defaults to true (only retired or bankrupt runs; false
includes live runs at their current score), `seed` optionally selects one exact
seed, and `limit` defaults to 20, capped at 100. Scores sort descending; creation
time and id break ties deterministically. Public account display names are shown
only while the profile is public. Seeds travel as the label text the run was
created with — any string up to 64 characters — and the same text filters the
leaderboard, so `seed: row.seed` re-reads that board.

New saves capture their exact score and tier. Rebuilding older finished saves
keeps their recorded final score. Older unfinished payloads did not embed their
city config, so rebuilding their score uses the same current-city restoration
path as loading them; configure `DELIVERY_CITY`/`DELIVERY_CITIES_DIR` as for the
server. A missing or invalid city is reported, never replaced with a zero score.

## Per-tick snapshots

`delivery_tick_snapshots` is the replayable tick log: one row per completed
tick, keyed by `(session_id, tick)`, written from the engine tick hook rather
than from the autosave path. It exists so intra-save history — car positions,
order assignments, battery, cargo — can be inspected after the fact; the
authoritative save still holds only the latest state.

`state` is a compact `engine.SavedState`: cars, live orders, balances, counters
and spawner memory. The append-only cash/reputation statements, the retained
event feed and terminal (done, expired or declined) orders are **not** duplicated per
tick; they already have their own tables (or are rolling logs), and copying
them would make storage quadratic in session length.

The writer is asynchronous and never blocks the clock: a queue overflow drops
frames and logs once. There is no retention window: every tick is kept for the
life of the session and rows are deleted only with their session. Because a
session ticks before its first save, there is no foreign key to
`platform_sessions`; cleanup is explicit in `Manager.Delete`.

The same writer also appends one small gauge row per tick to
`delivery_order_ticks`: open, unassigned and carried order counts plus the
on-time streak. That table is
what the open/unassigned/carrying/streak analytics charts read. It is likewise
kept in full for the life of the session. Neither table is backfilled; both
start at their first recorded tick.

The writer also records the fleet census into `delivery_fleet_ticks`: one row
per car class present at that tick plus a whole-fleet total row. Fleet size is
a level the cash ledger cannot rebuild (a resale cancels a purchase), which is
what the fleet-size and vehicles-by-type charts read. Same lifetime rules: kept
for the session, never backfilled.

Read them with `delivery { tickSnapshots(sessionId, fromTick, toTick, afterTick,
limit) }` (inclusive bounds, exclusive keyset cursor, limit capped at 500) or
`Manager.TickSnapshots` in Go. Each frame carries `city` and `closures`, which
`Session.FrameView` rebuilds by replaying the frame's tier log over the
session's original config; without that a replay would draw today's grown map
under an early tick.

The player lives at `/delivery/replay/<sessionId>` (linked as **Rewatch** from
the session list and the live header). It pages 500 frames at a time, plays
from tick 1 with a scrubber and 1×–8× speeds, and deep-links a position with
`?tick=N`. What it can show is bounded by the log: sessions recorded before the
tick hook, or by an older build that still pruned, have no early frames and
cannot be backfilled.

The backfill is idempotent. Delete `delivery_*` rows freely if a projection needs
to be rebuilt; the session payloads are the source of truth.

## Quick start

From the repository root:

```bash
just restart      # regenerate schema, build web + binary, serve detached on :8181
just stop         # stop the detached server
go test ./...     # all Go tests
```

The delivery engine tools are a small CLI under `games/delivery/cmd/drbrain`:

```bash
go run ./games/delivery/cmd/drbrain map -f games/delivery/maps/city.json
go run ./games/delivery/cmd/drbrain play games/delivery/maps/city.json
go run ./games/delivery/cmd/drbrain sim -f games/delivery/maps/city.json -ticks 3000
```

`just restart` serves every game on http://127.0.0.1:8181/delivery/ (change the
port with `just port=8081 restart`). The server refuses to start on a port
already in use rather than deferring to the process holding it; the guard reports
what is actually listening (`by a running DrBrain server (health "ok")`) so a
stale process is the obvious suspect.

```bash
curl -s -X POST http://127.0.0.1:8181/graphql -H 'Content-Type: application/json' \
  -d '{"query":"mutation { deliveryCreateSession(id:\"demo\", seed:\"7\") { session { id paused } ownerToken } }"}'
```

Interactive playground: http://127.0.0.1:8181/graphql/playground
Full reference: [docs/graphql.md](docs/graphql.md).

**GraphQL is the only transport.** There is no REST API. The canonical schema is
`graph/schema.graphqls` at the repository root: gqlgen generates the Go types from
it and `cmd/gentypes` generates the TypeScript client, so neither side can drift.

## CLI

```
go run ./games/delivery/cmd/drbrain map  [-f maps/city.json] [-reveal-all] [-stats]
go run ./games/delivery/cmd/drbrain play [city.json]
go run ./games/delivery/cmd/drbrain sim  [-f city.json] [-ticks N] [-every N] [-seed N] [-report text|json|none] [-out PATH]
go run ./games/delivery/cmd/drbrain perfect [-f city.json] [-ticks N] [-every N] [-seed N] [-v] [-handback] [-report text|json|none] [-out PATH]
go run ./games/delivery/cmd/drbrain oracle [-f city.json] [-ticks N] [-every N] [-seed N] [-v] [-report text|json|none] [-out PATH]
go run ./games/delivery/cmd/drbrain beam  [-driver perfect|oracle] [-f city.json] [-ticks N] [-seeds 1..8] [-width N] [-rounds N] [-out PATH]
go run ./games/delivery/cmd/drbrain escalation [-driver sim|perfect] [-f city.json] [-ticks N] [-seeds 1..48] [-parallel N] [-out PATH]
```

The defaults (`maps/city.json`) are relative to the working directory, so from
the repository root pass `-f games/delivery/maps/city.json`.

`go run ./games/delivery/cmd/drbrain play` is manual driving, one tick at a time:

```
w a s d   queue a move for the active car (north/west/south/east)
tab       switch active car
t / ttt   advance one / three ticks
.         print car status
q         quit
```

Queuing a move does **not** advance the clock — that is deliberate, and the API
behaves the same way. You can queue moves for several cars, then resume the
clock and all of them step together, one queued step per tick. This CLI is the
only place with a manual tick: the GraphQL API has no `tick` mutation.

`go run ./games/delivery/cmd/drbrain sim` drives a scripted bot through the same
public engine API a client uses and prints a pacing table. The bot is a measuring
instrument, not an AI: it serves the oldest open order, declines work it cannot
serve profitably once decline is unlocked, buys cars and the next tier when a
reserve of operating-cost runway allows, and sells idle cars. It exists to answer
"is the queue starved or drowning?" with numbers. This is the shape of
`-ticks 1000 -every 500` on the default seed; the digits are illustrative and move
with every pacing change, so run the command rather than quoting them:

```
  tick  open   tgt  deliv  late expired  strand   money    rep  box  cls
   500     2     2     15     0       1       0    1016   4.69    3    0
  1000     1     4     33     0       6       0    1317   4.16    3    0
```

After the table it prints a summary: deliveries, expiries by stage, orders
spawned, money, reputation, tows, cars, the score and the tier ladder with applied
tiers marked `[x]`. `open` tracks `tgt` when the fleet can keep up; `tgt` follows
the configured pressure curve and visible customer population.

That command prints the final row **twice**: the loop emits a row whenever
`tick % every == 0`, and then a row is printed unconditionally after the loop.
So whenever `ticks` is an exact multiple of `every` the same line appears twice in
a row. It is one run, not two — do not read a duplicated final row as evidence the
harness ran twice, and do not paste it into a doc as two samples.

`open` is live orders, `tgt` is the engine's actual demand target
(`World.TargetActive()` — `max(1, round(visibleCustomers × target_per_customer(P)))`),
`box` is the box count of the **largest open order** (so the table shows larger
sizes appearing once bulk unlocks), and `cls` is the number of **active street
closures** — not a car class index, despite the name.

`go run ./games/delivery/cmd/drbrain perfect` is the same harness with a planning
driver instead of the reactive bot, and is the ceiling to read the sim against. It
takes the same `-f`, `-ticks`, `-every` and `-seed`, plus `-v` to log
assignments, purchases and every expiry, and prints the same table (with `cars`
and `blocked` in place of `box` and `cls`) and a summary that adds **expiries by
cause** and how many of them were avoidable.

What it does that the sim bot does not (`cmd/drbrain/perfect.go`): every car keeps
an ordered stop list and a committed route across ticks; routes are planned in
space and time against every other car's route, so a one-car tile is never
double-booked and a head-on swap, which the engine refuses, is never planned; new
orders are inserted at the cheapest place in the cheapest car's tour after
simulating legs, battery (ground tiles cost more battery than time), charge
detours, hold space and every deadline; idle cars park on the depot; and spare
money buys chargers where they cut the trip to charge the most (while the gain
stays above its threshold). Like the sim bot it declines orders it cannot serve
after decline unlocks and sells surplus cars; tiers need no action from it,
because the city applies them itself. It still sees an order only when the engine raises it, so it is a ceiling
for planning, not an oracle.

The summary classifies an expiry as `unavoidable` only when nothing in the fleet
could carry the order and no balance could buy a vehicle that could; every other
expiry is an avoidable planner or content fault, not demand.
`TestPerfectPlayerOnTheSaoPauloMaps` runs it for 3000 ticks on both São Paulo
maps and tolerates at most two avoidable expiries, twenty refused moves and two
tows; run `perfect` on any map you change.

Distance exposed three planner faults worth remembering when reading its output.
A car kept a charge decided for its old tour and drove across the map to charge
before a pickup next to it. A kitchen with one access tile left two cars each
waiting for the other, because the car with the nearer deadline planned first and
the one inside then had no way out. And a car was recharged to full at a charger
from which it could not set off, because the address was more than one battery
plus its reserve away.

`-handback` lets a car return an order it has not collected to the queue when its
tour would now reach the customer late, so another car can take it. The engine
re-quotes an order's deadline only on its first assignment and keeps it
afterwards, so handback buys no extra time: the order the first car gives up on
has to be delivered by another car against the deadline it already had. It stays
**off by default**.

### The oracle (teleport) driver

`go run ./games/delivery/cmd/drbrain oracle` is the same planning driver with
travel skipped. Cars keep a plan; each tick the car is moved to the first stop of
that plan instead of driving there, and the battery the skipped route would have
cost is deducted. The last step of every pickup and dropoff is a real move
through the engine's mover, so the pickup, the dropoff, the payment, the
reputation change and the customer cooldown all run the real code; charging is
the engine's, tick by tick, at the tile's real rate.

It answers a different question from `perfect`. `perfect` asks how well this
policy drives and pays for the answer in traffic (a `legSlack` on every leg, a
real wait, one car per tile); `oracle` asks how much is left in the game when
route length is the only cost, so it sets `legSlack` to zero and removes
contention. Its numbers are an **upper bound for any policy whose route lengths
are the real ones**, not an optimum. There is no exact answer to compute: the
order stream depends on which orders are live (`eligibleCustomers` excludes sites
that currently have an order and the draw indexes that filtered list), so
delivering one order changes which order is raised next. A tier bought by the
driver also reveals districts and adds customers at the driver's tick.

Read `perfect` and `oracle` on the same seeds. When neither expires anything the
whole difference is service latency. That is what the spawner rewards: a
customer's cooldown restarts on spawn **and** on completion, so a site's cycle is
service time plus interval, and delivering faster raises the arrival rate. The
planner is therefore not the only constraint on deliveries; arrival rate is too.

The oracle prints a `slips` column: final steps the engine refused because
another car was physically standing there. A handful in 3000 ticks is expected
(the driver plans no contention but cannot place a car on an occupied tile); a
large number would mean it is not modelling something it thinks it is.

```
$ go run ./games/delivery/cmd/drbrain oracle -ticks 3000 -every 1000
oracle: DrBrain City, seed 0x5eed5eed, 3000 ticks, stats every 1000

  tick  open   tgt  deliv  late expired  strand   money    rep cars   slips
  1000     1     4     66     0       0       0    4867   5.00    2       0
  2000     3     9    251     0       0       0   22613   5.00    7       2
  3000     1    12    494     0       0       0   61582   5.00    8       3
```

The digits are illustrative; run the command for current ones.

### The beam search

`go run ./games/delivery/cmd/drbrain beam` searches the harness policy instead of
asking a human which constants are right. The pilot's tuning lives in
`tuning.go` (fleet slack, cash reserve, charger rules, slack cap, battery margin,
handback); `defaultTuning()` reproduces the shipped constants exactly, and a test
pins it to them so a searched change cannot arrive without the tables being
re-measured.

A round takes each tuning in the beam, perturbs each knob one step along its
ladder, scores every neighbour by a full rollout on the real engine and keeps the
best `-width`. It prints the baseline, every round's best, the gain and the
winning tuning, and `-out` writes the same as JSON.

**A candidate is scored on every seed in `-seeds` and ranked by the MEAN**, with
the per-seed rows printed too. Default `-seeds 1,99,0x5eed5eed`; use `1..8`
before proposing anything.

The mean is not the verdict. It can be the residue of one seed gaining a lot while
several lose a little, so the tool also prints every seed's baseline, found score
and gain, and a `VERDICT` line with the per-seed evidence.

The tool therefore states a verdict and requires all three of: a strict majority of
seeds improved; the mean gain exceeds the standard deviation of the per-seed
deltas; and the worst loss is not as large as the best gain. Anything else prints
**NOT supported** and advises keeping `defaultTuning()`. The rule is deliberately
conservative — the cost of a false "supported" is a default changed on luck, and
every published table is measured against that default.

It is a search over a policy, not an exact optimum, and the output says so. Per
tick the action space is per-car moves × assignments × purchases × tier, and the
order stream is coupled to play, so there is nothing exact to compute. That is
why the search runs over the tuning knobs rather than over tick-level actions,
and why `-seeds` multiplies the cost linearly.

A winning tuning is **evidence, not a change**. Propose it against
`defaultTuning()` with the numbers attached and re-run the pinned harness tests;
never apply it silently. If the verdict is NOT supported, the answer is to keep
the defaults.

```
$ go run ./games/delivery/cmd/drbrain map -f games/delivery/maps/city.json
DrBrain City 34x25: 1 kitchens, 2 customers, 1 depots, 0 chargers, items [meds pizza sushi]

..........????????????????????????
.BB.BB.BB.????????????????????????
.BB.BB.KB.????????????????????????
...1......????????????????????????
.BB.BB.BB.????????????????????????
.BB.BB.BH.????????????????????????
```

Legend: `#` water · `B` building · `.` road · `,` ground · `L` bike lane ·
`D` depot · `C` charger · `K` kitchen · `H` customer · `?` unexplored · `X` closed
for works · digits = cars. `-reveal-all` shows the hidden districts.

The `1 kitchens` and `1 depots` in that header are real output, not typos in this
README: `City.Summary()` does not pluralise, so it prints `1 kitchens` and
`1 depots` whenever a count is one. The counts are those of tier 0: later tiers
add their kitchens, customers and chargers when they apply, so the 34×25 map
starts with one kitchen, two customers and no charger inside the 10×10 old town.

## The city

34×25 grid, hand-authored as a street lattice (streets every third row and
column, 2×2 blocks between them) split by a two-wide north–south canal. Only the
10×10 old town is visible at tier 0; eight more districts are hidden until a tier
reveals them (riverside, harbour across the bridge, market, food court,
downtown, business district, industrial park and the hills). One depot, ten
kitchens and twenty-five customers after the tiers, eight chargers, a second depot
from tier 8, one scooter at the start. Kitchens, customers and chargers are
added by tier effects on the tile the tier paves, so each district's content
appears with its mechanic. Downtown has bike lanes and a peak truck ban; the
hills have rough ground. Entities sit on block tiles beside the street, so a
waiting car never blocks through traffic.

Districts are declared as rectangles in `city.json` and start hidden — a hidden
tile renders `?` and is impassable until a tier reveals it. This is what makes
"explore the map" literal; 750 of 850 tiles start hidden. The São Paulo maps
keep their own geography and list their entities from the start, inside hidden
districts.

### District service and daily demand

Global `ledger.reputation` is a display aggregate: `max_reputation` times the
mean of recent terminal outcome scores. With district reputation disabled or
locked it still uses a fixed 100-outcome window and scores on-time 1, late 0.5,
declined 0.5, expired 0 and spoiled 0; pay remains 100% before lateness and tips.
The old global pay bands and fixed delivery/late/expiry reputation deltas are gone.

The optional `reputation` config plus the `district_rep` unlock enables district
pay. Suggested settings are `window: 50`, `global_window: 100`,
`initial_rate: 0.9`, `pay_floor: 0.4`, and `scores` with `on_time: 1`,
`late: 0.5`, `declined: 0.5`, `expired: 0`, `spoiled: 0`. Each customer belongs
to the first containing district in sorted name order, or `"core"` outside all
rectangles. A district's retained outcome mean (or `initial_rate` when empty)
sets its reward share: `pay_floor + (1 - pay_floor) × rate`. Older outcomes age
out as new ones enter. Global reputation uses the configured global window.
Declines carry no cash fine but count as service outcomes; the reputation
statement retains `declined` and `spoiled` reasons for analytics.

Snapshots expose `districts { name rate outcomes payMultiplier customers }` and
each order's `district` and current `payMultiplier`. This is a live quote, not
the historical settlement rate: `paid` remains the actual money received.
There is no `ledger.payMultiplier`.

The optional `calendar` config and `calendar` unlock add repeating rush hours.
`day_ticks` is positive and must divide `ticks_per_month`. `demand_curve` contains
`[fractionOfDay, multiplier]` points with strictly increasing fractions from 0
to 1 and positive multipliers; interpolation is linear. Example:
`{"day_ticks":240,"demand_curve":[[0,0.4],[0.3,2.5],[0.6,0.9],[0.75,2.5],[1,0.4]],"peak_threshold":2}`.
Demand targets multiply by the curve and cooldown intervals divide by it.
`snapshot.calendar` is null while disabled/locked; otherwise it reports zero-based
`day`, `timeOfDay` in `[0,1)`, `multiplier`, `isPeak`, `nextPeakTick` and `curve`.
The next peak is a strictly future trough-to-peak entry; during a rush it skips
to the next rush, always-peak curves return the next day boundary, and curves
with no peak tick return -1. All four shipped maps configure both mechanics and
unlock them through their tiers (district reputation at tier 2 and the calendar
at tier 6 of the default city).

Builtin cities ship from `games/delivery/maps`: `city` (`DrBrain City`, the default
34×25 map), `saopaulo` (`São Paulo`, 40×40), `saopaulo2` (`São Paulo II`,
40×40) and `sandbox` (`DrBrain Sandbox`, the same 34×25 map with the route
planner unlocked at tier 0 and `starting_money` $3,000 so the automation licence
is affordable immediately); each climbs the same eleven authored tiers. Builtin
city files live under `DELIVERY_CITIES_DIR` and are release-managed;
`DELIVERY_CITY` names the legacy default file and must live inside that
directory. Players create custom cities through `deliveryCreateCity`; those are
PostgreSQL `platform_maps` rows (owner, DRAFT/PUBLISHED), capped by
`DELIVERY_MAX_USER_CITIES` (default 200), and `pg_dump` is their only backup.
`cities`/`city(id)` expose the catalogue, including `builtin`/`ownerless` flags so the UI only
offers the admin key for shipped or legacy unowned rows; `deliveryCreateSession(cityId:)` picks the
city snapshot and inherits the city's visibility (a draft-city session is owner-only).
Legacy custom city files, if any, are imported once with
`drbrain import-maps --game=delivery --dir=<legacy dir>`; they become PUBLISHED
and ownerless (admin-managed). See [docs/graphql.md](docs/graphql.md).

### City schema versions

City documents carry `schema_version` (absent = 1, current = `engine.CitySchemaVersion`).
`DecodeCityConfig` first runs `MigrateCityJSON`, which applies the ordered steps in
`engine/migrate.go` to the raw JSON and stamps the current version, then decodes
strictly. Stored custom cities are therefore migrated lazily on read (the editor and
`cityConfig` return the migrated document) and rewritten in the new shape on their next
save; there is no bulk migration. A document newer than the server is rejected.

To remove, rename or newly require a city key: bump `CitySchemaVersion`, append one
step to `cityMigrations` that edits the raw document, add a test that decodes a
minimal document of the previous version, and update the shipped maps. Never
replace a migration with a silent runtime default.

Schema 3 replaced `grid_size` with `width` and `height`: the grid need not be
square, bounded by `MinDimension`..`MaxDimension` (5..200). The v2→v3 step
(`migrateGridSizeToWidthHeight`) copies `grid_size` into both. The GraphQL
`CityView`/`CityInfo` expose `width` and `height` instead of `gridSize`.

The `grow_grid` tier effect (`width`, `height`; a zero axis is unchanged)
enlarges the grid in place: it never shrinks, rejects anything above
`MaxDimension`, and fills new cells with hidden buildings, so a tier can open
new frontier that later tiers pave and populate.

## Tiers

The city climbs a ladder of tiers (`tiers` in the city file, required since
`CitySchemaVersion` 12; version 4 replaced `growth` and `max_chapter`). Tier 0 is
free, has no requirements and applies at tick 0, and it unlocks the mechanics the
city opens with. Each later tier has a `requires` (`min_tick`,
`min_deliveries`, `min_reputation`), `effects` (the growth-effect vocabulary,
`TierEffect`) and `unlocks` (mechanic names, `engine/mechanics.go`). Tiers carry
no price: progression is earned by play, never bought.

- **Automatic.** `stepTiers` runs in phase 5 of `Advance`. It applies the next
  tier the first tick its requirements are met, for free, emitting
  `tier_applied`; it loops, so tiers whose requirements are already satisfied by
  the previous one apply in the same tick. Effects land atomically on a city
  clone, and a tier that would strand a kitchen or customer is recorded as
  `Skipped` so the ladder still moves on. Only the next tier is ever eligible.
- **Nothing reads the balance.** A broke player advances exactly like a rich one,
  which is the point: money buys cars, infrastructure and automation licences,
  and the ladder is the pacing those purchases have to keep up with.
- **Gating.** `World.Unlocked(m)` is true for a mechanic once an applied tier
  lists it. Every city carries a ladder; tier 0 opens what the city starts with,
  and a mechanic no tier unlocks stays locked.
- **Saves.** `SavedState.TierLog` (`Index`, `Tick`, `Skipped`) is replayed over
  the fresh city on import. Saves older than version 3 get a log synthesized from
  the saved tick.
- **Migration.** The v3→v4 city step turns each growth stage into a free tier
  with `min_tick = stage tick − 1`, so it applies on exactly the old tick
  (`TestMigrateV3GrowthDocumentToTiers`).
  A free tier 0 that unlocks `charging_purchase` is inserted in front, and the
  street closures retain their tier gate (`closures.from_tier`). The subsequent
  pressure migration replaces the former per-stage pacing tables with curves.
- **Every city has a ladder.** The v11→v12 step
  (`migrateTierlessCityToLadder`) gives a stored document without `tiers` a free
  tier 0 whose unlock list is exactly what its config blocks enabled: charging
  and decline always, transfer never, and each optional mechanic (satisfaction,
  district reputation, calendar, economy, credit, route planner,
  procedural, contracts, disruptions, infrastructure, vehicle access, the
  specialized order kinds, kitchen prep) only when its block authored it. No
  capability is gained or lost, so an old custom city keeps playing as it did.
  `tiers` is now required: `validate` rejects an empty ladder.
- **Assignment is manual, driving is not.** The v12→v13 step
  (`migrateRemoveDispatcher`) deletes `automation.max_rules`,
  `automation.dispatcher_price`, `automation.dispatcher_per_day` and strips
  `dispatcher` from every tier's `unlocks`. It is required rather than cosmetic:
  `automation` is decoded strictly, so a document still carrying those keys
  fails to load. A save that still lists the retired licence drops it on import,
  because `licenses` is a free-form map and an unknown entry would otherwise
  reach the GraphQL enum. The decision that remains the client's is *which car
  takes which order*; the driving that follows an assignment is the engine's.

## Credit, bankruptcy and run results

The optional, unlocked `credit` block provides a borrowing limit of
`credit_base + credit_per_tier × tier`. Purchases share `canSpend`; standard
runs may spend down to the negative limit, never beyond it. Recurring bills
remain owed even when the limit is exhausted.

At positive month boundaries, standard runs pay
`ceil(outstanding debt × interest_rate)` after operating bills. Phase 11 ends
the run if the resulting balance is below the negative credit limit. A monthly
warning projects expenses without assuming future deliveries. Relaxed credit
runs have unlimited purchase credit, no interest and no bankruptcy; their mode
remains visible with the score. Without credit configured/unlocked, purchases
still require available cash and there is no bankruptcy.

Snapshots expose credit, interest, risk, live score and nullable frozen final
score. The dashboard shows day/time and rush state, cash and credit, runway,
cost breakdown and current resale values. Run-over offers a new run, exact-seed
retry and analytics. Seeds travel as the label text the run was created with.

## Route planner and auto-run

Automation is optional, tier-unlocked and separately licensed. `automation`
sets the licence purchase price and daily fee, recharge target, battery margin
and idle-depot policy. Those terms are quoted on every snapshot as
`licenseOffers { license price perDay owned requires }`, so the price of a
licence is visible before `deliveryBuyLicense` spends it. Fleet-wide `CashAutomation` fees are operating expenses,
not a charge per car. Assignment is not automatable: `deliveryAssignOrder` and
`deliveryUnassignOrder` are the only ways an order changes hands, and no engine
policy can take that decision.

`driveTo` replaces stops and immediately queues a closure-aware BFS path.
Routes deliberately ignore cars and forecast disruptions. They queue at most
64 steps; empty/rejected routes replan, and an unreachable destination clears
the goal with an autopilot-stuck event. `setAutoRun` follows assigned pickups,
then deadline-ordered cargo, with cold cargo first when supported. It diverts
to reachable charging when the next leg plus margin will not fit, then stays
until the recharge target. It never assigns or tows by itself. Manual movement,
clearing moves or towing cancels automatic driving.

**Assigning is the whole instruction.** With the licence owned,
`AssignOrder` enables auto-run on a car that is not already driving and plans
the pickup, so a client never has to pair `setAutoRun` with every assignment.
An already-running car is left alone, because `setAutoRun` cancels automation
first and would discard an in-flight plan. Without the licence the car stays
manual and the assignment is unchanged.

When the last assigned order is delivered the car keeps `autoRun: true`: with
`automation.idle_return_depot` (as shipped) it drives to the nearest depot and
waits, otherwise it stops where it is. The next assignment therefore starts
moving at once. Only `cancelDrive`, `driveTo`, a manual move, `clearMoves`, a
tow or an `autopilot_stuck` give-up turns auto-run off.

Which car takes an order, and where it drives first (a charger, or straight to
the destination), stays a client decision: that is the reasoning the game is
about.

Licences, stops and auto-run/charging intent survive saves. UI controls cover
the licence, per-car/fleet auto-run, click-to-drive and visible stops. `g`
selects drive-to mode and `r` toggles auto-run.

## Vehicle modifications

An optional `vehicle_mods` block prices per-car modifications; a tier must also
unlock the `vehicle_mods` mechanic (tier 3 of the shipped maps). A modification
is a purchase on one car that changes its effective class, which every rule
already reads, so nothing else in the engine needed a new branch.

**Every modification trades one thing for another, and that trade is the
decision.** The shipped catalogue, whose numbers each city sets:

| mod | benefit | drawback |
|---|---|---|
| `cargo_rack` | +50% hold | +1 battery per step, no bike lanes |
| `extended_battery` | +50% max battery | −25% hold, +10% wage |
| `fast_charge_port` | 2× charge rate | +50% energy price, −50% mileage interval |
| `insulated_box` | cold cargo may share the hold | −25% hold, +15% wage |
| `offroad_tyres` | no ground surcharge | no bike lanes, +25% maintenance |

`deliveryFitMod(id, carId, mod, ownerToken)` buys one and
`deliveryRemoveMod(...)` takes it off. Both require the car to be parked at a
depot with an empty hold: a modification cannot be swapped mid-route to squeeze
one delivery. Removal charges `removal_price` and never refunds the purchase, so
a fitted mod is a sunk cost. Mods cannot be fitted together when either lists the
other in `excludes`; exclusions must be mutual or the fit order would decide
which one was allowed, and the loader rejects a one-sided pair.

A fitted mod lowers what a sale banks by its `resale_penalty_share`, which is
what stops a player fitting a mod for one job and selling at no cost. Cars keep
their class copy, so mods persist as ids on the car and are re-derived from the
city config on load: a rebalance applies to a running save exactly as it does to
a new one. `saved_state` version 12 added `Car.Mods`.

`delivery { modQuote(id, carId, mod) }` prices one before paying: the price, the
refusal reason a fit would give, both sides of the trade, the stat line after
fitting and the resale value then, so the choice can be made on real numbers
rather than on the benefit alone. The snapshot exposes `vehicleModOffers` (the
priced catalogue, empty until unlocked) and each car's `mods`.

## Kitchen economics

An optional `kitchen_economics` block gives every kitchen a P&L; a tier must also
unlock the `business` mechanic (tier 7 of the shipped maps). Each item gets a
per-box price and a food-cost share, and every kitchen carries a monthly running
cost, scaled by the pressure cost multiplier.

**Revenue is recognised at pickup.** That is the moment the food leaves the
kitchen, so a picked-up order is a sale even if it later spoils in the customer's
hands or is still in transit; an order that never left — expired or declined
before pickup — books its food as **waste** instead. The consequence is the
point of the feature: how well the player delivers changes what every kitchen is
worth, because a kitchen whose orders keep expiring before collection is a worse
business than one whose orders move.

The figures are derived, never stored. `KitchenEconomicsFor` walks the session's
orders and folds them into accounting months, exactly as `Ledger.Months` folds
the cash statement, so an old save backfills without a migration and the order
list stays the only source of truth. Each month reports `revenue`, `foodCost`,
`waste`, `opex`, `orders` and `profit`; quiet months are zero rows so a chart
does not skip them. `trailingProfit` averages the last `window_months` months —
the number phase 6 will price a kitchen on — and can be negative: a kitchen that
cannot cover its running cost is a bad business, which is exactly what makes
buying it a decision later.

Read it as `session.kitchens` (every revealed kitchen, ordered by id) or
`delivery { kitchenEconomics(id, kitchenId) }` for one. The dashboard's Kitchens
panel lists them by trailing profit.

This phase changes nothing about the player's own cash: the delivery fee is still
the courier's income and the kitchen's economics are its own books. Owning a
kitchen, and having it post to the ledger, is phase 5.

## Risk levers

An optional `risk` block sells four ways to trade a known cost for an uncertain
one; a tier must also unlock the `risk` mechanic (tier 6 of the shipped maps).
Each lever is independent: a city can price one, several or none.

- **Insurance** (`deliverySetInsurance`): `premium_per_month`, billed with the
  other recurring bills while active, pays back `covers_tows` and/or
  `covers_spoil` — the fee or fine is charged as usual and the policy writes a
  matching `INSURANCE_COVERED` row, so the statement shows both the charge and
  what it saved. Worth it before an announced storm or outage; wasted in a quiet
  month.
- **Guaranteed delivery** (`deliverySetOrderGuarantee`): set before pickup. An
  on-time delivery earns `bonus_pct` extra; a late one earns no bonus, and any
  failure — late, expired, spoiled, or declining the promised order — loses
  `satisfaction_penalty_pct` of the normal relationship change. Expiry also
  charges `fine_multiplier_pct` of the normal fine. The bet is on your own route.
- **District surge** (`deliverySetSurge`): `pay_bonus_pct` on orders out of the
  district, paid for with `cooldown_pct` (fewer orders — a customer's interval is
  multiplied) and a monthly relationship loss: `satisfaction_drift_pct` percent
  of the configured expiry loss (`|satisfaction.expired|`) for every revealed,
  non-churned customer in the district. It is the one lever that changes *which*
  orders exist rather than only what they pay.
- **Rush-hour overtime** (`deliveryActivateOvertime`): a car parked at a depot
  during a peak can be activated for the day at `wage_multiplier_pct` of its
  wage. Refused outside a peak and off a depot. The activation is stamped with
  the day, so it expires by itself when the day turns.

**Every lever has a real downside, and the loader enforces it:** a policy that
covers nothing, a guarantee whose fine is not raised, a surge that does not raise
cooldowns, and overtime cheaper than a normal day are all load errors. A lever
without a cost would not be a decision.

All four are saved as decisions (`SavedState` version 15: `Insured`, `Surged` and
each car's `OvertimeDay`), and `snapshot.risk` publishes the terms with their live
state so a client never recomputes a price.

## The business market

With a `market` block the same kitchen is not always worth the same. Each
**sector** — a kitchen's first menu item — has a valuation multiple that swings on
a slow wave plus seeded noise, so a kitchen is dear in one month and cheap in
another and *when* to buy becomes a decision.

Everything here is **derived, never stored**: the wave, the noise and the
listings are pure functions of `(seed, month, sector)`, exactly as disruptions
are. Asking what a kitchen is worth cannot change the world, and a save replayed
from the same seed sees the same market it saw the first time. Only the trades
are decisions, and those are already saved.

- **Ask and bid.** `BuyPrice` is this month's ask (`fair value × sector multiple`,
  floored); `SellBid` is the ask less `spread_pct`. The spread is what makes a
  buy-and-sell in one month always lose money, so the cycle is a timing decision
  and not a money printer. Without a market both are the fair value, which is
  phase 5's behaviour.
- **Listings.** `listings_per_month` kitchens are offered each month from a
  seeded permutation, each with an **exclusive** `offer_until_tick` —
  `offer_window_months` after it opened. Only a listed kitchen can be bought, and
  an owned one is never listed. A listing that lapses simply goes away; the price
  keeps moving for the next month's seller.
- **The formula is not published.** `snapshot.marketHistory` gives each sector's
  recent multiples so a player can *read* where the cycle is, not compute it.
  That reading is the decision the market exists to create.

The dashboard's Market panel ranks sectors by their latest multiple against their
own mean ("dear: a bad month to buy" / "cheap: a good month to buy") with a
sparkline, and lists this month's offers with a tick countdown.

## Business ownership

With `kitchen_economics` present and a `business` block, the player can **own a
kitchen** and run its menu. It needs the `business` mechanic (tier 7 of the
shipped maps; tier 0 of the sandbox city).

**Valuation is one function.** `BusinessValue` prices a kitchen at
`max(min_price, profit_multiple_pct% of its trailing monthly profit)`. The buy
price, the sell bid, the score's holdings term and the bankruptcy liquidation all
call it, so they cannot disagree. A kitchen with no history or a loss is worth
the floor, not nothing: the market will not pay much for it, it will not pay you
to take it.

**Ownership posts its own results.** Each month `billBusinesses` posts the closed
month's profit as `BUSINESS_INCOME` or its loss as `BUSINESS_LOSS`, with the other
recurring bills. A loss is owed like rent, so a kitchen bought at the top of a
cycle can push a standard run toward bankruptcy — that risk is the point.
Holdings count in the score's cash term at their bid, exactly as the fleet counts
at resale, so converting cash into a business is not a score loss; bankruptcy
sells them first, so the frozen score counts what they could actually be turned
into.

**A menu price is a lever with two sides.** `deliverySetMenuPrice(id, kitchenId,
pricePct)` sets a percentage of the city base inside the city's band (80–150% on
the shipped maps). Above base, each percent adds `price_penalty_per_pct` tiles to
the cost a customer compares between kitchens: the kitchen earns more per box and
loses orders to cheaper rivals. Below base the penalty turns into a discount,
capped at `price_bonus_cap_tiles` so a kitchen cannot be made infinitely
attractive. Ingredient cost is a share of the **base** price, so a rise is margin,
not a dearer supplier.

`kitchenRoutingCost` (`route + price_penalty`) is now what `nearestKitchenFor`
minimises. With no ownership every penalty is zero, so this is exactly the
shortest-route rule it was; `TestUnpricedCityKeepsTheShortestRouteKitchen` pins
that, and `TestPriceAwareKitchenChoice` proves a raised price can move a
customer to a kitchen further away.

**Capacity is a running commitment.** `deliveryBuyKitchenSlots` buys one extra
preparation slot: a one-off `slot_upgrade_price` that raises the cost basis (so a
sale reports it) and `slot_upgrade_opex` added to the kitchen's monthly cost.
Zero price is how a city says it does not sell slots.

`deliveryBuyBusiness` and `deliverySellBusiness` are the trades. Selling reports
the realised gain against everything put in (`purchase + capex`), which is the
only honest measure of whether the decision paid. Ownership is saved
(`SavedState` version 14) as decisions with the price they were bought at, so a
reload resumes the same commitment and a sale cannot rewrite history.

## Fleet financing

Two optional blocks change the *shape* of a vehicle's cost instead of its price.
Both need the `fleet_financing` mechanic (tier 2 of the shipped maps), and either
can be present alone.

- **Lease** (`fleet_financing`): `deliveryLeaseCar(id, className, depotId,
  ownerToken)` charges `deposit_share` of the class price now and
  `monthly_share` every accounting month for `term_months`, with nothing to sell:
  a leased car has no resale value and cannot be sold, only handed back. Ending
  it before the term costs `exit_fee_share` of the price; after the term it is
  free. The term's shares must add up to at least the class price, or leasing
  would just be a cheaper way to buy the same vehicle — the loader rejects such a
  city. A deposit is capital and reports under BUILDS; the monthly payment is an
  operating cost and is included in the economy forecast.
- **Gig driver** (`gig_driver`): `deliverySetGigDriver(carId, enabled)` puts one
  car on a driver who takes `pay_share_pct` of each completed delivery instead of
  a wage, and costs nothing while parked. The trade is `no_show_chance_pct`: on
  that share of days the driver does not turn up and the car cannot move. The
  roll is derived from `(seed, day, car)` so it replays exactly and is never
  saved; the refusal reports `lastReject: NO_DRIVER` and is spent like any other.
  A gig contract with no share and no chance of absence is rejected at load: it
  would be strictly better than a salaried driver.

The gig share is charged as its own `GIG_SHARE` row when the delivery settles, so
a car's per-entry costs show what the gig actually took. Both choices survive
saves: `SavedState` version 13 added `Car.Lease` and `Car.Gig`.

The decision each one creates: **buy vs lease** is cash today against a bill
later, with a car you can sell against one you cannot; **salary vs share** is a
fixed cost against a variable one, paid for with the risk of a driver who does
not arrive.

## Depot cargo transfer

An applied tier must explicitly unlock `transfer`. `deliveryTransferOrder(id, orderId, toCarId, ownerToken)` moves one
`PICKED_UP` order from its carrying car to a different car on the **same depot
tile**. The receiver must have room after its other pickup reservations, and
cold cargo cannot mix with other carried orders. Transfer is immediate and
free: no tick, battery, delivery deadline or cold-chain timer changes.

For hub-and-spoke service, collect several small orders in a truck, drive it to
a satellite depot, and park last-mile scooters there. Transfer each fitting
order to a scooter, then drive that scooter to its customer; a large order
cannot be split across cars. The `order_transferred` event names both cars,
the order and depot. Existing movement queues are unchanged: pause and replan
them before resuming if the handoff changes your route.

## Endless city

An optional, unlocked `procedural` block adds tiers after the authored ladder.
The next rung is generated on a mutation, never during a snapshot read. Licence
prices grow geometrically; minimum tick is relative to the previous applied
tier. Existing coordinates never move.

Chunks fill outward shells from the top-left authored footprint, row then
column. Seed/chunk-index labels deterministically create connected road
lattices, kitchens, customers, chargers and later water strips/bridges. Entity
reachability is validated, with bounded retries and a validated lattice
fallback. Kitchens inherit preparation recipes/capacity where available;
otherwise an explicit one-tick recipe with one slot and bay is generated.

Generated tiers use the same grow/pave/add effects as authored tiers. Import
regenerates the city from its pinned configuration, seed and applied tier log,
including saved relative timing. Runtime growth has no authored-map dimension
ceiling; authored inputs retain their validation bound.

Large-map routing shares per-tick/topology distance fields across deadline
quotes, charger searches and autopilot. Terrain, reveal,
build and closure transitions invalidate the derived memo; it is never saved.
Measure the engine tick with:

```bash
go test ./games/delivery/game/engine -run '^$' -bench '^BenchmarkAdvance$' -benchmem -count=5
```

## Layout

```
cmd/drbrain         engine CLI (map / play / sim / perfect / oracle / beam / escalation)
game/engine         world model: terrain, cars, orders, tick loop, builds, closures
game/session        live sessions, persistence, rehydrate, ticker goroutine
game/config         city catalogue (builtin files + PostgreSQL rows)
graph               SDL copy, resolvers, conversions (generated/ holds gqlgen output)
graph/model         hand-written Snapshot/LedgerView bound in gqlgen.yml
game.go, doc.go     platform wiring: DELIVERY_* settings, catalogue, session manager
history.go          history projection wiring (PostgreSQL)
scripts             UI smoke and verification scripts
justfile            offline recipes for the engine tools (map, play, sim, perfect, escalation)
maps/city.json      the default city (hand-authored 34×25, eleven tiers; see content_test.go)
maps/saopaulo.json  São Paulo, 40×40
maps/saopaulo2.json São Paulo II, 40×40
maps/sandbox.json   DrBrain Sandbox: city's layout, route planner unlocked at tier 0, $3,000 start
testdata/maps       frozen copies of the maps that engine and session tests load
llms.txt.tmpl       served at /delivery/llms.txt for AI agents
docs/graphql.md     GraphQL API reference
docs/known-issues.md  reproduced defects, with the tickets that track them
IDEA.txt            design document + decisions
```

The engine is transport-agnostic: GraphQL and the SvelteKit UI in `web/` are
adapters over `game/engine`, which knows nothing about HTTP or rendering.

## Engine rules encoded so far

- **Run state and modes**: a session has a `Mode` (`standard` or `relaxed`,
  set at tick 0 via `createSession(mode:)`, immutable) and can end:
  `World.Retire()` / `deliveryRetire` end it on demand; configured credit can
  cause bankruptcy in standard mode. `EndRun` freezes the result and pauses the
  world for good and emits `run_over`; `Advance` becomes a no-op and every
  world-changing method returns `ErrRunOver` (GraphQL `GAME_OVER`) through
  `World.guard()`. **Any new mutation must call `guard()` first.** Saves carry
  `version` (`engine.SavedStateVersion`; absent = 1), `mode`, `run_over`, `end_reason`, `end_tick`; an
  old save imports as a live standard run and a save from a newer server is
  refused. A finished session cannot be resumed (`setSpeed` > 0 fails with
  `GAME_OVER`) and its list row reports `mode` and `runOver`.

- **Score**: `World.Score()` is

  ```
  tier*1000 + max(0, Money - StartMoney + FleetSaleValue)/100 + round(onTimeRate*100)*10
  ```

  where `onTimeRate` is on-time deliveries over every terminal outcome
  (`Deliveries + LateDeliveries + ExpiredOrders + DeclinedOrders`). Fleet resale counts so
  turning cash into a truck is not a score loss; the cash term is a delta from
  the map's opening balance, so opening capital is not an achievement; and the
  reliability term is capped by construction at 1000, about one tier. `EndRun`
  freezes the number into `FinalScore` (saved, backfilled on import for saves
  written before it existed) and `Score()` returns the frozen value from then
  on. A live HUD and the final screen therefore cannot disagree.

- **Terrain**: water and buildings are impassable; ground costs one extra
  battery per step versus road.
- **Hidden tiles are impassable.** Revealing a district is a real gate.
- **Builds are atomic.** A build either applies every effect or none, and is
  rejected if the resulting city strands any kitchen or customer from all
  depots and chargers.
- **Deterministic ordering.** Cars resolve in id order, not insertion order, so
  buying a car never changes how existing cars behave on a tick. Pathfinding
  and nearest-charger queries sort by (distance, y, x). Map iteration order
  never leaks into results.
- **One step per tick per car, queued in order.** A move is *appended* to the
  car's queue, not applied; the tick consumes one queued step. A client may
  preload up to 64 steps per car and then advance the clock, which lets agents
  drive without racing the tick rate; `clearMoves` drops the plan. A rejected
  step is spent, not retried.
- **Rejected moves cost nothing.** Blocked (water, unexplored, closed for
  works) and insufficient-battery moves leave position and battery untouched,
  and record a reason on the car.
- **Roads hold one car; depots, kitchens and customer addresses hold any
  number.** That keeps a shared pickup or dropoff from blocking a second
  delivery. A charger holds its authored `capacity`, so fast charging still has
  a queue. The limit is on *entry*: a car already on a full tile may always
  drive off, the same rule as street works.
  Occupancy is the **last** check evaluated, because it is the only one that
  depends on what the *other* cars did this tick. A flat car aiming at an
  occupied tile therefore reports `no_battery`, not `occupied`, so the player is
  pointed at the problem they can actually fix.
  Moves are planned first and then resolved together to a fixpoint, which is what
  makes the two interesting cases fall out of "is there room" rather than out of
  processing order:
  - **Following works.** A car may enter a tile a car ahead vacated this same
    tick, so a queue moves up instead of deadlocking behind its leader.
  - **A head-on pair cannot pass through each other.** Neither destination ever
    frees, so *both* are refused rather than the lower id winning: the answer is
    "there is no room", not "the other car has right of way". Reversing one car
    breaks the stand-off, which is the player's move to make.
  Both are covered by `game/engine/occupancy_test.go`. Over the API this reads as
  `lastReject: OCCUPIED`.
  Two consequences worth knowing:
  - An idle car parked in a one-wide street is now a real roadblock. The
    harness's driver parks idle cars at the depot for that reason, and a full
    yard whose single exit is occupied seals the fleet in — `Tow` is the escape.
  - A driver must not detour around traffic. The harness issues one decision per
    tick, so a blocked car re-queues the same direction and waits, and waiting
    costs ticks rather than battery. (At the engine level a rejected step is
    spent, so a manual or agent client that preloaded a route should check
    `lastReject` and re-queue or `clearMoves` before continuing.) An earlier
    comparison on a pre-redesign engine found waiting behind traffic beat both
    ways of detouring; it was not re-run, so treat it as a design choice, not a
    current measurement.
- **Charging takes time and money.** Depots restore the map's
  `charging.depot_rate` and standalone chargers `charging.charger_rate` (6 and 2
  per tick on the shipped map); both bill by the energy delivered (§"Charging
  cost"). A full top-up therefore takes multiple ticks and competes with the
  delivery clock, and every tile driven must be bought back. This is what makes
  routing and car choice a decision instead of a free reset.
- **Driving can be manual or licensed automatic.** Manual queues execute one
  step per tick; route planning is deliberately imperfect (see automation above).
- **Concurrency lives in `game/session`, not the engine.** The engine is
  single-threaded and mutex-free; sessions serialise access through `Do(fn)`
  and own the ticker goroutine. This keeps every game rule testable without
  racing.
- **GraphQL is the only API.** The schema is the contract, and both the Go and
  TypeScript types are generated from it. A move command queues intent; the
  clock applies it.
- **Saves store decisions, not rewritten grids.** A session pins its original
  city configuration. Import replays its tier log and seed, including generated
  districts; later catalogue edits affect new sessions, not running ones.
- **Disruptions are derived, never stored.** Announcements, active windows and
  affected locations are reconstructed from the seed, scheduling window and
  tier history, including the opening pressure. A save stores player decisions,
  not a second random disruption schedule. See §"Disruptions" below.
- **Pickup and dropoff are automatic.** Arrival with an assigned order collects
  ready food or records a wait until preparation finishes. Arrival carrying the
  order at its customer delivers it.
- **Kinds own size and timing rules.** Standard needs no unlock; bulk requires
  its mechanic. Eligible kinds pass mechanic, district and satisfaction gates,
  then draw by `weight.At(P)` in stable kind order. Size is uniform from
  `min_size` to the smaller of `max_size` and an optional pressure-based ceiling.
  Deadline/pay multipliers belong to the kind. Specialized kinds add spawn,
  assignment, pickup, tick and completion rules. Base quantity pay remains
  sublinear, plus the route-distance bonus.

  | Kind | Additional lifecycle rule |
  |---|---|
  | Standard / bulk | Ordinary pickup and delivery; bulk requires its unlock. |
  | Express | Late delivery loses the express premium and applies `late_penalty_extra` satisfaction loss. |
  | VIP | Requires configured district/customer thresholds, obeys `max_open`, and uses `on_time_bonus` / `expire_penalty` relationship effects. |
  | Cold | An empty hold is required on assignment. While carried, no new assignments or other pickups; deliver by `spoilTick` inclusive or spoil on the next tick, with an expiry-like fine and service failure. |
  | Scheduled | Deterministic `lead_min..lead_max` announcement; cannot collect before `readyTick`, even without kitchen prep. Deadline is ready + `window_ticks`, never re-quoted. It counts toward the live target only from ready − half its rolled lead. |
  | Batch | `drops_min..drops_max` linked distinct customers, one kitchen/car, summed capacity. Assign/unassign/decline operates atomically on uncollected members; all-on-time completion earns `bonus_share` of summed rewards. |

  Shipped maps configure every kind and unlock them through their tiers (express
  at tier 3, bulk at tier 5, and cold, scheduled, batch and VIP at tier 10 of the
  default city). City schema 9 migrates explicit lifecycle knobs for existing
  custom kinds; save version 9 carries cargo timers, scheduled lead and batch
  membership.
- **Vehicle access is an entry rule.** With `vehicle_access` unlocked, `lane`
  (`L` in ASCII) requires a class with `lane_access`. Classes can list
  `restricted_terrain` and `peak_banned_districts`; `ignores_closures` bypasses
  current street works. Leaving a restricted origin remains allowed. The route
  planner respects current class access, but customer deadline distance remains
  class-agnostic: a promise must not become longer by assigning an unsuitable car.
- **Ascension stacks after authored tiers.** Optional `ascension.pool` gives
  named modifiers targeting one pressure curve, order-kind weight, kitchen
  preparation duration or satisfaction churn threshold. Each successful
  procedural tier takes the next item from a seeded per-cycle permutation:
  no repeats before pool exhaustion; later cycles stack repeats. TierLog alone
  reconstructs the modifier sequence on load. Pressure edits apply after
  `Curve.At` clamping (without a second clamp); kind weights and preparation
  stay nonnegative, and churn thresholds stay in [0,100].
- **Orders are raised on tick boundaries.** Eligible customers have no live order
  and have completed their pressure-scaled cooldown. The visible population and
  target curve determine queue depth; the per-tick spawn budget lets multiple
  distinct customers raise work without an unbounded burst. Buying cars adds
  throughput, not demand.
- **Vehicle classes are tier-granted and capacity-driven.** A class with
  `requires_grant` cannot be bought until a tier's `grant_car_class` effect opens
  it (van at tier 3, truck at tier 5 and `cargo_bike` at tier 8 of the default
  city); the scooter is buyable from the start. Within the unlocked classes money
  is the only gate and the depot parks any number of cars, while wages and
  maintenance (§"Operating costs") make every extra car a running cost. Larger
  bulk offers arrive as pressure rises, so a player who ignores capacity sees
  oversized orders expire.
- **Deadlines are computed, and only ever extended on assignment.** Spawn sets a
  window from the depot; assigning recomputes it from the courier's actual
  position so a player is not punished for an order appearing while the fleet
  was busy. It does not *restart* the window: the new value is applied only when
  it is later than the existing one (`if fresh > o.DeadlineTick`), so assigning a
  car that is already close cannot shorten a deadline the player was quoted.
  The window is `approach × orders.deadhead_slack + delivery × deadline_slack`,
  where `deadline_slack` is the pressure curve at quote time. With
  `deadhead_slack` unset both legs use the curve; the shipped maps set 1.2, so a
  farther car is quoted roughly the ticks it drives (at 3.2 slack, 20 extra
  approach tiles used to buy 64 extra ticks).
- **A stranded car cannot be given work.** Assignment is refused — and
  `assignQuote` reports `valid: false` — while a car has no battery and is not
  standing on a charging tile, which is exactly the `STRANDED` snapshot state.
  A flat car on a charger is `CHARGING` and stays assignable, because it
  recovers by itself. Tow it first: `towCar` returns it to a depot and releases
  the orders it had been assigned but not yet collected.
- **Deadlines and rewards respect closures.** Route distance comes from a
  closure-aware path query, so a street closed mid-job lengthens the deadline
  rather than silently making a reachable order impossible. A car standing *on* a
  tile that closes under it keeps its deadline: the closure-aware distance treats
  the origin as passable (only unwalkable terrain is `-1`), so the estimate is
  identical either side — measured 16 ticks with the depot tile open and 16 with
  it closed. `StepToward` agrees, returning a real direction so the car drives
  off. `RouteWalkable` still says `false` there, which is correct: it answers
  whether a car may *enter*, and it may not.
- **Expired ≠ late.** Late is delivered past the deadline (reduced pay). Expired
  is never delivered (small penalty, reputation hit). The ledger tracks which
  stage each failure happened at — unclaimed, assigned, or in transit — because
  those point at different bugs.
- **Decline is deliberate triage before pickup.** `deliveryDeclineOrder` accepts
  pending or assigned orders and releases their reserved vehicle capacity.
  Declined orders are terminal (`DECLINED`), leave `openOrders`, and increment
  `ledger.declinedOrders`; `declinedTick` records when it happened (0 otherwise).
  There is no cash fine, but the decline contributes to district and global
  service windows. Picked-up cargo must be delivered or allowed to expire.
  Tiered cities must unlock `decline` (tier 2 of the default city). The orders
  panel has a decline control.
  Declining starts the customer's normal cooldown, preserves any `assignedCar`
  as history, and does not reset the on-time streak. It still counts in the
  score's terminal-outcome denominator, so declining lowers the on-time rate.
- **Customer relationships are optional.** The root `satisfaction` settings
  block configures them, and a tier must unlock `satisfaction`. The root
  `customers` key remains the locations array.
  Shipped maps configure the block and unlock it with decline. Scores S clamp to [0,100].
  Suggested settings start at 60; on-time/late/expired/declined/spoiled outcomes
  change S by +4/−6/−15/−5/−15. Every 120 ticks, active scores drift one point
  toward start. Cooldown frequency is a piecewise-linear multiplier through
  `(0,1.6), (start,1), (100,0.7)`; lower intervals mean more frequent orders.
  On-time tips use **pre-outcome S**:
  `round(reward × tip_max × max(0,(S−start)/(100−start)))` (suggested `tip_max=0.25`).
  The tip is paid first, then the outcome updates S and the next cooldown/churn;
  late deliveries never tip. `TIP` cash rows are `DELIVERY_INCOME`.
  Below `churn_below` (15), a customer raises no new orders until automatically
  returning after `churn_ticks` (1200), at `return_satisfaction` (40).
  Returns run after expiry processing; reads do not advance them.
  `deliveryWinBackCustomer` pays `win_back_price` (150) for immediate return at
  the same 40; its `WIN_BACK` cash row is `OTHER`.
  These numbers are explicit city settings, not runtime defaults.
  Read every revealed relationship, including idle/churned customers, from
  `session.customers { id satisfaction churned churnedUntil }`; satisfaction
  is null while disabled/locked. `session.city.customers` remains only the
  active-order map markers. The dashboard offers win-back for churned customers.
- **Reputation is a display aggregate in [0, `max_reputation`]** (5 on the shipped
  maps): `max_reputation` times the mean of recent outcome scores (§"District
  service and daily demand").
- **Tiers apply themselves, for free, when their requirements are met.** A tier
  applies once, atomically (see §"Tiers"). The tier log is saved; the city is rebuilt
  by replaying it. `Tier()` is the index of the last applied tier and contributes
  to pressure together with time in the tier; pressure drives pacing curves.
- **Charging rate is a per-charger config knob**, because it is the single most
  balance-sensitive number in the game. See §"Charging cost" and §"Tuning".
- **Unknown config fields are errors**, because most knobs are pacing
  multipliers where a silent zero would be harmful. Every required knob is
  validated at load and in `NewWorld`, so a missing value fails the map instead
  of silently running with zero. Suggested values are documented on each
  `CityConfig` field.
  A `_comment` key is rejected too, so documentation lives here rather than in
  the JSON.

## Charging cost

Every charging tile bills by energy. A depot charges
`charging.depot_price_per_tick` dollars for a full tick of
`charging.depot_rate` battery (optional; absent or `0` keeps depots free); a
standalone charger bills `charging.charger_price_per_tick` for a full tick of
`charging.charger_rate`. The charge is priced by the energy actually
delivered, not by wall time: a partial final tick costs proportionally less,
rounded up so a one-unit top-up is never free.

```
cost of one tick = ceil(price_per_tick * units_delivered / rate)
```

The shipped maps set the depot to $2/tick at 6 units ($0.33 a unit) and chargers
to $1/tick at 2 units ($0.50 a unit): a full 24-battery scooter costs $8 over 4
ticks at home or $12 over 12 ticks at a charger. Because the depot bills too,
every tile driven costs money, so a far car is a dearer car. The bill accrues on
the car and is written as **one** `CHARGING` statement row when the car fills
or leaves the bay, so a top-up does not bury deliveries under a dozen $1 lines.
Charging is owed like wages: without credit it may take the balance below zero
rather than clamping to the cash on hand, so being broke never makes driving
free. A car towed off a paid bay settles first, then pays the tow fee.
`car.chargeDue` exposes the open bill so the fleet panel can show it while
charging.

Energy per tile is the class `step_cost` (plus the ground surcharge), so the
shipped maps make bigger vehicles dearer to run: scooter and cargo bike 1, van 2,
truck 3, with `max_battery` scaled by the same factor so range is unchanged.

`delivery { assignQuote(id, orderId, carId) }` prices one assignment before it
is made: on-time `pay`, the `energy` both legs burn for that car's class, its
`energyCost` at the cheapest unit any working depot or charger sells, `margin =
pay − energyCost`, `batteryAfter`, and the `deadlineTick` the assignment would
set. Refusals are `valid: false` with the reason `assignOrder` would give.

The autopilot chooses where to recharge with `automation.charge_tick_value`:
it minimises the refill bill (to `recharge_to`) plus drive and charging ticks
at that many dollars each. Absent or `0` keeps the old nearest-tile rule; the
shipped maps set 1.

A **supercharger is just a charger with a higher rate and price**; there is no
separate type or code path:

```json
{"id": "ch_super", "pos": {"x": 9, "y": 9}, "capacity": 1,
 "rate": 6, "price_per_tick": 4}
```

That fills a 24-battery scooter in 4 ticks for $16, against $12 over 12 ticks
at a normal charger: faster, and more expensive in total. On a charger entity,
omitting `rate` inherits `charging.charger_rate`; omitting `price_per_tick`
inherits `charging.charger_price_per_tick`; an explicit `0` makes that charger
free. `charging.charger_price_per_tick` itself is required: an explicit `0`
keeps a custom map's chargers free, while the shipped maps set $1/tick.

`CityView.charging` exposes the energy-service settings `depotRate`,
`chargerRate`, `chargerPricePerTick` and `depotPricePerTick` on static city previews and session
snapshots. Snapshot `infrastructure` separately exposes `enabled`,
`prices { charger roadGround roadDemolish bridge depot chargingHub }`,
`limits { hubLevels }` and enum-valued `allowedKinds`.
Its prices are already scaled for current pressure, not unscaled config values.

Charging is not a flat per-tick fee because the last tick is usually partial:
billing a full tick for one missing unit overcharges the player. Charging per
unit of energy is the fair rule; integer dollars are preserved by rounding each
tick's fractional cost up, with the per-charger tick rate setting the unit
price.

## Infrastructure builds

`deliveryBuild(id, kind, x, y, ownerToken)` buys one permanent change without
advancing the clock. `Delivery_BuildKind` is `CHARGER`, `ROAD`, `BRIDGE`,
`DEPOT` or `CHARGING_HUB`:

| Kind | Placement and effect |
|---|---|
| `CHARGER` | Open road or ground becomes a standalone charging tile. |
| `ROAD` | Ground or a building becomes road; demolition has its own price. |
| `BRIDGE` | Water becomes road, with passable tiles on two opposite sides. |
| `DEPOT` | An open road tile becomes a depot; operating-cost rent applies. |
| `CHARGING_HUB` | Adds two charging slots to an existing finite-slot depot, up to the per-depot level limit. |

Example city settings (illustrative prices, not automatic defaults):

```json
"infrastructure": {
  "enabled": true,
  "prices": {
    "charger": 150,
    "road_ground": 50,
    "road_demolish": 150,
    "bridge": 300,
    "depot": 500,
    "charging_hub": 250
  },
  "limits": {"hub_levels": 3}
}
```

All fields are required when this optional block is present. Prices are
`ceil(base × cost_multiplier(P))`; zero is free, not disabled. Hub levels are
limited per depot, not city-wide. Charger, road, bridge and depot builds have no
count cap; whether chargers can be bought at all follows the `charging_purchase`
mechanic unlock (schema version 15 removed `limits.chargers`).

Network builds require `enabled` and the `infrastructure` mechanic. Chargers
also retain their independent `charging_purchase` unlock, so migrating a city's
charger settings does not enable the rest of the network-building mechanic.
The tile must be revealed, reachable from the main depot after building, and
free of conflicting entities, cars and reserved future city sites. Announced
closure tiles and currently closed tiles cannot be built on. Hubs are the
exception to the entity/car exclusion because they upgrade an existing depot.

Ask `delivery { buildQuote(id, kind, x, y) { price valid reason } }` before
committing. Its engine `BuildPreview` uses the same validation and affordability
checks as the command and returns the current price and refusal reason without
changing gameplay state. `reason` is empty when `valid` is true.
A quote does not reserve a tile or price: changes before the mutation can
invalidate it. Successful decisions are saved in `builds` and replayed after
the tier log without charging again; older placed-charger saves are migrated
into this unified log.

## Operating costs

The optional `economy` block holds the operating costs. It needs the `economy`
mechanic unlocked (tier 0 of every shipped city) and the block present.

At each positive day boundary, after movement:

- Wages are `class.wage_per_day × cost_multiplier(P)`. A car on a depot tile
  pays `economy.parked_wage_share` of that wage; parking is cheaper, not free.
- Maintenance is `class.maintenance_per_day × (1 + odometer / aging_steps)
  × cost_multiplier(P)`, only when the car moved since its previous daily bill.
  The saved last-day odometer prevents maintenance being charged again after a
  restart or on a day without movement.

Bills round upward to whole dollars per car. Use the unlocked calendar's
`day_ticks`, or `economy.billing_day_ticks` when the calendar is absent or locked.
At each positive month boundary, every depot after the first and every
player-placed charger also pays its configured rent, scaled by the pressure cost
multiplier. Authored and tier-granted chargers do not count as placed chargers.
Recurring bills remain owed even when cash is exhausted.

Resale with the economy unlocked is:

```
paid price × resale_share × max(resale_floor,
                                1 - odometer / (aging_steps × resale_life_factor))
```

It rounds down; free starter/granted cars have no resale value. Without the
economy mechanic, ordinary unaged resale remains 70% of actual paid price.
Clients should use the car's `resaleValue`, not recalculate it from its list price.

The nullable snapshot `economy` reports daily and monthly cost estimates, cash
runway in months, the next billing tick and per-car wage, maintenance, mileage
and resale quotes. Forecasts assume cars away from a depot keep working; already
incurred maintenance remains in the estimate when a car parks. They do not
predict future income or purchases. Zero recurring cost reports zero runway,
not an infinite JSON number.

`Ledger.OperationsPaid` and `Ledger.TowFees` are lifetime recognized expenses;
neither reduces `moneyEarned`. Wages, maintenance and rent have separate cash
kinds and the common `OPERATIONS` report category. Historical upkeep entries and
counters are migrated to operations when old saves load; stored analytics also
include historical upkeep costs. City schema v7 converts old upkeep knobs into
the explicit economy block.

`game/engine/economy_pacing_test.go` retains the stable canary workload.

`deliveryTowCar` charges route distance times `fleet.tow_fee_per_tile`, floored at
`fleet.tow_fee_min`, clamped to available cash so a broke stranded car can
recover. It can also recall a healthy car. The recalled car then rests at the
depot for `fleet.tow_cooldown_ticks` plus `fleet.tow_cooldown_growth` for every
prior tow it has taken (20 + 10 per prior tow on the shipped maps). It may not
move during the rest but still charges; its queued route is kept, and the
rejection is `TOWED`. Orders it had been assigned but not yet picked up return
to the pending pool so another car can take them; cargo already aboard stays
aboard, because a tow moves the vehicle rather than its boxes. Both cooldown
fields default to 0 on older custom maps, which disables the rest period.

Every balance movement lands in `Ledger.Cash`, exposed as `cashEntries`: signed
amount, resulting balance and car attribution where applicable. Wages and
maintenance are per-car rows; rent is fleet-wide. A charging session is one row
when it fills or leaves, not one row each tick. Non-recurring expenses clamp to
available cash. The full statement is saved; query and stream snapshots retain
the same recent window, bounded at 200 rows.

## Kitchen preparation

The optional `kitchen_prep` mechanic gives kitchens `prep_ticks` per menu item
and parallel `slots`. Without it, pickup remains immediate on arrival. Kitchens
and customer addresses hold any number of cars, so a shared pickup or dropoff
never blocks a second delivery; a standalone charger is still bounded by its own
`capacity`, and roads still hold one car.

Food reserves preparation slots when an order spawns, in deterministic
creation-tick/ID order. `readyTick` is saved; finished preparation frees its slot
even while food is waiting for collection. Quoted travel deadlines include
remaining preparation time. Snapshot kitchen points expose queue length
(preparing or waiting to prepare, not ready food) and slot count.

A car assigned before arrival can wait on the kitchen tile and collect on the
first ready tick without another move. Arriving after readiness collects
immediately. Assigning work to a car already parked there is not an arrival:
it must leave and return. The saved arrival marker preserves this distinction
across restarts. Shipped maps configure kitchen preparation and unlock it at tier
4 of the default city.


### Monthly report

The checking account is also summarised by accounting month. A month is the
map's **`ticks_per_month`** (600 on the shipped map, at `tick_ms` 600, so about
six minutes of unpaused 1x play), and five months across the 3000-tick canary run. The game has
no wall clock calendar, so a tick-defined month is what makes a replay produce
identical reports. Shorter months split a delivery run across rows; longer
months leave a short session with only one row.

`Ledger.Months` is derived from `Ledger.Cash`: every `recordCash` call folds the
entry into its month, and `ImportState` rebuilds the summaries from the saved
statement. It is not serialised, so old saves backfill automatically and the
statement remains the only source of truth. A snapshot carries at most 3
months, newest first; quiet months are zero rows so month numbers do not skip.

Each month exposes positive `income` and `expenses` magnitudes, `net`, and a
category breakdown. The categories group the statement kinds:

| category | cash kinds | side |
|---|---|---|
| `DELIVERY_INCOME` | `DELIVERY`, `LATE_DELIVERY`, `TIP`, `BATCH_BONUS` | income |
| `REWARDS` | `GRANT` (achievements), `CONTRACT_BONUS` | income |
| `ORDER_FINES` | `ORDER_FINE` (expired orders), `CONTRACT_PENALTY` | expense |
| `OPERATIONS` | `WAGE`, `MAINTENANCE`, `RENT`, `AUTOMATION`, `INTEREST`, `LEASE`, `LEASE_EXIT`, `GIG_SHARE`, `INSURANCE`, `INSURANCE_COVERED` | either |
| `CHARGING` | `CHARGING` (paid charging sessions) | expense |
| `TOWS` | `TOW` | expense |
| `CAR_PURCHASES` | `CAR_PURCHASE` | expense |
| `CAR_SALES` | `CAR_SALE` | income |
| `BUILDS` | `BUILD`, `LICENSE` (tier and automation licences), `VEHICLE_MOD`, `LEASE_DEPOSIT`, `BUSINESS_PURCHASE`, `BUSINESS_CAPEX` | expense |
| `BUSINESS` | `BUSINESS_INCOME`, `BUSINESS_LOSS` (a kitchen's own trading) | either |
| `CASH_FROM_ASSETS` | `BUSINESS_SALE` (capital released, not earned) | income |
| `OTHER` | `WIN_BACK` and any future kind | either |
| `OPENING` | `OPENING` (starting balance) | excluded from monthly totals |

Opening capital is deliberately not income: a map that starts with $100 has not
earned $100 in month 1. The account statement still shows the opening row.

## Disruptions

Optional `disruptions` settings and the `disruptions` mechanic enable announced
shocks. `announce_lead_ticks` separates announcement from activation;
`window_ticks` defines the sampling window. Each configured kind has `weight`,
`duration_min`, `duration_max` and `from_tier`; omitted kinds do not participate.
Without `disruptions` there are no shocks; there is no separate closure scheduler.
The closure kind also requires `max_concurrent` (0 means uncapped). Its cap uses
chronological timing reservations; rejecting an unsafe placement can leave a
reserved slot unused rather than rerolling a replacement.
The `disruption_rate` pressure curve gives the expected count per window, using
the tier and pressure at that window's opening, not the time a client reads it.
Selection is deterministic; rejected unsafe closure candidates can reduce the
number actually scheduled.

| Kind | Active effect |
|---|---|
| `closure` | Blocks entry to its street tiles, rendered `X`; a car already there can leave. |
| `storm` | Adds `storm_step_add` on ground, then multiplies affected movement battery drain by `storm_drain_mult`; scoped to a district or the whole map. |
| `outage` | Stops charging at affected district chargers and depots; charging-route queries omit them. |
| `festival` | Multiplies district demand and customer frequency by `festival_mult`, and adds `festival_express_add` to eligible express weight. |
| `strike` | Stops one kitchen's pickups and new order routing, and pauses unfinished preparation; order deadlines are not extended. |

The snapshot's `forecast` contains announcements only during
`announceTick <= tick < startTick`; `activeDisruptions` contains effects only
during `startTick <= tick < endTick`. Thus an event moves out of the forecast
exactly at its start and has no effect at its end tick. Both lists expose id,
kind, timestamps, affected tiles, district and kitchen id as applicable.
`closures` is the active closure map/routing view, not the full disruption list.
Forecasts are advisory; they do not block roads or disable charging early.

`disruption_announced`, `disruption_started` and `disruption_ended` events mark
the lifecycle. The schedule and targets are re-derived after loading; announced
targets do not reroll because of a subsequent build or tier. Closure placement
uses the city at announcement and preserves the reachability safety rule,
including overlapping closures; entity and charging tiles are excluded.

## Monthly contracts

With optional `contracts` settings and the `contracts` mechanic unlocked,
`contractOffers` presents deterministic monthly offers. The config sets
`offers_per_month`, `offer_window_ticks`, `max_active` and each template's
pressure curves. Terms use the month's opening pressure, not pressure at
acceptance or settlement. Accept a returned id with
`deliveryAcceptContract(id, offerID, ownerToken)`.

- `district_volume`: deliver the target in one district and meet the minimum
  on-time rate across its recorded outcomes for a bonus; failure costs a penalty.
- `kitchen_exclusive`: kitchen orders pay 20% extra while the commitment is
  active. Declines are refused; each expiry incurs `penaltyEach`.
- `zero_expiry`: avoid expiry for `target` ticks starting at acceptance.

`offerUntilTick` and `endTick` are **exclusive**. An offer cannot be accepted at
its cutoff. Outcomes count only from `acceptedTick` through `endTick - 1`;
an outcome on the next month's opening does not count against the expired
monthly commitment. Zero-expiry ends at `acceptedTick + target`, not at a
freshly recomputed month boundary. Settlement follows outcomes and operating
bills, before the bankruptcy check. Read returned timestamps and terms rather
than predicting an offer from current city settings.

`activeContracts` lists active accepted commitments; `contractHistory` lists settled
ones, with delivered/on-time/outcome/failure counters and settlement status.
Accepted terms and progress are saved, so later tiers and reloads cannot rewrite
the commitment. Bonus and penalty cash rows use `CONTRACT_BONUS` and
`CONTRACT_PENALTY` (reported under `REWARDS` and `ORDER_FINES`).

## Escalation report (evidence for pacing and economy changes)

`sim`, `perfect` and `escalation` share one reporter that closes a window per
accounting month (`ticks_per_month`, plus a final partial window) by differencing
the ledger between boundaries. Any change to pacing or economy quotes its
before/after numbers from this report.

```
just escalation                                   # perfect driver, city.json, 24000 ticks, seeds 1..48 -> tmp/escalation.json
just escalation sim games/delivery/maps/saopaulo.json 12000 1..8
go run ./games/delivery/cmd/drbrain escalation -driver perfect -f maps/city.json -ticks 4800 -seeds 1..4 -parallel 8 -out /tmp/esc.json
go run ./games/delivery/cmd/drbrain sim -report json -out run.json   # one seed; text table stays the default
```

`-report text|json|none` and `-out PATH` (`-` = stdout) apply to `sim` and
`perfect`; the default is the unchanged text table. `-seeds` takes `N`, `A..B`
(inclusive) or `A,B,C`; runs are listed in the order given and the output is
deterministic. The JSON is `{ "runs": [...], "aggregate": [...] }` (aggregate
only from `escalation`: mean/min/max/p10/p90 of every numeric field per window).

Per window: `start_tick`, `end_tick`, `spawned`, `delivered` (= `on_time` +
`late`), `expired`, `declined`, `money_end`, `income` and `costs` (sum of
positive and of negative cash entries in the window, so car and build purchases
count as costs), `runway_months` (`money_end` divided by the window's costs scaled to one month, floored at 1),
`reputation_end`, `cars_end`, `fleet` by class, `target_end`
(`World.TargetActive()`), `tier_end`, `pressure_end`, `peak_on_time_rate` and
`trough_on_time_rate`. Per run: `seed`, `map`, `ticks`, `bankrupt_tick` (-1 when
none) and `score`. These read current engine rules: bankruptcy reports the
actual frozen end tick, and peak/trough rates classify outcomes at their
transition tick.

## Tuning

The harness drivers are measuring instruments, not players, and each answers a
different question:

| Command | What it is for |
|---|---|
| `sim` | A simple reactive bot: the floor an attentive but unsophisticated player reaches. |
| `perfect` | A planning driver: the ceiling for planning, and a detector of planner or content faults (avoidable expiries). |
| `oracle` | The planner with travel skipped: an upper bound on what is left when route length is the only cost. |
| `beam` | A search over the planner's tuning knobs: evidence for or against changing the harness defaults. It never changes the game. |
| `escalation` | Many seeds in parallel with a per-month report: the evidence source for pacing and economy. |

The escalation report (§"Escalation report") is where balance claims come from.
Read it for the signals that matter to the design: `runway_months` (money stays
scarce), `expired` and `declined` against `delivered` (triage is forced), `target_end`
against `delivered` (demand outruns supply), `tier_end` and `pressure_end` (how
far the run climbed), the `fleet` mix, and `bankrupt_tick` and `score` per run
(escalation eventually beats the driver). Any pacing or economy change quotes
before/after numbers from this report, taken on the same command and seeds:

```bash
go run ./games/delivery/cmd/drbrain escalation -driver perfect -f games/delivery/maps/city.json -ticks 24000 -seeds 1..48 -parallel 8
for s in 1 42 999; do go run ./games/delivery/cmd/drbrain sim -f games/delivery/maps/city.json -ticks 6000 -every 6000 -seed $s; done
```

### Balance gates

`just balance` (`DRBRAIN_BALANCE=1 go test -run TestEscalationGates ./games/delivery/cmd/drbrain`)
holds the shipped `city.json` to the epic's gates on the perfect driver, seeds
1..48, until bankruptcy or tick 120000:

- **possible**: on-time (on time / delivered or expired) at least 85% each month
  through tier 10 on average, 75% for the worst seed;
- **challenging**: from tier 3 the tier-end runway (mean of the tier's last two
  windows) does not rise by more than 0.05 months per tier and the declined share
  does not fall by more than 0.01 per tier (tolerances approved on drbrain-moa.38:
  48-seed means still wobble by that much wherever a tier unlocks a mechanic);
- **wall**: median bankruptcy tier 15 to 25, no seed survives;
- **money matters**: mean runway 0.5 to 4 months at every tier from 1;
- **triage**: 10 to 30% of spawned orders declined after tier 2;
- **rhythm**: after tier 6, peak-hour on-time is below trough on-time, both measured
  without declines (a decline is the player's choice and lands a few ticks after
  the order, usually outside the rush hour that raised it);
- the reactive sim bot reaches tier 5 on the median.

Per-tier statistics only count seeds that finished the tier (a seed's last tier is
its collapse) and only tiers that at least half the seeds finished.
`DELIVERY_FAST=1` uses 8 seeds for a tuning loop, `DRBRAIN_BALANCE_MAP` points it at
a scratch copy of the city and `DRBRAIN_BALANCE_REPORT` re-scores a saved
`escalation -out` JSON. The shipped economy keeps the cost multiplier at
`0.2 + 0.65 P` (capped at 8), prices vans, trucks and rents at four to five times
the old base, makes express orders almost never serveable (`deadline_mult` 0.2,
weight capped at 18) so triage is forced from tier 3, and paces the ladder through
its requirements (generated districts carry one or two customers and a minimum
time in tier) so every run ends at tier 16 or 17.

Tests pin the structure rather than the difficulty. Content tests check, on all
four shipped maps, that every tier can be reached by meeting its requirements
(`TestEveryTierIsReachable`), that the clock alone walks the whole authored ladder
and opens the whole map (`TestClockAloneWalksTheWholeLadder`), that every mechanic is
unlocked by tier 10 (`TestEveryMechanicIsUnlockedByTierTen`), and that revealed
districts are reachable (`TestRevealedDistrictsBecomeReachable`).
`TestShippedOrderLadderKeepsVehiclesRelevant` checks that standard and bulk work
both stay available after bulk unlocks, `TestShippedCityDemandFollowsPopulation`
that queue depth follows the visible customers and not the fleet, and
`TestEconomyStableCanaryWorkload` that the economy keeps a canary workload alive
over 3000 ticks.

Design choices the harness shaped and the content still relies on:

- **Battery and charging create routing decisions.** The scooter holds 24 battery,
  a standalone charger restores 2 per tick and the depot 6, so long routes need a
  charger detour and a refill competes with the deadline clock.
- **Quantity pay is affine.** `orders.reward_bulk_base` and
  `orders.reward_bulk_per_box` (0.6 and 0.4 on the shipped maps) keep a full truck
  a good job without making it the only job.
- **Closures are checked against reachability.** A closure that would make an
  order undrivable is skipped rather than applied.
- **Demand counts customers, not cars or boxes.** The queue target is
  `visibleCustomers × target_per_customer(P)`, so buying capacity adds throughput
  and never demand.
- **Deadline slack is a pressure curve.** `deadline_slack(P)` tightens as the run
  climbs; too generous and the bot finishes everything, too tight and runs
  collapse.

A number taken once is not evidence about the rule it seems to describe. Every
driver is deterministic: the same command on the same build reproduces exactly,
so if two consecutive runs disagree, the *tree* changed between them and neither
result says anything about balance. A single seed is not evidence either; seeds
disagree, which is why `-seeds` and `escalation` exist. Quote figures with the
command, the seeds and the tree state you ran them on.

### The trade-off decisions in the harness

Both drivers take the new decisions, and both print what they took so a balance
result can be read against what was actually exercised rather than against what
the city merely offers.

- `perfect` runs `manageDecisions` (insurance before a forecast shock, overtime
  during a peak with work waiting, business buy/sell and menu pricing), `fitMods`
  and `gigTheIdle` each tick, and its summary ends with a
  `decisions mods=… leased=… gig=… insured=… kitchens=…` line.
- `sim` runs `botDecisions` before each step (`sim_decisions.go`): a naive policy
  per decision, so the reactive floor touches the same content.
- `escalation` reports per window: `mod_upgrade_spend`, `lease_spend`,
  `lease_deposit_spend`, `gig_share_spend`, `insurance_spend`,
  `insurance_covered`, `guarantee_bonus`, `surge_bonus`, `business_spend`,
  `business_income` and `business_holdings`. Each is a slice of `costs` except
  `business_holdings`, which is a level.

**A zero counter is only a finding if the policy could have fired.**
`TestBotDecisionsAreExercised` asserts the floor actually takes each decision, and
it exists because two harness bugs made decisions look merely unused: a lease
branch placed after an early return, and an idle check that read a car's odometer
before the tick and so compared it with itself, leaving every car permanently
"busy". Both were invisible in the report — the counters simply stayed at zero.

The gates need a long horizon. `balanceMaxTicks` is 120000 and runs end around
tier 16–17, so a short run (a few thousand ticks) cannot test the wall gate at
all: nothing ends, and "no seed survives" is untestable rather than passing.

The drivers never tire or misread the screen, so they bound what a human can do
on the planning side; they are not a promise. Late-ladder difficulty (decline
policy, contracts, disruptions) is worth a human playtest rather than more bot
data.
