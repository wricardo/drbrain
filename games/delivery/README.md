# DrBrain Delivery

A catalogue of cities that grows as you succeed. The shipped default is a
hand-authored city; players can create, publish and start sessions on their own
cities. You drive delivery cars by hand — one tile at a time, through the API —
between restaurants (pickup) and customers (dropoff), earning money that buys
cars and builds upgrades that physically change the map.

See [IDEA.txt](IDEA.txt) for the full design. This README tracks what actually
exists.

## Status

**Playable end to end.** P0 (city loading, validation, ASCII render,
reachability and build guards), P1 (tick loop, manual queued-move driving,
battery, charging, stranded/tow, multi-car), P2 (orders, deliveries, economy,
ledger, achievements/unlocks/builds, pacing harness), P4 (GraphQL API, session
persistence with rehydrate, per-session ticker), P6 (SvelteKit dashboard,
save picker, D-pad).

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

**All content is intended to be reachable.** The shipped city is designed so one
scooter and zero money can earn every build, every unlock and every tile;
`TestFullProgressionIsReachableFromTheStart` is the guard that plays it through
and fails if any of that becomes unearnable. Not built: MCP tools (deliberately
skipped).

## Progression

The player buys tier licences when ready; the council forces eligible expansion
if the player stalls (see §"Tiers"). New districts, customers and kitchens spread
the work across the city. Pressure combines the current tier with time spent in
it, so waiting does not freeze difficulty.

## Pressure

`P = tier + pressure.alpha_per_month × (tick − tierStartTick) / ticksPerMonth`.
`tierStartTick` is the last applied tier's tick (0 at tier 0); the snapshot's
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

| Stage | Tick | Opens |
|---|---|---|
| Corner Charger | 180 | charger + **Corner Cafe** customer |
| Harbour Gate | 420 | canal bridge + harbour district + bridgehead charger |
| Market Flats | 720 | paved south track + harbour home + **Dock Diner** |
| Hills Road | 1200 | hills district + charger + **Office Block** |
| Hilltop Kitchen | 1680 | depot charging bays + **Ridge Kitchen** + **Ridge House** |
| Night Market | 2400 | second harbour kitchen + **Night Flat** |

Every vehicle is money-only, and fleet size is money-limited: the depot accepts
any number of cars. The run starts with one scooter; every additional vehicle,
including a second scooter ($250), is bought. The **van** ($600, 24 boxes) is the
natural upgrade; the **truck** ($2100, 40 boxes) can be bought whenever the player
can afford it.
The map has **eleven customers** spread across downtown, the harbour and the
hills, and six kitchens once the tier ladder finishes. Early demand stays
downtown; later homes and restaurants open in the districts instead of piling
everything onto the starting blocks.

| Class | Hold | Price | Work it can carry |
|---|---|---|---|
| Scooter | 4 | $250 | 1–3 boxes |
| Van | 24 | $600 | 5–10 and 13–24 boxes |
| Truck | 40 | $2100 | 30–40 boxes |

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
- **How to play** (`/delivery/how-to-play`) is the player-facing guide: the core loop, every
  action with its app control and mutation, and the clock, map, order, battery,
  money, reputation and tier rules. Its numbers (prices, rewards, upkeep, tier
  ladder and district pay model) are read from the selected city's `cityConfig`,
  so they follow the map; the 70% resale is an engine constant.
- **[analytics]** overlays up to six saved sessions on one tick axis: cash,
  delivered boxes, reputation, a wall-clock timing series, order counters and
  per-tick levels (open, unassigned, carrying, on-time streak), and money-flow
  by category. It reads the indexed history projection, not the live session,
  so the last point can lag by one autosave interval. Reputation before the
  ledger migration has no history and starts at the session’s current value;
  the per-tick levels start at the first tick recorded after the gauge tables
  existed.

**Sessions start paused.** This game is manual driving, so a live clock would
expire orders while the player was still reading the screen. Unpausing is
available but off by default; agents and spectators can drive the clock at
1×/2×/4×.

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
per session, loaded and saved as one aggregate. Analytics must not parse that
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

Rebuild the derived tables from the authoritative payloads at any time:

```bash
DRBRAIN_DATABASE_URL=... drbrain backfill-delivery-history --dry-run
DRBRAIN_DATABASE_URL=... drbrain backfill-delivery-history
```

The public `delivery { leaderboard(cityId: "city") { rank sessionId score seed } }`
query reads this projection: finished STANDARD runs by default, optionally one
exact seed, with at most 100 rows. Scores sort descending; creation time and id
break ties deterministically. Public account display names are shown only while
the profile is public. Seeds are returned as decimal strings to preserve all
64 bits; seed filters use the signed 64-bit representation of those bits.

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
  -d '{"query":"mutation { deliveryCreateSession(id:\"demo\", seed:7) { session { id paused } ownerToken } }"}'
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
go run ./games/delivery/cmd/drbrain sim  [-f city.json] [-ticks N] [-every N] [-seed N]
go run ./games/delivery/cmd/drbrain perfect [-f city.json] [-ticks N] [-every N] [-seed N] [-handback]
go run ./games/delivery/cmd/drbrain oracle [-f city.json] [-ticks N] [-every N] [-seed N]
go run ./games/delivery/cmd/drbrain beam  [-f city.json] [-ticks N] [-seeds 1..8] [-width N] [-rounds N]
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

`go run ./games/delivery/cmd/drbrain sim` drives a scripted bot and prints a pacing table. It exists to
answer "is the queue starved or drowning?" with numbers. This is the shape of
`-ticks 1000 -every 500` on the default seed; the digits are illustrative and
were stale the last two times anyone checked them, so run the command rather than
quoting this:

```
  tick  open   tgt  deliv  late expired  strand   money    rep  box  cls
   500     3     7     37     0       2       0     423   3.64    2    0
  1000     3     8     81     1       8       0    9716   4.17    2    0
```

`open` tracks `tgt` when the fleet can keep up; `tgt` follows the configured
pressure curve and visible customer population. Re-run the command to refresh
the illustrative numbers above; they move with every pacing change.

That command prints the final row **twice**: the loop emits a row whenever
`tick % every == 0`, and then a summary row is printed unconditionally after the
loop. So whenever `ticks` is an exact multiple of `every` the same line appears
twice in a row. It is one run, not two — do not read a duplicated final row as
evidence the harness ran twice, and do not paste it into a doc as two samples.

`open` is live orders, `tgt` is the engine's actual demand target
(`World.TargetActive()` — `max(1, round(visibleCustomers × target_per_customer(P)))`),
`box` is the box count of the **largest open order** (so the table shows whether
quantity bands are actually rolling), and
`cls` is the number of **active street closures** — not a car class index,
despite the name.

`go run ./games/delivery/cmd/drbrain perfect` is the same harness with a planning
driver instead of the reactive bot, and is the ceiling to read the sim against.It takes the same `-f`, `-ticks`, `-every` and `-seed`, plus `-v` to log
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
money buys chargers where they cut the trip to charge the most (up to the city's
limit of six). It still sees an order only when the engine raises it, so it is a
ceiling for planning, not an oracle.

On 3000 ticks of the shipped map, delivered / expired (avoidable) / tows:

```
seed 0x5eed5eed   352 / 0 (0) / 0
seed 1            348 / 0 (0) / 0
seed 2            352 / 0 (0) / 0
seed 3            360 / 0 (0) / 0
seed 99           356 / 0 (0) / 0
seed 7            356 / 0 (0) / 0
seed 42           354 / 0 (0) / 0
seed 123          349 / 0 (0) / 0
```

Over seeds 1 to 48 it delivers 16971 orders and expires 6: 2 never claimed and 4
picked up but not delivered in time, with 1 tow and no refused move; 43 of
the 48 seeds have no expiry at all. None of the expiries is unavoidable: the
summary classifies an order that nothing in the fleet could carry and no balance
could buy as `unavoidable`, and since the 5 to 24 box bands lost their
`early_weight` (below) there are none. On the two São Paulo maps it expires nothing
in seeds 1 to 24 (7318 and 3373 orders delivered), with a few refused moves per
run on `saopaulo.json` (8 on seed 1, each replanned the next tick). The sim bot,
on seeds 1 to 3, 99 and the default, delivers 286 to 329 and expires 14 to 28.

Three planner faults only showed up with distance and took `saopaulo.json` from 8
to 20 expiries a run down to none. A car kept a charge decided for its old tour
and drove across the map to charge before a pickup next to it. A kitchen with one
access tile left two cars each waiting for the other, because the car with the
nearer deadline planned first and the one inside then had no way out. And a car
was recharged to full at a charger from which it could not set off, because the
address was more than one battery plus its reserve away.

`-handback` lets a car return an order it has not collected to the queue when its
tour would now reach the customer late, so another car can take it. The engine
re-quotes an order's deadline only on its first assignment and keeps it
afterwards, so handback no longer buys extra time, and on the same 48 seeds it is
now worse than the default: 10 expiries, all avoidable, with 39 of the 48 seeds
clean, against 6 expiries and 43 clean without it. The order the first car gives
up on has to be delivered by another car against the deadline it already had. It
stays **off by default**.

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

On 3000 ticks of the shipped map, against `perfect` on the same seeds:

| seed | perfect delivered | oracle delivered | perfect score | oracle score |
|---|---|---|---|---|
| 1 | 348 | 450 | 8611 | 9122 |
| 2 | 352 | 448 | 8635 | 9102 |
| 99 | 356 | 446 | 8727 | 9226 |
| 0x5eed5eed | 352 | 449 | 8562 | 9064 |

Both expire nothing, so the whole difference is service latency. That is what the
spawner rewards: a customer's cooldown restarts on spawn **and** on completion, so
a site's cycle is service time plus interval, and delivering faster raises the
arrival rate. The board is starved at every point of the run (`open` stays at 0 to
2 against a target of 8), so the planner is not the constraint on deliveries —
arrival rate is.

The oracle prints a `slips` column: final steps the engine refused because
another car was physically standing there. One or two in 3000 ticks is the
expected rate (the driver plans no contention but cannot place a car on an
occupied tile); a large number would mean it is not modelling something it thinks
it is.

```
$ go run ./games/delivery/cmd/drbrain oracle -ticks 3000 -every 1000
oracle: DrBrain City, seed 0x5eed5eed, 3000 ticks, stats every 1000

  tick  open   tgt  deliv  late expired  strand   money    rep cars   slips
  1000     0     4     77     0       0       0    9264   5.00    7       0
  2000     0     7    239     0       0       0   76051   5.00   11       0
  3000     0     8    449     0       0       0  200186   5.00   11       1
```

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

The mean is not the verdict. The run printed here scored a mean gain of **+4.8
while six of eight seeds got worse** — one seed gained +152, another lost −93,
and the mean was the residue of those two:

```
beam: perfect, DrBrain City, 3000 ticks, 8 seeds, width 3, 2 rounds
round  evals      mean  baseline      gain
base      1    8647.4    8647.4       0.0
   1     18    8652.1    8647.4       4.8
   2     46    8652.1    8647.4       4.8

VERDICT: only 2 of 8 seeds improved
  2 of 8 seeds improved, 6 worse; gain -93..+152 (stddev 70.8)

        seed  baseline     found    gain
         0x1      8611      8617      +6
         0x2      8635      8630      -5
         0x3      8711      8706      -5
         0x4      8562      8557      -5
         0x5      8634      8628      -6
         0x6      8574      8726    +152
         0x7      8756      8750      -6
         0x8      8696      8603     -93
```

So the tool now states a verdict and requires all three of: a strict majority of
seeds improved; the mean gain exceeds the standard deviation of the per-seed
deltas; and the worst loss is not as large as the best gain. Anything else prints
**NOT supported** and advises keeping `defaultTuning()`. The rule is deliberately
conservative — the cost of a false "supported" is a default changed on luck, and
every published table is measured against that default.

The conclusion from this run: **the hand-tuned defaults sit at a local optimum of
this policy family.** Nothing in these eleven knobs is worth changing, and the
real headroom is structural, not parametric — the oracle's +27% latency gap
(449 vs 352 deliveries) is where the game still has room.

It is a search over a policy, not an exact optimum, and the output says so. Per
tick the action space is per-car moves × assignments × purchases × tier, and the
order stream is coupled to play, so there is nothing exact to compute. A rollout
of 3000 ticks costs about 1.5 s (`Advance` alone is 18 µs/tick), which is why the
search is over ~11 parameters and not over tick-level actions — and why `-seeds`
multiplies the cost linearly.

A winning tuning is **evidence, not a change**. Propose it against
`defaultTuning()` with the numbers attached and re-run the pinned harness tests;
never apply it silently. If the verdict is NOT supported, the answer is to keep
the defaults.

```
$ go run ./games/delivery/cmd/drbrain map -f games/delivery/maps/city.json
DrBrain City 22x22: 3 kitchens, 6 customers, 1 depots, 2 chargers, items [meds pizza sushi]

.............##???????
.BB.BB.BB.BB.##???????
.BB.BB.BB.BB.##???????
...1..K......##???????
...
```

Legend: `#` water · `B` building · `.` road · `,` ground · `D` depot ·
`C` charger · `K` kitchen · `H` customer · `?` unexplored · `X` closed for
works · digits = cars.

The `1 depots` in that header is real output, not a typo in this README:
`City.Summary()` does not pluralise, so it prints `1 depots` and `1 kitchens`
whenever a count is one. The map itself is 22×22 with one depot and two
chargers.

## The city

22×22 grid, generated by `scripts/genmap.py` as a Manhattan street grid (streets
every third row and column, 2×2 blocks between them, a ring road at both edges).
Downtown is split from the harbour by a two-wide canal; the harbour sits behind
water to the east (reachable only after the Harbour Gate stage); the hills are
hidden to the south. One depot, three starting kitchens (Pizza Palace, Harbour
Fish Market, Hilltop Pharmacy), eleven customers after the tiers, two authored
chargers, one scooter. Tiers open the harbour and hills and adds three more
kitchens, so demand and restaurants spread across districts instead of piling
onto the starting blocks.

Districts are declared as rectangles in `city.json` and can start hidden — a
hidden tile renders `?` and is impassable until a build reveals it. This is what
makes "explore the map" literal. 182 of 484 tiles (38%) start hidden; 118 of
them are walkable, which is 51% of all 233 walkable tiles.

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
with no peak tick return -1. Neither mechanic is enabled in shipped maps yet.

Builtin cities ship from `games/delivery/maps`: `city` (`DrBrain City`, the default
22×22 map) and `saopaulo` (`São Paulo`, a 40×40 map with six districts). Builtin
city files live under `DELIVERY_CITIES_DIR` and are release-managed;
`DELIVERY_CITY` names the legacy default file and must live inside that
directory. Players create custom cities through `createCity`; those are
PostgreSQL `platform_maps` rows (owner, DRAFT/PUBLISHED), capped by
`DELIVERY_MAX_USER_CITIES` (default 200), and `pg_dump` is their only backup.
`cities`/`city(id)` expose the catalogue, including `builtin`/`ownerless` flags so the UI only
offers the admin key for shipped or legacy unowned rows; `createSession(cityId:)` picks the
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

The `grow_grid` growth effect (`width`, `height`; a zero axis is unchanged)
enlarges the grid in place: it never shrinks, rejects anything above
`MaxDimension`, and fills new cells with hidden buildings, so a stage can open
new frontier that later stages pave and populate.

## Tiers

The city climbs a ladder of tiers (`tiers` in the city file; `CitySchemaVersion` 4
replaced `growth` and `max_chapter`). Tier 0 is free, has no requirements and
applies at tick 0. Each later tier has a `license_price`, `requires`
(`min_tick`, `min_deliveries`, `min_reputation`), `council_grace_ticks`,
`forced_fee_share`, `effects` (the old growth-effect vocabulary, now `TierEffect`)
and `unlocks` (mechanic names, `engine/mechanics.go`).

- **Pull.** `deliveryBuyTier` buys the next tier once it is eligible: it charges
  the licence (`CashLicense`, reported under the `builds` category), applies the
  effects atomically on a city clone and refuses a tier that would strand a
  kitchen or customer. Only the next tier is ever eligible.
- **Push.** The council runs in phase 5 of `Advance`. The first tick the next
  tier is eligible starts its clock (`TierEligibleSince`, saved); when
  `council_grace_ticks` have passed it applies the tier anyway and charges
  `round(license_price × forced_fee_share)`. A warning event fires once when a
  quarter of the grace remains (graces under 4 ticks do not warn). Grace 0 means
  the council never forces the tier. With credit enabled, forced fees remain
  owed and can push the business beyond its borrowing limit.
- **Gating.** `World.Unlocked(m)` is true for a mechanic once an applied tier
  lists it; a city with no tiers falls back to `legacyEnabled(m)` per mechanic
  (configurable mechanics turn on only when their block exists; decline and
  charger purchases remain available).
- **Saves.** `SavedState.TierLog` (`Index`, `Tick`, `Forced`, `Fee`, `Skipped`) is
  replayed over the fresh city on import; ledger rows are not replayed, so a
  reload never charges twice. Saves older than version 3 get a log synthesized
  from the saved tick.
- **Migration.** The v3→v4 city step turns each growth stage into a free tier
  with `min_tick = stage tick − 1` and `council_grace_ticks = 1`, so the council
  applies it on exactly the old tick (`TestMigratedTiersFireOnTheOldStageTicks`).
  A free tier 0 that unlocks `charging_purchase` is inserted in front, and the
  street closures retain their tier gate (`closures.from_tier`). The subsequent
  pressure migration replaces the former per-stage pacing tables with curves.

## Credit, bankruptcy and run results

The optional, unlocked `credit` block provides a borrowing limit of
`credit_base + credit_per_tier × tier`. Purchases share `canSpend`; standard
runs may spend down to the negative limit, never beyond it. Recurring bills
and council fees remain owed even when the limit is exhausted.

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
retry and analytics. Seeds travel as decimal strings to avoid browser rounding.

## Route planner and dispatcher

Automation is optional, tier-unlocked and separately licensed. `automation`
sets licence purchase prices/daily fees, recharge target, battery margin,
idle-depot policy and maximum rule count. Fleet-wide `CashAutomation` fees
are operating expenses, not a charge per car.

`driveTo` replaces stops and immediately queues a closure-aware BFS path.
Routes deliberately ignore cars and forecast disruptions. They queue at most
64 steps; empty/rejected routes replan, and an unreachable destination clears
the goal with an autopilot-stuck event. `setAutoRun` follows assigned pickups,
then deadline-ordered cargo, with cold cargo first when supported. It diverts
to reachable charging when the next leg plus margin will not fit, then stays
until the recharge target. It never assigns or tows by itself. Manual movement,
clearing moves or towing cancels automatic driving.

The dispatcher runs before route planning. Rules run by priority/ID and pending
orders by deadline/ID. The first matching rule filters kind, district, boxes and
pay, then chooses among auto-run cars of allowed classes using nearest,
least-loaded or most-battery selection. Reserved pickups consume capacity.
Auto-decline requires no feasible eligible vehicle; a temporarily full hold is
not itself proof of infeasibility.

Licences, stops, auto-run/charging intent, rules, generated IDs and monthly
assignment/decline counters survive saves. Reading a new month's counters
does not mutate history. UI controls cover licences, per-car/fleet auto-run,
click-to-drive, visible stops and rule editing/up/down priorities. `g` selects
drive-to mode and `r` toggles auto-run.

## Depot cargo transfer

An applied tier must explicitly unlock `transfer`; tierless cities keep it
disabled. `deliveryTransferOrder(id, orderId, toCarId, ownerToken)` moves one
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
quotes, dispatcher choices, charger searches and autopilot. Terrain, reveal,
build and closure transitions invalidate the derived memo; it is never saved.
Measure the engine tick with:

```bash
go test ./games/delivery/game/engine -run '^$' -bench '^BenchmarkAdvance$' -benchmem -count=5
```

## Layout

```
cmd/drbrain         engine CLI (map / play / sim / perfect / oracle / escalation)
game/engine         world model: terrain, cars, orders, tick loop, builds, closures
game/session        live sessions, persistence, rehydrate, ticker goroutine
game/config         city catalogue (builtin files + PostgreSQL rows)
graph               generated SDL, resolvers, conversions
graph/model         hand-written Snapshot/LedgerView bound in gqlgen.yml
metrics.go          Prometheus collectors for the host metrics listener
scripts             genmap.py (map generator)
maps/city.json      the shipped default city, generated by scripts/genmap.py
maps/saopaulo.json  a second, larger 40×40 city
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
- **Cars cannot share a tile, except depots.** A road holds one car; a depot
  accepts any number of cars (fleet size is money-gated) and a charger holds its
  authored `capacity`, so fast charging still has a queue. The limit is on
  *entry*: a car already on a full tile may always drive off, the same rule as
  street works.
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
    `lastReject` and re-queue or `clearMoves` before continuing.) Measured three
    ways over 3000 ticks on the shipped map: waiting behind traffic was
    250 delivered / 49 expired / 0 tows on the engine of the time; detouring
    while pricing the detour 79 / 177 / 34; detouring while pricing the straight
    route 198 / 89 / 84. Those three were not re-run since: the same wait-behind
    driver now measures 325 delivered / 14 expired / 17 tows / reputation 5.00
    on the default seed (154 / 111 / 36 / 0.61 before the harness fixes in
    known-issues #8), and 316 / 286 / 329 / 324 delivered at seeds 1 / 2 / 3 / 99.
    The collision on/off comparison (247/245/240 against 269/240/253, reputation
    4.83/5.00/4.90) is likewise from the older engine and not re-measured.
- **Charging takes time and, away from home, money.** Depots restore the map's
  `charging.depot_rate` for free; standalone chargers restore
  `charging.charger_rate` (6 and 2 per tick on the shipped map) and bill per
  tick. A full top-up therefore takes multiple ticks and competes with the
  delivery clock. This is what makes routing a decision instead of a free reset.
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

  These optional kinds remain disabled in shipped maps until content calibration.
  City schema 9 migrates explicit lifecycle knobs for existing custom kinds;
  save version 9 carries cargo timers, scheduled lead and batch membership.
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
- **The vehicle ladder is capacity-driven.** Scooter 4 boxes, van 24, truck 40;
  all three are purchasable with money alone, and the depot parks any number of
  cars. Larger bulk offers arrive as pressure rises. A player who ignores
  capacity sees oversized orders expire; a player who buys capacity can take
  larger work. There is no fleet-size gate beyond money.
- **Deadlines are computed, and only ever extended on assignment.** Spawn sets a
  window from `route * slack`; assigning recomputes it from the courier's actual
  position so a player is not punished for an order appearing while the fleet
  was busy. It does not *restart* the window: the new value is applied only when
  it is later than the existing one (`if fresh > o.DeadlineTick`), so assigning a
  car that is already close cannot shorten a deadline the player was quoted.
  Slack is the city's `deadline_slack` pressure curve evaluated at quote time.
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
  service windows. Picked-up cargo must be delivered or allowed to expire. Tiered cities must unlock `decline`; legacy
  cities without tiers have it immediately. Shipped cities do not unlock it yet.
  The command is API-only; no dashboard decline control is added here.
  Declining starts the customer's normal cooldown, preserves any `assignedCar`
  as history, and does not reset the on-time streak. It still counts in the
  score's terminal-outcome denominator, so declining lowers the on-time rate.
- **Customer relationships are optional.** The root `satisfaction` settings
  block enables them in cities without tiers; tiered cities must also unlock
  `satisfaction`. The root `customers` key remains the locations array.
  Shipped maps do not enable relationships yet. Scores S clamp to [0,100].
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
  active-order map markers. No new dashboard controls are added here.
- **Reputation is clamped to [0, 5].**
- **Tiers are pulled by the player and pushed by the council.** A tier applies
  once, atomically (see §"Tiers"). The tier log is saved; the city is rebuilt
  by replaying it. `Tier()` is the index of the last applied tier and contributes
  to pressure together with time in the tier; pressure drives pacing curves.
- **Charging rate is a per-charger config knob**, because it is the single most
  balance-sensitive number in the game. See §"Charging cost" and §"Tuning".
- **Unknown config fields are errors**, because most knobs are pacing
  multipliers where a silent zero would be harmful. Every required knob is
  validated at load and in `NewWorld`, so a missing value fails the map instead
  of silently running with zero. Suggested values are documented on each
  `CityConfig` field.

## Charging cost

Depot charging is free. A standalone charger bills
`charging.charger_price_per_tick` dollars for a full tick of
`charging.charger_rate` battery. The charge is priced by the energy actually
delivered, not by wall time: a partial final tick costs proportionally less,
rounded up so a one-unit top-up is never free.

```
cost of one tick = ceil(price_per_tick * units_delivered / rate)
```

With the shipped $1/tick at 2 units, a full 24-battery scooter costs $12 over
12 ticks; topping up one unit costs $1. The bill accrues on the car and is
written as **one** `CHARGING` statement row when the car fills or leaves the
bay, so a top-up does not bury deliveries under a dozen $1 lines. A car towed
off a paid bay settles first, then pays the tow fee. `car.chargeDue` exposes
the open bill so the fleet panel can show it while charging.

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
`chargerRate` and `chargerPricePerTick` on static city previews and session
snapshots. Snapshot `infrastructure` separately exposes `enabled`,
`prices { charger roadGround roadDemolish bridge depot chargingHub }`,
`limits { chargers hubLevels }` and enum-valued `allowedKinds`.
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
  "limits": {"chargers": 6, "hub_levels": 3}
}
```

All fields are required when this optional block is present. Prices are
`ceil(base × cost_multiplier(P))`; zero is free, not disabled. A zero charger
limit disables additional chargers; hub levels are limited per depot, not
city-wide. Road, bridge and depot builds have no count cap.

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

The optional `economy` block replaces fleet upkeep. Tiered cities must unlock
`economy`; cities without tiers enable it by supplying the block.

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

`game/engine/economy_pacing_test.go` retains the stable canary workload. Content
calibration also measures the perfect driver's runway over 12,000 ticks.

`towCar` still charges route distance times `tow_fee_per_tile`, floored at
`tow_fee_min`, clamped to available cash so a broke stranded car can recover.
It can also recall a healthy car.

Every balance movement lands in `Ledger.Cash`, exposed as `cashEntries`: signed
amount, resulting balance and car attribution where applicable. Wages and
maintenance are per-car rows; rent is fleet-wide. A charging session is one row
when it fills or leaves, not one row each tick. Non-recurring expenses clamp to
available cash. The full statement is saved; query and stream snapshots retain
the same recent window, bounded at 200 rows.

## Kitchen preparation

The optional `kitchen_prep` mechanic gives kitchens `prep_ticks` per menu item,
parallel `slots`, and physical car `bays`. Without it, pickup remains immediate
on arrival and kitchens hold one car unless bays are explicitly authored.

Food reserves preparation slots when an order spawns, in deterministic
creation-tick/ID order. `readyTick` is saved; finished preparation frees its slot
even while food is waiting for collection. Quoted travel deadlines include
remaining preparation time. Snapshot kitchen points expose queue length
(preparing or waiting to prepare, not ready food) and slot count.

A car assigned before arrival can wait on the kitchen tile and collect on the
first ready tick without another move. Arriving after readiness collects
immediately. Assigning work to a car already parked there is not an arrival:
it must leave and return. The saved arrival marker preserves this distinction
across restarts. Kitchen preparation stays disabled in the shipped maps until
the authored progression enables it.


### Monthly report

The checking account is also summarised by accounting month. A month is the
map's **`ticks_per_month`** (600 on the shipped map): about three minutes of
unpaused 1x play, and five months across the 3000-tick canary run. The game has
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

| category | kinds | side |
|---|---|---|
| `DELIVERY_INCOME` | delivery, late delivery | income |
| `REWARDS` | achievement grants | income |
| `ORDER_FINES` | expired orders | expense |
| `UPKEEP` | fleet upkeep | expense |
| `CHARGING` | paid charging sessions | expense |
| `TOWS` | tow fees | expense |
| `CAR_PURCHASES` | buying cars | expense |
| `BUILDS` | city builds | expense |
| `OTHER` | any future kind | either |
| `OPENING` | starting balance | excluded from monthly totals |

Opening capital is deliberately not income: a map that starts with $500 has not
earned $500 in month 1. The account statement still shows the opening row.

Before the pressure-curve migration, eight seeds × 3000 ticks produced **216–266
deliveries** (mean ~236), **44–79 expiries**, and reputation **3.14–5.00**. Every
seed reached tier 5 with 11 cars (1 scooter, 7 vans, 3 trucks); fleet size is
money-limited, not slot-limited.

A single seed is not evidence about the mechanic, and it is how this feature was
nearly mis-tuned twice. Eight seeds (`sim -seed 1..8`, one isolated directory per
config so parallel runs cannot share a map file) give the table above: mean
**240.6** deliveries at 120/1 against **245.8** with upkeep off, minimum 220
against 236, and zero collapsed runs either way.

Treat the absolute values as a snapshot and **reputation plus the tow count** as
the signals to watch: reputation is the thing that zeroes when a run collapses,
and tows move with anything that changes how often cars strand.

Treat the absolute values as a snapshot and **reputation plus the tow count** as
the signals to watch: reputation is the thing that zeroes when a run collapses,
and tows move with anything that changes how often cars strand.

**The `fleet` block is required**; set `upkeep_interval_ticks` to 0 to disable
upkeep explicitly, which keeps the pre-upkeep economy. A `_comment` key is *not*
allowed in the block: the loader uses `DisallowUnknownFields`, so documentation
lives here rather than in the JSON.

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
Forecasts warn the dispatcher; they do not block roads or disable charging early.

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
`deliveryAcceptContract(id, contractId, ownerToken)`.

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
`CONTRACT_PENALTY`.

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

## Tuning (what the harness found)

The numbers in `maps/city.json` were not guessed. `go run ./games/delivery/cmd/drbrain sim` found:

- **A 12-battery scooter could not reach the second customer at all.** An
  earlier layout shipped a 30-step round trip on a 12-step budget, so roughly
  half of all orders were mathematically impossible. Battery is now 24 and the
  map is laid out so long routes *require* a charger detour.
- **A 1/tick charger was worse than useless.** Refilling 24 battery took 24
  ticks — longer than an entire deadline. Charger rate is now 2/tick, depot
  6/tick.
- **Deadline slack is the whole difficulty curve.** Generous slack lets the bot
  finish almost everything; too little collapses the run. Slack now starts at
  **3.0** and tightens to 2.6 by the last tuning step.
- **Quantity pay had to be sublinear.** At linear per-box pay, a full truck
  out-earned any number of small runs and order choice stopped being a
  decision. `0.6 + 0.4×qty` keeps a big job good without making it the only job.
- **Closures had to be checked against reachability.** Reported before the guard
  existed: 72 of 175 orders undrivable while the bridge was shut (historical, and
  not reproducible now that the guard is in). A closure that fails the check is
  skipped rather than applied, and hiding a district today yields 0 impossible
  orders out of 267 spawned.
- **The queue target had to count cars, not boxes.** A capacity-based target
  asked for thirty concurrent orders the moment a truck exists, which makes
  every other tuning number meaningless.

Balance figures are not pinned here. Any digit written down has gone stale within
the hour twice today (the same table read 463/468/433, then 477/500/460, then
469/431/459 after the upkeep retune), because pacing is still being tuned and
every run of the harness is deterministic but every *tree* is not. A figure that
cannot be reproduced by the command beside it reads as a measurement and is
actually a memory, so what follows is the shape and the command instead:

- **Deliveries rise while the city and fleet grow**, then plateau when the
  schedule is exhausted and the demand queue is comfortably served.
- **Expiries cluster after a demand step**, when the city adds customers or a
  newly eligible kind before the player has bought the matching vehicle.
- **Every seed reaches tier 5 with a money-limited fleet**, typically 11 cars
  (1 scooter, 7 vans, 3 trucks) because the bot stops adding throughput once the
  demand target is covered.
- **Seeds disagree by roughly ±10%** on deliveries in the historical pacing run. That
  spread is the reason a single-seed claim about a balance change is not
  evidence; see §"Fleet running cost" for the 8-seed method used when a number
  actually matters.

```bash
for s in 1 42 999; do go run ./games/delivery/cmd/drbrain sim -f games/delivery/maps/city.json -ticks 6000 -every 6000 -seed $s; done
```

If you need exact figures, run that and quote it with the date and the tree state
you ran it on.

A number taken once is not evidence about the rule it seems to describe. `sim` is
deterministic: the same command on the same build reproduces exactly, so if two
consecutive runs disagree, the *tree* changed between them and neither result says
anything about balance. Check that before attributing a difference to a mechanic.

The harness bot drives optimally and never idles, so it sets a floor rather than
a promise: a human will not match it, and the late curve is deliberately not
tuned against it. Worth revisiting with a human playtest rather than more bot
data.
