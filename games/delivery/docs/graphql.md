# DrBrain Delivery — GraphQL API

GraphQL is the **only** transport. There is no REST surface. The canonical schema
is `graph/schema.graphqls` at the repository root; both the Go server types and
the TypeScript client types are generated from it.

- Endpoint: `POST /graphql`
- Agent guide: `GET /delivery/llms.txt` (rendered by the platform from `llms.txt.tmpl`)
- Playground: `GET /graphql/playground` (interactive query editor)
- Schema: [`graph/schema.graphqls`](../../../graph/schema.graphqls) (canonical);
  `games/delivery/graph/schema.graphqls` is generated

```bash
just restart       # regenerate schema, build web + binary, serve on :8181
just regen         # after any schema edit
go run ./cmd/gentypes -check   # TypeScript client types are current
```

## Generated types, both directions

| Direction | Generator | Output |
|---|---|---|
| schema → Go | gqlgen | `graph/generated/`, `graph/model/` |
| schema → TypeScript | `cmd/gentypes` | `web/src/lib/graphql-types.ts` |

Neither side hand-maintains a copy of the schema. `go run ./cmd/gentypes -check`
and `go run ./cmd/split-schema -check` fail when generated output is stale, so a
schema change without regeneration breaks the build instead of silently shipping
a lying client.

**Queries go through the `delivery` namespace; mutations are flat root fields.**
Wrap a query in `delivery { … }` (`query { delivery { … } }`). Every mutation is
a top-level `Mutation` field named `delivery` + the capitalized operation
(`mutation { deliveryMoveCar(…) { … } }`); root mutation fields run serially, so
aliased mutations in one document keep their order. The mutation names in the
prose below (`moveCar`, `setSpeed`, …) are the operation names without the
`delivery` prefix. Subscriptions stay
flat at the operation root: `subscription { deliverySession(id: "…") { … } }`.

Schema type names carry a `Delivery_` prefix (`Delivery_Snapshot`,
`Delivery_OrderView`, …); the prose below uses the short names. The
[schema index](#schema-index) at the end lists every query field, mutation,
type and enum with the section that explains it.

## Specialized order and access fields

`Order.kind` chooses lifecycle rules independently of the item. Read
`readyTick` before kitchen arrival, `spoilTick` for cold cargo's last safe
delivery tick, and `batchId` for linked work. `SPOILED` is terminal and counts
as a service failure; it is distinct from ordinary deadline expiry.

Batch assignment reserves the sum of all uncollected members on one car.
Assign/unassign/decline through any member acts atomically on that group.
`batches { id members delivered onTime bonus }` (`Delivery_BatchView`) exposes progress and the
all-on-time bonus. Scheduled orders keep their ready-plus-window deadline
when assigned. Express loses its premium on late delivery; VIP relationship
effects and offer limits are configured per city.

With `vehicle_access` unlocked, lane access, restricted terrain and peak
district rules can reject movement with `RESTRICTED`. Closure exemptions are
class-specific. Customer deadline distances remain class-agnostic.

Optional ascension picks one modifier per procedural tier from a deterministic
pool permutation, without repeats until the pool is exhausted. Later cycles
stack repeats in tier order. Query `modifiers { id title description stacks }` (`Delivery_ModifierView`);
the server derives it from saved TierLog on reload. Modifiers can change
pressure curves, kind weights, preparation duration or churn thresholds.


## Commands vs. the clock

**A move does not move the car.** `moveCar` appends steps to a car's movement
queue; the tick loop applies at most one queued step per car per tick. Pass the
whole route in one call (`directions: [EAST, EAST, NORTH]`) rather than one
mutation per tile. Each car
has its own queue, so driving several cars by hand is unambiguous, and an agent
can preload a route for the running clock. A car may hold up to 64 queued
steps (`LIMIT_REACHED` beyond that, and the whole route is rejected rather than
partially queued); `clearMoves` empties the queue when traffic
or a closure invalidates the plan. A rejected step is spent, not retried.

**Every session starts paused, including a restored one.** Manual driving is
available from the start; optional purchased automation does not run while the
clock is paused. Unpause with `setSpeed`: the clock is the only thing that
advances the world.

**CHANGED (was an asymmetry, now uniform):** loading a save used to restore the
`speed` stored in the save and start ticking immediately. It now always comes
back **paused**, and the client opts in to the clock explicitly. Verified against
a live server:

```
createSession          -> { tick: 0, paused: true,  speed: 0 }
setSpeed(2) + save     -> { tick: 0, paused: false, speed: 2 }
evictSession (unload)
session(id) reload     -> { tick: 0, paused: true,  speed: 0 }   # paused
```

Two reasons it is not negotiable, both observable:

1. A client that opens a save while the player is still reading would otherwise
   advance the world — and expire their orders — unattended.
2. With operating costs enabled, a resumed-at-2x save drains money from a
   session nobody is playing.

The corrupted-speed fallback therefore no longer applies on load: a save whose
stored speed is `99` also comes back paused, because the stored speed is no
longer used to start the clock at all. It is still *reported* by `Session`
(`speed` in the list view) so a save picker can show the pace a save was left at.

`tickMs` is the wall-clock length of one tick at 1x, from the city config. The
server recomputes the interval each iteration instead of using a fixed ticker, so
a speed change takes effect on the next tick and a paused session never
accumulates ticks to fire in a burst on resume. The cost is that each interval
includes the tick's own work time, so a long run drifts slightly slower than
`tickMs / speed`. Do not treat `tick` as a wall clock; use `waitUntil` when you
need exact tick boundaries.

**`waitUntil` returns a snapshot, and its `events` is just the window you
waited through** — from the tick the call started on to the tick it reached.
A polling loop therefore pays only for what changed:

```graphql
mutation {
  deliveryWaitUntil(id: "demo", ticks: 1, ownerToken: "…") {
    tick
    events { tick type message carId }
  }
}
```

A wait holds the request open for its whole span, so one call may cover at most
a minute of wall clock at the clock's current speed: about 100 ticks at 1x on a
600 ms tick, 400 at 4x, fewer on cities with a longer `tickMs`. Asking for more
is `INVALID_ARGUMENT`, so a long stretch is several calls.

The clip only affects `events`; every other field is the full snapshot. For
older history use the `events` query, which also carries the
`oldestTick`/`truncated`/`capacity` diagnostics.

`durationSeconds` is the wall-clock span from the first completed tick to the
latest one, in whole seconds rounded down; it is 0 before the first tick. It
answers "how long did this run take", not "how much simulated time passed":
pauses between ticks count, the value freezes while the clock is stopped, and
ticks advanced by hand (`Do`, the paused tick mutation) count too. A reloaded
save keeps its measurement because the bounds are seeded from the session's
`delivery_tick_snapshots` rows (`min`/`max` `created_at`), which are written per
tick. Unlike `tick × tickMs`, it stays correct when speed changes; unlike a
difference of two `recordedAt` values, it is one field. Both are wall-clock
times taken at the tick, so expect sub-second rounding, not exact tick
boundaries.

**Saving is implicit in more places than the name suggests.** `saveSession` is
the explicit one, autosave runs every `autosave_ticks` world ticks (60 on the
shipped map), and two lifecycle actions persist too. Saves are
`platform_sessions` rows in PostgreSQL; there is no file on disk:

| action | writes a save? |
|---|---|
| `saveSession` | yes, obviously |
| autosave | **yes** — every `autosave_ticks` while the clock runs; also on pause and close |
| `evictSession` | **yes** — it closes (and saves) the session, then unloads it; the next read rehydrates the row |
| server SIGINT/SIGTERM | **yes** — `Manager.Close` → `SaveAll` before exit |
| `deleteSession` | no; it deletes the row |
| ordinary ticking | not on every tick: the autosave interval decides |

Verified: created a session, ticked it past the autosave interval without calling
`saveSession`, called `evictSession`, and a reload came back at the same tick.
So "evict to throw away my scratch game" does not work — use `deleteSession` for
that. A crash still loses everything since the last autosave or explicit save.

## Query

```graphql
query {
  delivery {
    health { status }

    # Published cities plus your own drafts; another player's draft is never listed.
    cities { id name width height status ownedByMe builtin ownerless }

    # Static city with every district revealed; omit id for the default city.
    city(id: "city") { id name width height status ownedByMe builtin ownerless rows hiddenTiles kitchens { id name x y } }

    # Exact authored city JSON (decoded/defaulted); null for missing or another player's draft.
    cityConfig(id: "city")

    # Saves plus live sessions. sort: CREATED_AT|TICK|MONEY; limit <= 500; cursor pages exactly;
    # mine keeps the viewer's saves (UNAUTHENTICATED when signed out).
    sessions(sort: CREATED_AT, limit: 50) {
      id createdAt displayName tick speed money reputation deliveries tier carCount mode runOver
      loaded ownerDisplayName ownerHandle mine cursor
    }

    # Ranked runs of one city and mode (see "Leaderboard").
    leaderboard(cityId: "city", mode: STANDARD, finishedOnly: true, limit: 20) {
      rank sessionId displayName accountName seed tier score endReason endTick createdAt
    }

    # Whether this caller may change the session (reads stay public).
    canPlaySession(id: "demo", ownerToken: "…")

    # One analytics series per field, read from the indexed delivery history projection.
    # Metrics: MONEY, BOXES_DELIVERED, REPUTATION, DELIVERIES, LATE_DELIVERIES,
    # EXPIRED_ORDERS, ORDERS_SPOILED, ORDERS_CREATED, DELIVERY_INCOME, ORDER_FINES,
    # OPERATIONS_SPEND (with the breakdown WAGE_SPEND, MAINTENANCE_SPEND, RENT_SPEND),
    # CHARGING_SPEND, TOW_SPEND, plus the per-tick levels ORDERS_OPEN,
    # ORDERS_UNASSIGNED, ORDERS_CARRYING and STREAK. Up to 20 sessions; maxPoints
    # downsamples each series.
    money: metricHistory(metric: MONEY, ids: ["demo"], fromTick: 0, toTick: 5000, maxPoints: 500) {
      sessionId cityId points { tick value }
    }
    boxes: metricHistory(metric: BOXES_DELIVERED, ids: ["demo"], maxPoints: 500) {
      sessionId cityId points { tick value }
    }
    reputation: metricHistory(metric: REPUTATION, ids: ["demo"], maxPoints: 500) {
      sessionId cityId points { tick value }
    }

    # Per-tick fleet census: one series for the whole fleet (carClass "") and one
    # per car class that existed. Levels, not totals; a class a session never
    # owned has no series, and no points at ticks it did not own.
    fleet: fleetHistory(ids: ["demo"], maxPoints: 500) {
      sessionId cityId carClass points { tick value }
    }

    # Wall-clock seconds since each session's first recorded tick, sampled at the
    # recorded ticks. Same ids/fromTick/toTick/maxPoints contract as metricHistory;
    # values are seconds, rounded by the bucket (a bucket is plotted at its first
    # tick and carries the elapsed time of its last frame).
    timings: tickDurations(ids: ["demo"], maxPoints: 500) {
      sessionId cityId points { tick value }
    }

    # Per-tick world frames recorded for one session (the replayable tick log).
    # Ordered by tick ascending; fromTick/toTick are inclusive and afterTick is an
    # exclusive keyset cursor. limit defaults to 100 and is capped at 500.
    # A missing or hidden session is NOT_FOUND; a disabled log returns [].
    tickSnapshots(sessionId: "demo", fromTick: 100, toTick: 400, limit: 50) {
      sessionId tick recordedAt durationSeconds money moneyEarned reputation
      deliveries lateDeliveries expiredOrders ordersSpoiled ordersSpawned onTimeStreak tows operationsPaid towFees
      deliveriesByItem { item count }
      cars { id name className x y battery cargo chargeDue queuedMove lastReject stepsTaken stops { x y } autoRun }
      orders { id kind item quantity kitchenId customerId assignedCar state createdTick readyTick spoilTick batchId deadlineTick deliveredTick reward penalty paid late }
      batches { id members delivered onTime bonus }
      modifiers { id title description stacks }
      forecast { id kind } activeDisruptions { id kind }
      city { name width height rows }
    }

    # One session's full state. Loads from PostgreSQL when not in memory.
    session(id: "demo") {
      id createdAt displayName seed startingMoney tick speed paused tickMs durationSeconds eventCapacity
      mode runOver endReason endTick score finalScore
      creditLimit interestDueEstimate bankruptcyRisk licenses
      licenseOffers { license price perDay owned requires }
      city {
        id name width height status rows hiddenTiles
        kitchens { id name x y queueLength slots } customers { id name x y }
        depots { id name x y chargeSlots } chargers { id name x y }
        charging { depotRate chargerRate chargerPricePerTick }
      }
      customers { id name x y satisfaction churned churnedUntil }
      cars {
        id name className x y battery maxBattery batteryPct capacity load freeBoxes state cargo
        queuedMove queuedMoves lastReject chargeDue stops { x y } autoRun purchasePrice resaleValue
      }
      # openOrders = PENDING|ASSIGNED|PICKED_UP. orders() filters the history, newest first.
      openOrders {
        id kind item itemName quantity kitchen { id name x y } customer { id name x y } district payMultiplier
        state reward ticksLeft paid late assignedCar createdTick readyTick spoilTick batchId deadlineTick declinedTick
      }
      orders(state: [DONE], sinceTick: 0, limit: 50) { id state }
      batches { id members delivered onTime bonus }
      modifiers { id title description stacks }
      ledger {
        money moneyEarned reputation deliveries lateDeliveries expiredOrders declinedOrders ordersSpoiled
        ordersSpawned onTimeStreak tows deliveriesByItem { item count } operationsPaid towFees ticksPerMonth
        cashEntries { seq tick kind category amount balance carId carName orderId memo }
        months { index startTick endTick income expenses net categories { category income expenses } }
        cars { carId carName income expenses net rows }
      }
      districts { name rate outcomes payMultiplier customers }
      calendar { day timeOfDay multiplier isPeak nextPeakTick curve }
      economy {
        dailyCostEstimate monthlyCostEstimate wagePerDay maintenancePerDay rentPerMonth automationPerDay
        daysPerMonth runwayMonths nextBillingTick carCosts { carId name wagePerDay maintenancePerDay odometer saleValue }
      }
      # cars[] carries stepCost per car; carClasses is the catalogue for buying.
      carClasses { className price capacity maxBattery stepCost unlocked affordable }
      tier
      pressure
      tiers { id index title description applied appliedTick eligible unmet unlocks }
      infrastructure { enabled allowedKinds }
      builds { kind x y tick id capacity rate pricePerTick }
      forecast { id kind announceTick startTick endTick district kitchenID kitchen { id name x y } tiles { x y } }
      activeDisruptions { id kind announceTick startTick endTick district kitchenID kitchen { id name x y } tiles { x y } }
      contractOffers { id kind offerUntilTick }
      activeContracts { id kind endTick }
      contractHistory { id kind settled succeeded }
      events(limit: 40) { tick type message carId x y }
    }
  }
}
```

Street works are disruptions of kind `closure`: read them from `activeDisruptions`
(and from `forecast` before they start). A closed tile renders `X` in
`city.rows` and rejects entry with `CLOSED`, but a car already standing on it may
drive off.

### Tiers, licences and pressure

Progression is a ladder of tiers (`Delivery_TierView`). Tier 0 is applied at
creation; every later tier reveals districts, kitchens or customers and unlocks
named mechanics, listed in `tiers[].unlocks`: `economy`, `credit`,
`charging_purchase`, `decline`, `satisfaction`, `district_rep`, `route_planner`,
`express`, `kitchen_prep`, `bulk`, `vehicle_access`, `calendar`, `contracts`,
`infrastructure`, `transfer`, `disruptions`, `cold_chain`, `scheduled`,
`batch`, `vip` and `procedural`. A locked mechanic is inert: its
mutations fail with `CONFLICT` (see Errors) and its snapshot views are null, empty
or neutral. The four shipped maps (`city`, `saopaulo`, `saopaulo2`, `sandbox`) unlock every
mechanic across tiers 0-10 and then continue with procedural tiers; the
tier-by-tier table for `city.json` is in `games/delivery/README.md`, and
`tiers[].unlocks` in a snapshot is authoritative for any city.

Tiers are not purchased: each one applies itself for free the first tick its
requirements are met. The only purchasable licence is automation:

| purchase | mutation | price | effect |
|---|---|---|---|
| automation licence | `deliveryBuyLicense(license: ROUTE_PLANNER | AUTOPILOT)` | `licenseOffers[].price`, cash kind `LICENSE` | one-off price plus a daily `AUTOMATION` fee (`licenseOffers[].perDay`); needs its mechanic unlocked first |

```graphql
query Ladder {
  delivery {
    session(id: "demo") {
      tier pressure creditLimit licenses
      licenseOffers { license price perDay owned requires }
      tiers { id index title description applied appliedTick eligible unmet unlocks }
      ledger { money }
    }
  }
}
```

`tier` is the index of the last applied tier and `tiers` is the ladder: id,
index, title/description, `applied`/`appliedTick`, and for the next tier
`eligible` and `unmet` (plain-words requirements still outstanding). `eligible`
is a preview: that tier applies on the next tick. There is no buy mutation.
With optional `procedural` settings, the ladder includes the next generated tier
after the authored ladder ends. It applies the same way, once its `min_tick`
relative to the previous tier is reached: each procedural tier adds deterministic
connected districts at the map edge, may extend `city.width`/`height`, and leaves
existing coordinates fixed.

`pressure` is `tier + alpha_per_month x ticks spent in the current tier /
ticks_per_month`, and it drives the demand, cooldown, deadline, reward,
costs and infrastructure prices; `disruption_rate` is the expected count per
disruption window. Order kinds have pressure-driven weights and size curves.
Ordinary spawns fill toward the target up to `pressure.max_spawns_per_tick`,
from distinct eligible customers; forced-first and anti-dead-air rules remain.

A tier is `eligible` when it is the next one and its `requires` (`min_tick`,
`min_deliveries`, `min_reputation` in the city config) are met; `unmet` lists what
is missing in words. Progression costs nothing: `stepTiers` applies the next
eligible tier on that tick, emitting `tier_applied`, and loops so tiers whose
requirements are already satisfied by the previous one apply in the same tick.
Nothing reads the balance, so a broke player still advances.

### Boxes, order kinds and charging bills

`capacity`, `load` and `freeBoxes` are measured in **boxes**, not orders. A
customer can ask for forty pizzas; whether that fits is a property of the
vehicle. `assignOrder` counts both the boxes the car carries and the boxes
promised to its other `ASSIGNED` orders, so several orders fit on one car only
while their total does; the error names the carried, assigned and capacity
figures. `quantity` on an order is that box count.

`kind` is `STANDARD`, `BULK`, `EXPRESS`, `COLD`, `SCHEDULED`, `BATCH` or `VIP`,
independent of `item` and `quantity`. Optional city `order_kinds` settings control
each kind's `weight` curve, `min_size`/`max_size`, optional `size_by_p` upper
bound, `deadline_mult` and `pay_mult`. Only kinds whose mechanic is unlocked and
whose district-rate/customer-satisfaction thresholds are met may spawn.
Standard and bulk use the normal pickup/dropoff lifecycle; other kinds' rules
are enabled by their corresponding mechanics. Older saved orders load as
`STANDARD`. City schema migrations translate the retired quantity-band settings
into standard/bulk kind settings before strict decoding; do not author quantity
bands or `pressure.bands_full_p` in new documents.

`chargeDue` is the unpaid balance of a charging session in progress, in
dollars. It is zero when the car is not on a paid charger and after the session
settles; the fleet panel uses it to show the running bill before the single
`CHARGING` statement row lands.

### Infrastructure builds

`deliveryBuild(id: ID!, kind: Delivery_BuildKind!, x: Int!, y: Int!,
ownerToken: String): Delivery_Snapshot!` buys one permanent change without
advancing time. Kinds are enum values, not strings or alternate action names:

| Kind | Placement |
|---|---|
| `CHARGER` | Revealed, empty road or ground; the number of chargers is not capped. |
| `ROAD` | Ground or building; demolition has a distinct price. |
| `BRIDGE` | Water, with passable opposite neighbors; creates road. |
| `DEPOT` | Empty road; creates a depot that incurs operating-cost rent. |
| `CHARGING_HUB` | Existing finite-slot depot; adds two slots and counts toward its per-depot level limit. |

All builds require reachability from the main depot after placement.
Non-hub builds reject conflicting entities and cars; reserved future entity
sites, active closures and announced closure tiles are also unavailable.
Network building requires the `infrastructure` config permission and mechanic
unlock; chargers may instead use the independent `charging_purchase` unlock.

Snapshot `infrastructure` (`Delivery_InfrastructureView`) is non-null and exposes
`enabled`, `prices { charger roadGround roadDemolish bridge depot chargingHub }`
(`Delivery_InfrastructurePrices`), `limits { hubLevels }`
(`Delivery_InfrastructureLimits`) and `allowedKinds` (a list of
`Delivery_BuildKind`). Prices here are **already scaled** for current pressure.
The quote query below is authoritative for the selected tile, including
ground-versus-demolition road cost.

City authoring keeps base prices in `infrastructure.prices` (`charger`,
`road_ground`, `road_demolish`, `bridge`, `depot`, `charging_hub`), and the hub cap in
`infrastructure.limits` (`hub_levels`). Each price is rounded upward
after applying `cost_multiplier(P)`. Zero price is free; a zero hub limit
disables hubs. `city.charging` exposes only energy-service rates and
usage cost (`depotRate`, `chargerRate`, `chargerPricePerTick`).

The engine's read-only `BuildPreview` shares command validation, including
affordability, and returns `price`, `valid` and `reason` (empty on success).
A quote is not a reservation: a later tick, purchase, build or tier can change
the price or placement result. Successful decisions appear in snapshot `builds`
and are saved/replayed after tiers without billing twice.

`buildQuote` returns a `Delivery_BuildQuote`. Each entry of `builds`
(`Delivery_Build`) records one purchase: `kind`, `x`, `y` and `tick`, plus
`id`, `capacity`, `rate` and `pricePerTick`, which carry the exact entity
overrides of a placed charger so older saves and replays rebuild the same
tile. Builds without an override report 0 for `capacity` and `rate` and null
for `pricePerTick`.

```graphql
query BuildPreview($id: ID!, $kind: Delivery_BuildKind!, $x: Int!, $y: Int!) {
  delivery {
    buildQuote(id: $id, kind: $kind, x: $x, y: $y) { price valid reason }
    session(id: $id) {
      infrastructure {
        enabled
        prices { charger roadGround roadDemolish bridge depot chargingHub }
        limits { hubLevels }
        allowedKinds
      }
      builds { kind x y tick }
    }
  }
}
```

```graphql
mutation Build($id: ID!, $kind: Delivery_BuildKind!, $x: Int!, $y: Int!, $token: String) {
  deliveryBuild(id: $id, kind: $kind, x: $x, y: $y, ownerToken: $token) {
    tick
    builds { kind x y tick }
    ledger { money }
  }
}
```

### Forecast disruptions

```graphql
query Disruptions {
  delivery {
    session(id: "demo") {
      tick
      forecast { id kind announceTick startTick endTick district kitchenID kitchen { id name x y } tiles { x y } }
      activeDisruptions { id kind announceTick startTick endTick district kitchenID kitchen { id name x y } tiles { x y } }
    }
  }
}
```

Both lists hold `Delivery_Disruption` objects; `tiles` are `Delivery_Position`
points.

Both windows are half-open: forecasts satisfy
`announceTick <= tick < startTick`; active effects satisfy
`startTick <= tick < endTick`. An announcement has no gameplay effect until its
start. At `endTick` the effect is already absent. Kinds are lowercase strings:
`closure`, `storm`, `outage`, `festival`, `strike`.

Closures block entry, not exit. Storms add ground-step battery cost and multiply
affected movement drain. Outages stop charging at affected depots and chargers.
Festivals increase district demand/frequency and eligible express weight.
Strikes stop their kitchen's preparation, pickups and new order routing without
extending deadlines. `tiles`, `district` and `kitchenID` describe the scope, and
`kitchen` names the struck site as an object (null for kinds that target no
kitchen) so a UI can label it and draw it without a city lookup;
street works are the `closure` kind, drawn as `X` on `city.rows`.
The schedule is reconstructed from seed and historical window-opening pressure;
new builds or tiers do not reroll announced targets.

### Monthly contracts

```graphql
query ContractMarket {
  delivery {
    session(id: "demo") {
      contractOffers {
        id kind month startTick endTick offerUntilTick district kitchenID kitchen { id name }
        target minOnTimeRate bonus penalty penaltyEach
      }
      activeContracts {
        id kind acceptedTick endTick delivered onTime outcomes failures
      }
      contractHistory {
        id kind settled succeeded settledTick delivered onTime outcomes failures
      }
    }
  }
}
mutation AcceptContract {
  deliveryAcceptContract(id: "demo", offerID: "OFFER_ID", ownerToken: "…") {
    activeContracts { id kind acceptedTick endTick }
  }
}
```

Accept only an id returned in `contractOffers` (`Delivery_ContractOffer`; the accepted commitment is a `Delivery_Contract`), passed as `offerID`, and strictly before `offerUntilTick` (exclusive).
The city sets the acceptance-window length and maximum active count.
`district_volume` requires both delivered volume and minimum on-time rate;
`kitchen_exclusive` adds 20% pay, blocks declines and penalizes each expiry;
`zero_expiry` requires no expiry for `target` ticks after acceptance.
Terms use month-opening pressure and are saved with the commitment.

`endTick` is also exclusive: outcomes count from `acceptedTick` through
`endTick - 1`. An outcome at the next monthly boundary belongs to the new month,
not the old monthly commitment. An accepted zero-expiry offer ends at
`acceptedTick + target`; use the returned accepted `endTick`, not the offer's
month-end timestamp. Settlement follows outcomes and operating bills and runs
before the bankruptcy check. A settled bonus or penalty, and each exclusivity
penalty, is a cash row of kind `CONTRACT_BONUS` (category `REWARDS`) or
`CONTRACT_PENALTY` (category `ORDER_FINES`), both listed in `Delivery_CashKind`. Settled counters remain
readable in `contractHistory`. A locked `contracts` mechanic fails acceptance
with `CONFLICT`.

### Reading order state

`assignedCar` is **not** cleared when a job finishes: a delivered order keeps the
id of the car that delivered it. Use `state` to decide what is in flight —
`PENDING` `ASSIGNED` `PICKED_UP` are live, `DONE` `EXPIRED` `DECLINED` `SPOILED` are settled — and read
`assignedCar` as history. `paid` and `late` only become meaningful once `state`
is `DONE`.

`ticksLeft` is signed. An order that is past its deadline but has not been swept
by the tick loop yet reports a negative value instead of clamping to zero, so
"due this tick" and "already missed" stay distinguishable.

`openOrders` is the actionable list: every `PENDING`/`ASSIGNED`/`PICKED_UP` job,
newest created first. `orders` takes filters and defaults to the **full**
history, which is what a replay or audit wants:

```graphql
session(id: "demo") {
  openOrders { id state ticksLeft }
  orders(state: [DONE, EXPIRED], carId: "car_1", sinceTick: 4000, includeFinished: false, limit: 50) { id state paid late }
}
```

`limit` defaults to 2000 and is capped there; `sinceTick` compares against
`createdTick`; `carId` matches `assignedCar` (a delivered order keeps its car).
Finished history is roughly 96% of a long save and never shrinks, so selecting
it per frame is the difference between a small and a multi-megabyte payload.

Both endpoints are objects, not an id plus a name: `kitchen { id name x y }` and
`customer { id name x y district satisfaction churned }`. One site object is
shared by every order on it, so reading either costs no per-row duplication and
an order is self-contained — route between `kitchen.x`/`kitchen.y` and
`customer.x`/`customer.y` without joining against `city.kitchens` or
`city.customers` (the latter only lists sites waiting right now). Both fields are
non-null; a site that has left the map still answers with its id. `district` is
null on non-customer points such as kitchens and depots, because a place belongs
to no district and "core" would be a lie.

`car` is the assigned vehicle as an object (null while unassigned, and null once
a finished order's car has left the fleet — `assignedCar` keeps the id as
history). `cars[].cargoOrders` is the inverse: the snapshot's own order rows for
what a car holds, so a client never re-joins `cargo` ids against `openOrders`. A
`carView` window carries `nearbyOrders` instead and answers `[]` for
`cargoOrders`. (Recorded replay frames keep the flat `TickOrder.kitchenId` /
`customerId`, because a frame is a positional record rather than a live view.)

### Vehicle modifications

Once the `vehicle_mods` mechanic is unlocked, a vehicle can be fitted with
modifications at a depot. **Every modification trades one stat for another**;
that trade is the decision, and the catalogue shows both sides in `effects`.

```graphql
query {
  delivery {
    session(id: "demo") {
      vehicleModOffers { mod name price removalPrice classes excludes effects }
      cars { id className capacity maxBattery stepCost mods resaleValue }
    }
  }
}
```

`deliveryFitMod(id, carId, mod, ownerToken)` buys one and
`deliveryRemoveMod(id, carId, mod, ownerToken)` takes it off. Both refuse unless
the car is parked at a depot with an empty hold. Removal charges `removalPrice`
and never refunds the purchase, so a fitted mod is a sunk cost. Mutually
exclusive mods (either side listing the other in `excludes`) cannot be fitted
together.

Fitting lowers the car's `resaleValue` by the mod's resale penalty, which is what
stops a player fitting a mod for one job and selling at no cost.

**Quote before spending.** `modQuote` returns the price, the stat line after
fitting, the resale value then, and, when the fit would be refused, the exact
reason `deliveryFitMod` would give:

```graphql
query ($id: ID!, $carId: ID!, $mod: String!) {
  delivery { modQuote(id: $id, carId: $carId, mod: $mod) {
    mod price valid reason effects resaleAfter capacity maxBattery stepCost
  } }
}
```

`valid: false` carries the refusal in `reason`; unknown ids are `NOT_FOUND`.
Never re-implement a fit rule client-side: show the quote the server returned,
because a price or a refusal the client invented is wrong the moment a city
rebalances. Cash kinds gained `VEHICLE_MOD`, reported under the `BUILDS`
category.

Mods are saved as ids on the car and re-derived from the city config on load, so
a rebalance applies to a running save exactly as it does to a new one.

### Risk levers

With the `risk` mechanic unlocked, the snapshot publishes the lever catalogue and
its live state:

```graphql
query {
  delivery {
    session(id: "demo") {
      risk {
        insurance { premiumPerMonth coversTows coversSpoil }
        guarantee { bonusPct fineMultiplierPct satisfactionPenaltyPct }
        surge { payBonusPct cooldownPct satisfactionDriftPct }
        overtime { wageMultiplierPct }
        insured insurancePremium surgedDistricts
      }
    }
  }
}
```

Each block is null when the city does not sell that lever. **Every lever has a
cost beside its benefit**, and the loader rejects a city where one is missing:

- `deliverySetInsurance(id, enabled, ownerToken)` enrols or cancels the policy.
  The premium bills monthly; a covered tow fee or fine is charged and then paid
  back as `INSURANCE_COVERED`, so the statement shows both rows.
- `deliverySetOrderGuarantee(id, orderId, enabled, ownerToken)` promises an order
  before pickup. On time it pays `bonusPct` extra; an expiry charges the bigger
  fine and relationship loss. `OrderView.guaranteed` reports the promise.
- `deliverySetSurge(id, district, enabled, ownerToken)` surges a district:
  `payBonusPct` on its orders, at a longer customer cooldown (fewer orders) and a
  monthly relationship cost.
- `deliveryActivateOvertime(id, carId, ownerToken)` puts a **depot-parked** car
  on overtime during a **peak** at `wageMultiplierPct` of its wage.
  `CarView.overtime` reports it; it lapses when the day turns. Outside a peak the
  call is `INVALID_ARGUMENT`, not a silent no-op.

Cash kinds are `INSURANCE`, `INSURANCE_COVERED`, `GUARANTEE_BONUS` and
`SURGE_BONUS`.

### The business market

With a `market` block, a kitchen's price moves: each sector (a kitchen's first
menu item) has a valuation multiple that swings on a seeded wave, so the same
kitchen is dear in one month and cheap in another.

```graphql
query {
  delivery {
    session(id: "demo") {
      marketListings { kitchenId sector ask offerUntilTick }
      marketHistory { sector firstMonth months }
      businesses { kitchenId ask bid sector listed offerUntilTick unrealisedGain }
    }
  }
}
```

- `businesses[].ask` is this month's buy price and `.bid` the sell price, which is
  the ask **less the spread** — so a round trip in one month always loses money.
- `marketListings` is what is actually for sale, soonest to lapse first.
  `offerUntilTick` is **exclusive**: the offer cannot be accepted at that tick.
  Only a listed kitchen can be bought (`deliveryBuyBusiness` returns `CONFLICT`
  otherwise); an owned kitchen is never listed.
- `marketHistory` publishes each sector's recent multiples and nothing more. The
  formula is deliberately not exposed: read the history to place the cycle, and
  use `businesses[].sector` to know which wave a kitchen rides.

Everything is derived from `(seed, month, sector)`, so it is identical after a
reload and reading it never changes the world.

### Business ownership

With a `business` block in the city, the player can own a kitchen and run its
menu. `snapshot.businesses` lists every revealed kitchen with its valuation:

```graphql
query {
  delivery {
    session(id: "demo") {
      businesses { kitchenId owned ask bid trailingProfit monthProfit priceMultiplierPct extraSlots costBasis unrealisedGain }
    }
  }
}
```

- `deliveryBuyBusiness(id, kitchenId, ownerToken)` buys at `ask`. From then on the
  kitchen's monthly result posts as `BUSINESS_INCOME` or `BUSINESS_LOSS`, with the
  other recurring bills, so a losing kitchen can take the balance down.
- `deliverySellBusiness` sells at `bid`; `unrealisedGain` is `bid - costBasis`
  while owned, and the realised gain is reported in the cash row's memo.
- `deliverySetMenuPrice(id, kitchenId, pricePct, ownerToken)` sets the menu price
  as a percentage of the city base inside the city's band (80–150% shipped).
  **It has two sides:** above base the kitchen earns more per box and loses
  orders to cheaper rivals (a routing penalty in tiles); below base the reverse.
  An out-of-band value is `INVALID_ARGUMENT`.
- `deliveryBuyKitchenSlots` buys one extra preparation slot: `slot_upgrade_price`
  once, and `slot_upgrade_opex` every month.

Holdings count in the score at `bid`, exactly as the fleet counts at resale, and
bankruptcy sells them before the run ends so the frozen score is what they could
be turned into.

### Kitchen economics

With the `business` mechanic unlocked, every revealed kitchen carries a trading
history. **Revenue is booked when food leaves the kitchen** (at pickup), so a
picked-up order is a sale even if it later spoils; an order that never left
(expired or declined first) books its food as waste. That is what makes the
player's service quality show up in a kitchen's numbers.

```graphql
query {
  delivery {
    session(id: "demo") {
      kitchens { kitchenId trailingProfit months { index revenue foodCost waste opex orders profit } }
    }
    kitchenEconomics(id: "demo", kitchenId: "k_pizza") { kitchenId trailingProfit }
  }
}
```

`snapshot.kitchens` is every revealed kitchen, ordered by id; `kitchenEconomics`
answers for one, and is null for an unknown kitchen, a hidden one, or a locked
mechanic. Everything is derived from the session's orders on read, so it survives
a reload without being saved and an older save backfills automatically.

`trailingProfit` is the mean monthly profit over the city's `window_months`, the
figure a valuation is based on in phase 6, and it can be negative: a kitchen that
cannot cover its running cost is a bad business. These figures do not touch the
player's own cash in this phase; owning the kitchen does, in phase 5.

### Fleet financing

With the `fleet_financing` mechanic unlocked, a city may price leasing a vehicle
and hiring a gig driver. Each changes the *shape* of a car's cost, and the choice
is the player's:

- **Buy vs lease.** `deliveryLeaseCar(id, className, depotId, ownerToken)`
  charges a deposit now and a payment every accounting month for a fixed term,
  with nothing to sell. `snapshot.leaseOffers` prices every class
  (`className deposit monthly termMonths exitFee unlocked affordable`). A leased
  car reports `cars[].lease` and `resaleValue: 0`, and `deliverySellCar` refuses
  it: hand it back with `deliveryEndLease(id, carId, ownerToken)`, which charges
  the exit fee before the term ends and nothing after it. No deposit is refunded.
- **Salary vs share.** `deliverySetGigDriver(id, carId, enabled, ownerToken)`
  puts a car on a gig driver: no wage, `paySharePct` of each completed delivery,
  and a `noShowChancePct` chance per accounting day that the driver does not turn
  up. `snapshot.gigTerms` publishes the contract. When the driver is absent,
  `cars[].gigNoShow` is true and a queued step is refused with
  `lastReject: NO_DRIVER`; the refusal is spent like any other, and the car moves
  again the next day.

The gig share is its own `GIG_SHARE` cash row, so per-car costs show it. Lease
kinds are `LEASE_DEPOSIT` (capital, under BUILDS), `LEASE` (monthly, an operating
cost) and `LEASE_EXIT`. Both choices are saved with the car, so a reload resumes
the same commitment at the same terms.

### Depot transfer (hub and spoke)

`deliveryTransferOrder(id, orderId, toCarId, ownerToken)` hands one `PICKED_UP`
order from its assigned car to a different car standing on the same depot tile.
It changes both cargo lists and `assignedCar`, preserving picked-up state,
quantity, delivery deadline, pickup tick and spoil tick. Receiver space accounts
for both carried boxes and reservations for uncollected assignments. Cold cargo
cannot share a hold, and already-spoiled cargo cannot be handed off.

The `transfer` mechanic requires an explicit applied-tier unlock; cities without
tiers leave it disabled. Locked or incompatible transfers return `CONFLICT`,
missing cars/orders return `NOT_FOUND`, invalid ownership returns `FORBIDDEN`,
and finished runs return `GAME_OVER`. A successful handoff emits
`order_transferred` at the receiver, naming both cars, the order and depot.
It does not advance time, charge cash/battery or alter movement queues.

For a hub-and-spoke route, collect small jobs in a truck, drive to a satellite
depot shared with last-mile scooters, hand off each whole order that fits, and
drive each scooter to its customer. Pause and replan routes before resuming:

```graphql
mutation TransferAtHub($id: ID!, $order: ID!, $scooter: ID!, $token: String) {
  deliveryTransferOrder(id: $id, orderId: $order, toCarId: $scooter, ownerToken: $token) {
    tick
    cars { id cargo load freeBoxes }
    orders(state: [PICKED_UP]) { id assignedCar deadlineTick spoilTick }
    events { tick type message carId }
  }
}
```

### Declining an order

`deliveryDeclineOrder(id, orderId, ownerToken)` accepts only `PENDING` and
`ASSIGNED` jobs. It releases an assigned car's capacity reservation, records
terminal `DECLINED` state and `declinedTick`, increments `ledger.declinedOrders`,
and emits an `order_declined` event. No cash fine applies, but the outcome updates
the district and global service windows.
`declinedTick` is 0 for orders that have not been declined. Declined jobs leave
`openOrders` and are excluded by `orders(includeFinished: false)`.
The customer's normal cooldown starts on decline; any `assignedCar` remains as
history. Decline does not reset the on-time streak, but does count in the score's
terminal-outcome denominator, lowering its on-time rate.

The `decline` mechanic must be unlocked (tier 2 on all shipped maps); refusal
while locked returns `CONFLICT` (`decline is not unlocked yet`). Picked-up and
terminal orders return a conflict, ended runs return `GAME_OVER`, and
missing/invalid owner credentials return `FORBIDDEN`.

```graphql
mutation {
  deliveryDeclineOrder(id: "demo", orderId: "o_1", ownerToken: "OWNER_TOKEN") {
    orders(state: [DECLINED], limit: 50) { id state declinedTick }
    ledger { declinedOrders money reputation }
  }
}
```

### Customer satisfaction and win-back

`Snapshot.customers` contains every revealed customer, including idle and churned
ones; `Snapshot.city.customers` remains the active-order map-marker list.
`PointView.satisfaction` is nullable (non-customers, static city reads, disabled
or locked satisfaction); `churned` is always a boolean, and `churnedUntil` is the
automatic-return tick only while churned.

The optional root city settings block is `satisfaction`, not `customers`
(the latter is already the authored locations array). Tiered cities also require
the `satisfaction` unlock; the shipped maps carry the block and unlock it at tier 2.
An explicit example settings block is:

```json
"satisfaction": {
  "start": 60, "on_time": 4, "late": -6, "expired": -15, "declined": -5,
  "spoiled": -15, "drift_every_ticks": 120,
  "frequency_at_zero": 1.6, "frequency_at_100": 0.7, "tip_max": 0.25,
  "churn_below": 15, "churn_ticks": 1200,
  "return_satisfaction": 40, "win_back_price": 150
}
```

Scores clamp to [0,100]. Active scores drift one point toward `start` at each
`drift_every_ticks` boundary. The cooldown multiplier linearly interpolates
`(0,frequency_at_zero)`, `(start,1)`, `(100,frequency_at_100)`.
On-time tip = `round(reward × tip_max × max(0,(S−start)/(100−start)))`,
using **pre-outcome S**, not the score after the on-time gain. The outcome then
changes S and the next frequency/churn decision. Late deliveries never tip.
Tips use cash kind `TIP`, category `DELIVERY_INCOME`.

Below `churn_below`, no new orders spawn for that customer. Automatic return runs
after expiry processing once `churn_ticks` elapse, restoring
`return_satisfaction` (40 above). Reads do not mutate or advance returns.
`deliveryWinBackCustomer(id, customerId, ownerToken)` pays `win_back_price`
for immediate return at the same 40, recording `WIN_BACK` in category `OTHER`.
Missing/invalid credentials return `FORBIDDEN`; locked satisfaction, a customer
not currently churned, or insufficient funds return `CONFLICT`; an unknown
customer returns `NOT_FOUND`; ended runs return `GAME_OVER`.

```graphql
mutation {
  deliveryWinBackCustomer(id: "demo", customerId: "CUSTOMER_ID", ownerToken: "OWNER_TOKEN") {
    customers { id satisfaction churned churnedUntil }
    ledger { money cashEntries { kind category amount } }
  }
}
```

### `lastReject`, `queuedMove` and `queuedMoves` timing

`moveCar` only appends to the queue; it does not touch `lastReject`, and it
returns just that car (`CarView`). So immediately after `moveCar` you still see
the *previous* rejection, and only a world tick replaces it. `queuedMove` is the head — the step for the next tick —
while `queuedMoves` is the whole plan in execution order. Verified on the
shipped map:

```
car at (3,2), lastReject null
moveCar [WEST]        -> lastReject null, queuedMove "WEST", queuedMoves ["WEST"]
moveCar [SOUTH]       -> lastReject null, queuedMove "WEST", queuedMoves ["WEST","SOUTH"]
moveCar [EAST, NORTH] -> lastReject null, queuedMove "WEST", queuedMoves ["WEST","SOUTH","EAST","NORTH"]
world tick     -> lastReject "BLOCKED", queuedMove "SOUTH", queuedMoves ["SOUTH"]
world tick     -> (3,3), lastReject null, queuedMove null, queuedMoves []
```

A client that wants to explain *this* refusal must read the snapshot returned by
`waitUntil` (or a `session` query), not the car `moveCar` returned. `lastReject` is also sticky in a second
sense: it stays set until a later tick either rejects again with the same reason
or lets a step succeed, so it is "the most recent failure", not "the failure of
the last command". A rejected step is consumed: the next tick tries the next
queued step, so replan with `clearMoves` rather than assuming the head retries.

### Ledger counters

| field | counts |
|---|---|
| `money` | spendable balance (goes down when you buy) |
| `moneyEarned` | lifetime earnings, never decreases — the economy reports on this |
| `deliveries` | on-time deliveries only |
| `lateDeliveries` | delivered past the deadline, at reduced pay |
| `expiredOrders` | never delivered |
| `declinedOrders` | deliberately refused before pickup; no cash fine |
| `ordersSpoiled` | cold orders lost after their cargo timer elapsed |
| `ordersSpawned` | every order ever raised, including expired ones |
| `onTimeStreak` | consecutive on-time deliveries; late and expired both reset it |
| `deliveriesByItem` | per-item **order** counts, not boxes — a two-box order adds 1 |
| `operationsPaid` | lifetime wages, maintenance and rent paid; cumulative, **not** subtracted from `moneyEarned` |
| `towFees` | lifetime spend on tows; cumulative |
| `tows` | number of paid tows |
| `ticksPerMonth` | length of one accounting month, the city's `ticks_per_month` (600 on `city.json`) |
| `months` | monthly income/expense report, newest first; default window 3 months, filterable |
| `cars` | per-car income/expenses/net/rows for a window; world costs excluded |

`deliveries + lateDeliveries + expiredOrders + declinedOrders + ordersSpoiled` equals `ordersSpawned` minus the
orders still live, so a client that wants "jobs that failed" must not read
`deliveries` alone.

### District service and aggregate reputation

`ledger.reputation` is a display aggregate: `max_reputation × globalRate`.
It is not a fleet-wide pay multiplier. The former `ledger.payMultiplier` field
has been removed; request each order's `district` and current `payMultiplier`.
`paid` remains the actual settlement amount, not a quote at the current rate.

The optional root `reputation` config and the `district_rep` unlock enable
district-based pay. Each customer belongs to the first district whose rectangle
contains it, in sorted district-name order, else `"core"`. District rate is the
mean of its most recent `window` outcomes; an empty window uses `initial_rate`.
The global aggregate uses its own `global_window`. The `reputation` block's keys
are `window`, `global_window`, `initial_rate`, `pay_floor` and `scores`
(`on_time`, `late`, `declined`, `expired`, `spoiled`); `maps/city.json` shows the
values the shipped city uses.

Pay share is `pay_floor + (1 - pay_floor) × districtRate`. On-time base pay is
`round(reward × payMultiplier)`; late base pay also applies
`orders.late_pay_multiplier`. Customer tips, if enabled, are separate. Snapshot
district entries expose `name`, `rate`, retained `outcomes`, `payMultiplier` and
`customers` ids. New outcomes replace the oldest, making poor service recoverable.
Reputation statement reasons include `declined` and `spoiled` as well as
`delivery`, `late_delivery` and `expired`.

When district reputation is absent or locked, all pay shares are 1. Global
reputation still tracks a fixed 100-outcome window with scores 1/0.5/0.5/0/0.
On the shipped maps `district_rep` unlocks at tier 2, so earlier tiers pay the full quote.

```graphql
{ delivery { session(id: "demo") {
  ledger { reputation }
  districts { name rate outcomes payMultiplier customers }
  openOrders { id district reward payMultiplier paid }
  calendar { day timeOfDay multiplier isPeak nextPeakTick curve }
} } }
```

### Calendar and rush hours

`calendar` is nullable: absent settings or a locked `calendar` mechanic return
null. When enabled, `day` is zero-based, `timeOfDay` is the fraction of the day
in `[0,1)`, and `multiplier` linearly interpolates the authored `curve` of
`[fractionOfDay, multiplier]` points. Fractions increase from 0 to 1,
multipliers are positive, and `calendar.day_ticks` must divide `ticks_per_month`.
Demand targets multiply by this value and customer cooldowns divide by it.

`isPeak` means multiplier >= `peak_threshold` (default 2). `nextPeakTick` is
the next strictly future trough-to-peak entry; when already in a rush it skips
to the next one. Always-peak curves return the next day boundary; if no discrete
tick reaches the threshold the value is -1. The authored config key is
`calendar.demand_curve`; the shipped maps unlock `calendar` at tier 6
(`saopaulo2`: tier 4).

### Operating costs and preparation

`economy` is null when absent or locked. Its daily and monthly estimates quote
the current fleet and property at the current pressure; `runwayMonths` compares
cash with that monthly estimate, not future delivery income. `nextBillingTick`
reports the current economy billing boundary. `carCosts` exposes wages, mileage-adjusted
maintenance, odometer and the current sale quote per car; `cars.resaleValue`
uses the same mileage-adjusted quote.

The view also exposes the totals behind the estimates, so clients need not infer
them from rounded numbers: `wagePerDay`, `maintenancePerDay`, `rentPerMonth`,
`automationPerDay` (daily fees of owned, unlocked licences) and `daysPerMonth`
(billing days in one world month). `dailyCostEstimate` covers wages,
maintenance and automation; `monthlyCostEstimate` adds property rent and the
current estimated interest.

Wages bill daily, with a reduced share for cars parked at depots. Maintenance
bills only cars that moved that day and rises with mileage. Extra depots and
purchased chargers incur monthly rent. Statement kinds `WAGE`, `MAINTENANCE`,
`RENT`, `AUTOMATION` and `INTEREST` use category `OPERATIONS`; series metric
`OPERATIONS_SPEND` reports their combined positive spend.

Orders expose `readyTick`, the earliest pickup tick after FIFO preparation in
the kitchen's concurrent `slots`. A car arriving early waits and picks up when
ready without another move; assignment alone is not an arrival. Live kitchen
points expose `queueLength` (work not yet ready) and `slots`; these fields are
null for non-kitchens and static city queries, and read 0 until `kitchen_prep`
unlocks. Deadline estimates include the remaining preparation time. The shipped
maps unlock `kitchen_prep` at tier 4 (`saopaulo2`: tier 3); before that, orders
have no preparation wait.

### Credit, run end and score

Credit requires optional city `credit` settings and an unlocked `credit`
mechanic. `creditLimit = credit_base + credit_per_tier × tier`. Standard-mode
purchases may lower `ledger.money` to `-creditLimit`, but not below it. Costs
already owed are not waived because the balance is low. At each month boundary,
negative balances incur `ceil(-money × interest_rate)` interest, then bankruptcy
is checked after monthly settlement. A standard run ends if its balance is
strictly below `-creditLimit`; a balance equal to the limit survives.

`interestDueEstimate` quotes interest at the current balance, not a future
balance prediction. `bankruptcyRisk` warns when current money minus estimated
monthly costs would breach the limit. With credit absent or locked, the limit
and interest quote are zero, the warning is false, purchases need cash and there
is no credit-driven bankruptcy.

Choose `mode: RELAXED` in `deliveryCreateSession` for no interest or bankruptcy
and unrestricted purchases when credit is enabled. `mode` is fixed for the run
and distinguishes relaxed scores. `deliveryRetire` ends either mode voluntarily.
An ended run has `runOver: true`, `endReason: "bankrupt"` or `"retired"`, and
`endTick`; its clock freezes and further mutations return `GAME_OVER`, while
reads remain available.

After the run ends only reads and save management work. `deliverySetSpeed(speed: 0)`
is a harmless no-op, and `deliveryRenameSession`, `deliverySaveSession`,
`deliveryEvictSession` and `deliveryDeleteSession` still act on the save. Every
world-changing mutation fails with `game_over: the run is over; start a new
session` (`GAME_OVER`): moves, assignments, car and licence purchases,
builds, contracts, `deliverySetSpeed` with a running speed,
`deliveryWaitUntil`, and `deliveryRetire` itself. Bankruptcy ends a standard run
at a month boundary; `deliveryRetire` ends either mode on demand and freezes the
score at that tick.

Snapshot `seed: String!` is the seed label the run was created with, returned
verbatim so it can be passed back to `deliveryCreateSession(seed:)`; the engine
derives its world seed from that text (`engine.SeedFromLabel`), so any label
replays its own world. `startingMoney: Int!` is the cash at run creation, the
baseline of the score's cash term.

`score` is live until the run ends, then equals the saved `finalScore`.
`finalScore` is null while live. The formula is
`tier × 1000 + floor(max(0, money − startMoney + fleetSaleValue) / 100)
+ round(onTimeRate × 100) × 10`, where the rate uses all terminal outcomes and
is zero before any outcome. Fleet value uses current resale quotes.

```graphql
query {
  delivery {
    session(id: "demo") {
      mode seed startingMoney creditLimit interestDueEstimate bankruptcyRisk score finalScore
      runOver endReason endTick ledger { money }
    }
  }
}
```

### Leaderboard

`delivery { leaderboard(cityId, mode, seed, finishedOnly, limit) }` ranks saved
runs of one city and mode. It is a public read: no owner token, and a private
draft city answers `NOT_FOUND` to everyone but its owner. `cityId` must be a
valid city id (`INVALID_ARGUMENT` otherwise).

```graphql
query Standings {
  delivery {
    leaderboard(cityId: "city", mode: STANDARD, seed: "7", finishedOnly: true, limit: 20) {
      rank sessionId displayName accountName seed tier score endReason endTick createdAt
    }
  }
}
```

| argument | meaning |
|---|---|
| `cityId` | required city id |
| `mode` | `STANDARD` (default) or `RELAXED`; relaxed runs only compete with relaxed runs |
| `seed` | optional exact-seed filter: the seed label a row reports, so `seed: row.seed` re-reads that board. Any text is a valid label; omitted matches every seed |
| `finishedOnly` | default `true`: only retired or bankrupt runs; `false` also lists live runs at their current `score` |
| `limit` | default 20; below 1 is `INVALID_ARGUMENT`; capped at 100 |

Rows are ordered by `score` descending, then `createdAt` ascending, then
`sessionId`; `rank` is the 1-based position in that order, so ranks are unique
and tied scores are separated deterministically. A row's `seed` is the seed
label the run was created with, and the `seed` filter takes that same text, so a
row's seed can be passed straight back to re-read its board. `score` is the frozen `finalScore` for finished runs;
`endReason` is empty and `endTick` null while a run is live (a `0` `endTick` is a
real tick-0 end). `accountName` is set only for a public profile; guests and
private profiles are null, and no account id or owner token is ever returned.
The board reads the saved projection, so a live run can lag until its next save.

### Purchased route planning and auto-run

Automation is optional and remains locked until its mechanic is unlocked.
`deliveryBuyLicense(id, license, ownerToken)` buys one licence once, each priced
by the city's `automation` block. `snapshot.licenseOffers` quotes those terms up
front — `{ license price perDay owned requires }` — so the price of a purchase is
readable before the money is spent, rather than only from a cash entry afterwards.
`ROUTE_PLANNER` unlocks
`deliveryDriveTo`; `AUTOPILOT` unlocks
`deliverySetAutoRun` and assignment-enabled auto-run, and requires the route
planner licence: auto-run has to drive somewhere, so it cannot be bought first.
`deliveryCancelDrive` needs either. `licenses` exposes owned licences in sorted order.
`licenseOffers` is empty when the city prices no automation.
Licence purchases have cash kind `LICENSE` (category `BUILDS`); daily operating
fees have kind `AUTOMATION` (category `OPERATIONS`).

`deliveryDriveTo` replaces destinations with one target and plans immediately,
without advancing the clock. The planner respects current closures but plans as if
other cars were not there, and ignores forecast disruptions. A car refused a tile
because another car holds it keeps trying; after 3 consecutive refusals when the blocker has a lower car id, or 6
otherwise (so a head-on pair opens up instead of both detouring), it replans around that tile for as long as a route exists that its
battery covers, and otherwise keeps waiting rather than giving up. It caps its move queue at 64 and replans
after a rejection or when the queue empties. Unreachable goals are cleared and
emit `autopilot_stuck`. Inspect `cars { stops { x y } autoRun queuedMoves lastReject }`
rather than assuming planning guarantees delivery.

`deliverySetAutoRun(enabled: true)` (autopilot licence) drives assigned work: charging when needed,
then pickups and deliveries. It never assigns orders: which order goes to which
car is always the client's decision, and no engine policy can take it. In
practice a client rarely needs it, because assigning enables auto-run itself
(below).

`deliveryAssignOrder` enables auto-run implicitly when the autopilot licence is owned and the
car is not already in it, so assignment is the whole instruction. The enable is
skipped when the car is already auto-running, because `setAutoRun` cancels
automation first and would discard an in-flight plan. Without the licence a car
stays manual and the assignment is unchanged.

A car that finishes its last assigned order keeps `autoRun: true`. With
`automation.idle_return_depot` set it drives to the nearest depot and holds there;
otherwise it stops in place. Either way the next assignment starts moving at once
without another `setAutoRun` call, and nothing turns auto-run off except
`deliveryCancelDrive`, a manual move, `deliveryClearMoves`, a tow, or the planner
giving up (`autopilot_stuck`). `deliveryCancelDrive`
clears goals, queued movement and auto-run; manual `deliveryMoveCar` and
`deliveryClearMoves` also disable auto-run and clear goals. All four automation
mutations return a snapshot, require creator credentials, map locked/missing
licences to `CONFLICT` and reject ended runs with `GAME_OVER`.

```graphql
mutation {
  buy: deliveryBuyLicense(id: "demo", license: ROUTE_PLANNER, ownerToken: "OWNER_TOKEN") {
    licenses ledger { money }
  }
  buyAutopilot: deliveryBuyLicense(id: "demo", license: AUTOPILOT, ownerToken: "OWNER_TOKEN") {
    licenses
  }
  drive: deliveryDriveTo(id: "demo", carId: "car_1", x: 1, y: 1, ownerToken: "OWNER_TOKEN") {
    cars { id stops { x y } autoRun queuedMoves }
  }
  auto: deliverySetAutoRun(id: "demo", carId: "car_1", enabled: true, ownerToken: "OWNER_TOKEN") {
    cars { id autoRun stops { x y } }
  }
  cancel: deliveryCancelDrive(id: "demo", carId: "car_1", ownerToken: "OWNER_TOKEN") {
    cars { id autoRun stops { x y } queuedMoves }
  }
}
```

### Cash statement

`cashEntries` is the checking account behind `money`, newest first. Every
movement of money has one row:

| field | meaning |
|---|---|
| `seq` | stable id within the session; use it as the list key |
| `tick` | tick the movement landed |
| `kind` | `OPENING` `DELIVERY` `TIP` `BATCH_BONUS` `LATE_DELIVERY` `ORDER_FINE` `WAGE` `MAINTENANCE` `RENT` `AUTOMATION` `INTEREST` `CHARGING` `TOW` `CAR_PURCHASE` `CAR_SALE` `BUILD` `LICENSE` `WIN_BACK` `GRANT` |
| `category` | monthly bucket: `DELIVERY_INCOME` `REWARDS` `ORDER_FINES` `OPERATIONS` `CHARGING` `TOWS` `CAR_PURCHASES` `CAR_SALES` `BUILDS` `OTHER` `OPENING` |
| `amount` | signed dollars: positive in, negative out |
| `balance` | running balance **after** the movement |
| `carId` / `carName` | the vehicle the movement belongs to, when it belongs to one |
| `orderId` | the order behind a delivery or fine, when there is one |
| `memo` | short human-readable detail, e.g. `pizza to Rosa's` |

Car tags are set for deliveries (the delivering car), wages and maintenance (the car billed),
charging sessions (the car charged), tows (the towed car) and car purchases
(the car bought). Tier grants and opening balances are fleet-wide and leave
`carId` null. `carName` is a snapshot, so a statement row stays readable even if
the fleet changes.

`amount` is the signed cash movement actually recorded. With credit enabled,
owed costs and interest can make the balance negative, even beyond the purchase
limit; this is what makes month-end bankruptcy possible. Each `balance` is the
previous balance plus `amount`, including debt movements.

The engine keeps the full statement in the save. A snapshot carries the rows of
the newest three accounting months, capped at 200, and the live `deliverySession`
stream carries **the same window** — a subscriber never sees a narrower account
than a reader. Old rows stay in the save and are reachable through the filters:

```graphql
ledger {
  cashEntries(month: 2, fromTick: 600, toTick: 1199, category: TOWS, carId: "car_1", limit: 200) { seq tick amount balance memo }
  months(month: 2) { index income expenses net categories { category income expenses } }
  cars(month: 2) { carId carName income expenses net rows }
}
```

`month` is 1-based and overrides the tick window; `fromTick`/`toTick` are
inclusive and intersect `month`; `category` keeps one bucket; `carId` applies to
statement rows only; `limit` caps the newest rows (1000 max). A month that has
not started is an error (`bad_request: month 9 has not started (current month
8)`), not an empty page. `cars` aggregates the same window per car and leaves
out rows with no `carId` (rent, world costs), so its totals do not sum to the
month's `net`.

### Monthly report

`months` aggregates the statement by `ticksPerMonth` (600 ticks). Each month
has positive `income` and `expenses` magnitudes, `net`, and category totals:

```graphql
months {
  index startTick endTick
  income expenses net
  categories { category income expenses }
}
```

Months are newest first and a snapshot carries the newest three by default; the
`month`, `fromTick`/`toTick` and `category` arguments read further back or narrow
to one bucket (a category-filtered month recomputes its totals from that bucket).
Quiet months are
included with zero totals so month numbers do not skip. The first month starts
at tick 0, so month 1 is `startTick: 0, endTick: 599`. Opening capital is
excluded from monthly income; the statement row remains visible in
`cashEntries`. The engine derives the report from `cashEntries` and rebuilds it
on load, so old saves need no migration.

### The static `city` is fully revealed

`Query.city` is a preview for a client with no session: it calls `RevealAll`
before rendering, so `hiddenTiles` is always `0` there and `rows` never contains
`?`. Per-session fog lives on `session.city`, which is the one to poll.

It also draws **no cars and no closures**, because it renders with an empty car
list and an empty closed-set: the static query returns `hiddenTiles: 0` with no
`X` glyphs and no digit glyphs, while `session.city` for a running session keeps
its fog and draws its cars. So the static map is a terrain blueprint, not a
snapshot — do not use it to show the player their fleet or current street works.

It has **no customers either**: `customers` is empty and every house renders
`h`. Customers are live state (a site raises an order, appears as `H`, and
leaves when that order is delivered or expires), so there is nothing to show
without a session. Read authored dropoff addresses from `city.json` if you need
content, and from `session.city.customers` if you need who is waiting right now.

The resolver loads the selected city config on every call (a builtin file or a
`platform_maps` row) rather than reusing a live session's, so `Query.city` cannot cost a
running game its fog. A builtin city therefore reflects the release file as it is on disk
right now, even if a session was created from an older version of it; a custom city reflects
its current database row.

### Glyphs

`?` unexplored · `#` water · `B` building · `.` road · `L` bicycle lane (road that
only `lane_access` classes may enter once `vehicle_access` unlocks) · `,` ground (costs 2
steps to enter — slower to drive on, but does **not** charge) ·
`D` depot (charges 6/tick, paid per the map's `charging.depot_price_per_tick`,
cheaper per unit than a charger) · `C` charger (charges 2/tick, paid per the
map's `charging.charger_price_per_tick`) · `K` kitchen ·
`H` customer waiting · `h` house, nobody home · `X` closed for works

Only `D` and `C` recharge. `CellType.Charges()` is `depot || charger`, so a
car parked on ground — however it looks — never recovers battery.

Customers are not permanently on the map. A site raises an order, at which
point it appears as `H` and is listed in `city.customers`; when the order is
delivered or expires the customer leaves and the tile drops back to `h`. Spawns
are drawn at random among the eligible sites (cooldown elapsed, no live order,
not hidden, reachable kitchen), so a reveal build is what lets the customers of
a locked district start appearing.

`1`–`9` car by index. Closures are drawn under cars: a car parked on a closed
street still renders as a car.

Three limits matter when you draw the map yourself:

- **Only the first nine cars get a glyph.** The renderer stops at `i >= 9`, so a
  tenth car is simply absent from `rows` while still present in `cars`.
- **Co-located cars collapse.** A depot holds any number of cars (fleet size is
  money-limited), so they share one tile and the last one's digit wins. Measured
  with four cars parked at the depot: four cars, one glyph (`4`). The UI
  compensates with a `×N` badge and cycles selection on click; a client drawing
  its own map should read `cars` for the full list.
- **Entity tiles beat terrain, and fog beats both.** A hidden tile renders `?`
  even if a kitchen sits on it, so fog cannot leak a building's position.

The car *data* is authoritative; `rows` is a convenience view. If you need to
show more than nine cars, or a tile holding a fleet, render from `cars`.

### `carView` — a window instead of the whole map

For an agent or a client watching a large map, fetching the whole snapshot every
step is wasteful. `carView` returns a window around one car:

Note this is a **query**, not a live feed: it is one read per call. For
push-based updates use the `Subscription` below — it always carries the full
snapshot, so `carView` remains the right choice only when the payload size
matters more than freshness.

```graphql
query {
  delivery {
    carView(id: "demo", carId: "car_1", radius: 2) {
      rowSpan colSpan rows originX originY
      car { id x y battery state }
      visibleCars { id x y state }
      nearbyOrders { id itemName state ticksLeft reward }
    }
  }
}
```

`rows` are the glyph lines for that window only, `originX`/`originY` say where
`rows[0][0]` sits in city coordinates. `radius` is clamped **down** to 10, but a
negative radius is a `bad_request` error rather than being clamped — verified:
`radius: 99` returns a 14×14 span for a car near the corner (`rowSpan`/`colSpan`
shrink at the map edge, so do not assume they are `2*radius+1`), while
`radius: -1` fails with `radius must be >= 0`. `radius: 0` is legal and returns
just the car's own tile.

#### `nearbyOrders` in a `carView`

`nearbyOrders` is **not** "orders for this car" and not "orders within radius of
the car". It is every live order whose kitchen *or* customer sits inside the
window rectangle — a spatial filter only. It ignores which car an order is
assigned to, so it will list orders belonging to other cars, and it never
includes `DONE` or `EXPIRED`. To find *this* car's work, read
`session.orders(carId: "car_1")` (or `openOrders` and match `assignedCar`).

Proof by contradiction, run live: with `ord_1` assigned to `car_1` and `car_1`
at (3,3), `carView(car_1, radius: 0)` returns `nearbyOrders: []` while
`radius: 10` returns `ord_1`. Nothing about the order's ownership changed — only
whether the kitchen/customer fell inside the window.


### `events` — incremental deltas

```graphql
query {
  delivery {
    events(id: "demo", sinceTick: 42, limit: 200) {
      oldestTick truncated capacity
      events { tick type message carId x y }
    }
  }
}
```

`sinceTick` is **inclusive**: `sinceTick: 9` returns every event stamped tick 9,
so a client that stores `lastTick` and re-polls with it will see the last tick's
events twice. Poll with `lastTick + 1`, or dedupe on `(tick, type, message)`.

The feed is a ring, not a log: it retains the most recent `max_events` events
(500 on the shipped map, `session.eventCapacity`) and drops the oldest. The
response now says when that happened instead of leaving a client to guess:

| field | meaning |
|---|---|
| `oldestTick` | tick of the oldest retained event, or the current tick when the feed is empty |
| `truncated` | `true` when the request reached past the retained ring, so events before `oldestTick` are gone rather than absent |
| `capacity` | how many events the ring retains (`max_events`) |
| `events` | matching events, oldest first; `limit` (default 200) keeps the newest when more match |

#### The same feed on the snapshot

`Delivery_Snapshot.events(sinceTick, limit)` exposes the retained ring as a
snapshot field, which is what a live client or a stream selects. Unlike the
query above it carries no `oldestTick`/`truncated`/`capacity` — the ring's
bounds are `snapshot.eventCapacity`, and only the `events` query can tell you a
gap was missed.

Both arguments are optional and compose:

| call | returns |
|---|---|
| `events { … }` | the whole retained ring |
| `events(limit: 40) { … }` | the newest 40 |
| `events(sinceTick: 900) { … }` | tick 900 and later, inclusive |
| `events(sinceTick: 900, limit: 40) { … }` | the newest 40 of those |

Selecting the bare `events { … }` on a subscription frame re-sends the entire
ring every tick. The ring never shrinks, so the payload only grows with the run;
a UI showing the newest 40 should ask for `events(limit: 40)`.

A `truncated: true` means "resync from `session`"; `truncated: false` with an
empty list honestly means nothing happened in that window.

Event `type` values, all of which the engine emits:

| type | when |
|---|---|
| `car_blocked` | a step was refused; `lastReject` on the car says why. Reported once per streak: a car refused for the same reason on consecutive ticks appears once, and the row returns only when the reason changes or the car moves |
| `car_towed` | a car was towed to a depot; the message notes any tow fee |
| `car_stranded` | battery hit zero off a charging tile |
| `car_bought` | a purchase succeeded |
| `car_sold` | a car was sold |
| `order_picked_up` | a car collected from a kitchen |
| `order_transferred` | picked-up cargo moved between cars at the same depot; message names the order, source, receiver and depot |
| `order_delivered` | a dropoff settled payment |
| `order_expired` | the deadline passed undelivered, and the penalty was charged. The row names the customer, the box count and both costs |
| `order_declined` | an order was declined before pickup |
| `order_spoiled` | cold cargo passed its spoil tick before delivery |
| `batch_bonus` | every member of a batch was delivered on time and the bonus was paid |
| `tier_applied` | the player bought a tier |
| `disruption_announced` / `disruption_started` / `disruption_ended` | forecast published, effect activated, or its exclusive end reached |
| `contract_offered` / `contract_accepted` / `contract_settled` / `contract_penalty` | contract market, acceptance, settlement, or per-order exclusivity penalty |
| `customer_churned` / `customer_returned` / `customer_won_back` | a customer stopped ordering, returned automatically, or was won back for a fee |
| `operating_bill` / `interest_charged` | a daily operating bill or monthly interest was charged |
| `bankruptcy_warning` | projected monthly expenses exceed the credit line |
| `run_over` | the run ended; the message names the reason |
| `license_bought` | an automation licence was bought |
| `autopilot_stuck` | the route planner could not reach a car's goal and cleared it |
| `infrastructure_built` | a build purchase landed |

Every event carries `tick` and a human-readable `message`; `carId` is null for
world events, and `x`/`y` are `0,0` when the event has no position — they are
plain ints, so a client cannot distinguish "at the origin" from "no position".

A successful step is **not** an event, and neither is a new order: movement is
visible on the map and orders are on the order list, so the feed stores
outcomes and blockers only. Read car coordinates from `session.cars` and new
work from `session.orders`. Saves written before these rules are cleaned of
their `car_moved` and `order_spawned` rows on load. An order that cannot be
supplied at all emits nothing (see `docs/known-issues.md` #4).

## Mutation

Every state-changing mutation needs the session's **owner token** — the secret
`createSession` returns. Reading is public; changing the world is not. A
signed-in creator may use their login instead, and a save written before owner
tokens stays open. A caller with neither gets `forbidden: ...`; an absent
session is `not_found:` regardless of the credential. Session and statement
errors keep those message prefixes **and** now carry `extensions.code`
(`FORBIDDEN`, `NOT_FOUND`, `INVALID_ARGUMENT`, `CONFLICT`), so a client can
branch on the code instead of matching text.

```graphql
mutation {
  # Returns the session AND the secret that proves you created it. Keep it. cityId picks the city snapshot; omit it for the default.
  # displayName names the save at creation, so no deliveryRenameSession round trip is needed; blank leaves it unnamed.
  # mode is STANDARD (default) or RELAXED and is fixed for the run.
  deliveryCreateSession(id: "demo", seed: "rush-hour-4", cityId: "city", mode: STANDARD, displayName: "Rush hour") {
    session { id tick paused displayName mode }
    ownerToken
  }

  # Append steps to the car's queue, in order. Does NOT advance the clock.
  # One direction is a single step; a list is a whole route.
  deliveryMoveCar(id: "demo", carId: "car_1", directions: [EAST, EAST, NORTH, NORTH], ownerToken: "…") { x y queuedMove queuedMoves }

  # Drop the whole queue, including the next step.
  deliveryClearMoves(id: "demo", carId: "car_1", ownerToken: "…") { queuedMove queuedMoves }

  deliverySetSpeed(id: "demo", speed: 0, ownerToken: "…") { paused }  # 0 pauses; 1/2/4 run

  # Block until the running clock reaches a target. Exactly one of tick/ticks;
  # ticks is capped at 1000 and the whole wait must fit in one minute of wall
  # clock at the current speed. Paused -> INVALID_ARGUMENT, including mid-wait.
  deliveryWaitUntil(id: "demo", ticks: 5, ownerToken: "…") { tick paused }

  # Only the first assignment re-quotes the deadline from the car's position;
  # later assignments keep it, so re-assigning cannot outrun expiry.
  deliveryAssignOrder(id: "demo", orderId: "ord_1", carId: "car_1", ownerToken: "…") { orders { state } }
  deliveryUnassignOrder(id: "demo", orderId: "ord_1", ownerToken: "…") { orders { state } }

  deliveryBuyCar(id: "demo", className: "van", depotId: "d_main", ownerToken: "…") { cars { id className } }
  # Build one permanent change; kind is CHARGER, ROAD, BRIDGE, DEPOT or CHARGING_HUB.
  # Query the tile-specific quote first; it checks current price and placement.
  deliveryBuild(id: "demo", kind: CHARGER, x: 3, y: 4, ownerToken: "…") {
    builds { kind x y tick }
    city { chargers { id x y } }
    ledger { money }
  }
  # Sell and bank the current resaleValue quote; keeps the last car and
  # refuses a car that is carrying cargo or has an order assigned.
  deliverySellCar(id: "demo", carId: "car_1", ownerToken: "…") { cars { id } ledger { money } }
  # Costs tow_fee_per_tile x route distance (min tow_fee_min), clamped to the balance.
  # Orders assigned but not yet picked up return to PENDING; cargo already aboard
  # stays with the car. The car then rests tow_cooldown_ticks + tow_cooldown_growth
  # per prior tow: towCooldownTicks > 0 means it cannot move (queued steps are
  # kept), and tows counts its recall history.
  deliveryTowCar(id: "demo", carId: "car_1", ownerToken: "…") { ledger { money tows towFees } cars { state tows towCooldownTicks } }

  # Buy the next tier's licence (pulls the city forward) or an automation licence.
  deliveryBuyLicense(id: "demo", license: ROUTE_PLANNER, ownerToken: "…") { licenses }

  # End the run now; every later world-changing mutation fails with GAME_OVER.
  deliveryRetire(id: "demo", ownerToken: "…") { runOver endReason endTick finalScore }

  deliverySaveSession(id: "demo", ownerToken: "…") { tick }
  # Name this save. Blank clears it; every view then falls back to the city name. Persisted immediately.
  deliveryRenameSession(id: "demo", displayName: "Fleet run", ownerToken: "…") { displayName }
  deliveryEvictSession(id: "demo", ownerToken: "…")   # save, then drop from memory
  deliveryDeleteSession(id: "demo", ownerToken: "…")  # remove the save row
}
```

Most world-changing mutations return the full `Delivery_Snapshot`, so a client
rarely needs a follow-up read. The exceptions: `deliveryMoveCar` and
`deliveryClearMoves` return that car (`Delivery_CarView`);
`deliveryCreateSession` returns a `Delivery_CreateSessionResult`;
`deliveryEvictSession`, `deliveryDeleteSession` and `deliveryDeleteCity` return a bare
`Boolean` because the thing they would describe no longer exists; the city
mutations return a `Delivery_CityView` (or `Delivery_CityValidationResult`);
`deliveryClaimSessions` returns a list of `Delivery_SessionClaimResult`.

### Mutation index

Every mutation is a flat root field. All world and save mutations take the
session `id` and an optional `ownerToken` (omit it only when signed in as the
owning account).

| mutation | returns | explained in |
|---|---|---|
| `deliveryCreateSession(id, seed, cityId, mode, displayName)` | result + `ownerToken` | Mutation |
| `deliveryMoveCar(carId, directions)`, `deliveryClearMoves(carId)` | `Delivery_CarView` | Commands vs. the clock |
| `deliverySetSpeed(speed)`, `deliveryWaitUntil(tick \| ticks)` | snapshot | Commands vs. the clock |
| `deliveryAssignOrder(orderId, carId)`, `deliveryUnassignOrder(orderId)` | snapshot | Reading order state |
| `deliveryDeclineOrder(orderId)` | snapshot | Declining an order |
| `deliveryTransferOrder(orderId, toCarId)` | snapshot | Depot transfer |
| `deliveryWinBackCustomer(customerId)` | snapshot | Customer satisfaction and win-back |
| `deliveryBuyCar(className, depotId)`, `deliverySellCar(carId)`, `deliveryTowCar(carId)` | snapshot | Mutation |
| `deliveryFitMod(carId, mod)`, `deliveryRemoveMod(carId, mod)` | snapshot | Vehicle modifications |
| `deliveryLeaseCar(className, depotId)`, `deliveryEndLease(carId)`, `deliverySetGigDriver(carId, enabled)` | snapshot | Fleet financing |
| `deliveryBuyBusiness(kitchenId)`, `deliverySellBusiness(kitchenId)`, `deliverySetMenuPrice(kitchenId, pricePct)`, `deliveryBuyKitchenSlots(kitchenId)` | snapshot | Business ownership |
| `deliverySetInsurance(enabled)`, `deliverySetOrderGuarantee(orderId, enabled)`, `deliverySetSurge(district, enabled)`, `deliveryActivateOvertime(carId)` | snapshot | Risk levers |

`deliveryBuyCar`'s `depotId` is an `ID`, like every other entity id argument. A
depot's `name` is its authored label, or its id when the map does not name it, so
`city.depots[].name` is never blank. `sessions` rows also carry `tier` and
`carCount`, the two numbers a save picker is compared on.
| `deliveryBuild(kind, x, y)` | snapshot | Infrastructure builds |
| `deliveryAcceptContract(offerID)` | snapshot | Monthly contracts |
| `deliveryBuyLicense(license)` | snapshot | Purchased route planning and auto-run |
| `deliveryDriveTo(carId, x, y)`, `deliverySetAutoRun(carId, enabled)`, `deliveryCancelDrive(carId)` | snapshot | Purchased route planning and auto-run |
| `deliveryRetire` | snapshot | Credit, run end and score |
| `deliverySaveSession`, `deliveryRenameSession(displayName)`, `deliveryEvictSession`, `deliveryDeleteSession` | snapshot / `Boolean` | Mutation |
| `deliveryClaimSessions(claims)` | `[Delivery_SessionClaimResult!]!` | Ownership, claiming and the save list |
| `deliveryCreateCity`, `deliveryUpdateCity`, `deliveryPublishCity`, `deliveryDeleteCity`, `deliveryValidateCity` | city view / `Boolean` / validation result | City catalogue and authoring |
| `deliveryAdmin(key)` | `Delivery_Admin` | Admin |

Subscription: `deliverySession(id)` pushes `Delivery_Snapshot` frames.

An omitted `deliveryCreateSession` id is generated (16 random hex characters); a
client-supplied id is accepted when it is 1-64 characters of `[A-Za-z0-9_-]`.
A signed-in creator's session belongs to their account automatically.

### Admin

`Mutation.deliveryAdmin(key)` is the operator path for saves that no longer belong to a
caller. It validates `key` against `DELIVERY_ADMIN_API_KEY` (the same secret
`X-Admin-Key` carries for city writes), so a wrong or missing key is `FORBIDDEN`
before any id is looked at. An unset `DELIVERY_ADMIN_API_KEY` disables admin
operations.

```graphql
mutation AdminDelete {
  deliveryAdmin(key: "…") {
    # Permanently removes the save, its live session and its tick log.
    # Bypasses ownerToken/account checks; idempotent (unknown id returns true).
    deleteSession(id: "demo")
  }
}
```

The same object carries operational verbs, all authorized by the key validated
at `deliveryAdmin(key)`:

| field | effect |
|---|---|
| `pauseSession(id)` | `SetSpeed(0)` without an owner token; returns the paused snapshot and flushes the pause to the store |
| `evictSession(id)` | save a live session, then drop it from memory (the save stays readable) |
| `saveSession(id)` | persist one live session; a stored-only save is a no-op success |
| `saveAll` | persist every live session, returning how many were flushed |
| `deleteSessions(ids: [ID!]!)` | bulk delete; returns `{ deleted, missing }`, deduplicates ids, caps at 500, and rejects the whole batch on an invalid id |

`deleteSessions` classifies `deleted` vs `missing` from a list of live plus
stored sessions taken before any delete, so it is best-effort under concurrent
writes.

Prefer the `X-Admin-Key` header where the client can set headers: the argument
travels in the GraphQL document, so it may end up in request logs.

### City catalogue and authoring

`Query.cities` lists every PUBLISHED city plus the signed-in caller's own DRAFTs; another
player's draft is never listed. `Query.city(id)` selects one (an omitted id is the default
city from `DELIVERY_CITY`) and returns `null` for another player's draft, exactly like an
unknown id. Every entry carries `status` (`DRAFT`/`PUBLISHED`), `ownedByMe`, `builtin`
(shipped file) and `ownerless` (community row with no owner, imported/legacy). Builtins and
ownerless cities are admin-managed; another player's owned city is never an admin path.

A draft is private to its owner: the owner may play and publish it, while another player
cannot see or select it. A session created on a draft city inherits that visibility — guests
and other players get NOT_FOUND from `session`, `carView`, `events`, `canPlaySession` and the
`deliverySession` subscription, and the save is omitted from `sessions`. Published and
builtin-city sessions remain public. Deleting a city deletes the sessions created on it
(live and saved), so a draft's private saves can never become public through deletion;
deleting an account deletes the sessions on that account's drafts before the drafts go.

`Query.cityConfig(id)` returns the exact authored city JSON for a published city, a builtin,
or the caller's own draft, and `null` for a missing city or another player's draft. It is the
editor's read: the server returns its decoded, defaulted document, so the keys match the ones
players write and unknown fields cannot survive a round trip. Guests can read published and
builtin cities; the authoring mutations still require sign-in.

`deliveryCreateSession(cityId: "…")` snapshots that city; an omitted `cityId` uses the default. The
session keeps the snapshot, so later city edits never change a running game. A DRAFT city
cannot be started, played or published by anyone but its owner.

```graphql
mutation {
  # Signed-in only: stores a DRAFT owned by the caller. config is raw city JSON.
  deliveryCreateCity(id: "harbour", config: "{ ...city JSON... }") { id name status ownedByMe }

  # Owner-only; replaces the config and puts the city back into DRAFT.
  deliveryUpdateCity(id: "harbour", config: "{ ...city JSON... }") { id status }

  # Owner-only; runs the full startup validation (grid, districts, orders, reachability).
  deliveryPublishCity(id: "harbour") { id status }

  # Stores nothing; signed-in only.
  deliveryValidateCity(config: "{ ...city JSON... }") { valid publishable issues }

  # Owner-only for community cities; shipped/legacy ownerless cities need X-Admin-Key.
  deliveryDeleteCity(id: "harbour")
}
```

`deliveryCreateCity`, `deliveryUpdateCity`, `deliveryPublishCity`, `deliveryDeleteCity` and `deliveryValidateCity` need a signed-in
viewer (`UNAUTHENTICATED` otherwise). `deliveryCreateCity` never overwrites a builtin city. Shipped
cities are builtin files and always PUBLISHED; changing or deleting one, or editing a legacy
ownerless custom city, needs the operator `X-Admin-Key`. `valid` means the JSON parses into a
city; `publishable` means `publishCity` would accept it. An invalid publish is
`INVALID_ARGUMENT`.

Custom cities live in PostgreSQL (`platform_maps`), capped by `DELIVERY_MAX_USER_CITIES`
(default 200). `DELIVERY_CITIES_DIR` points at the builtin city files (release-managed), and
`DELIVERY_CITY` is the legacy default file and must live inside that directory. `pg_dump` is
the only backup for custom cities. Legacy custom city files, if any, are imported once with
`drbrain import-maps --game=delivery --dir=<legacy dir>`; imported rows are PUBLISHED and
ownerless, so they remain admin-managed until the schema grows an ownership claim.

### Ownership, claiming and the save list

```graphql
query Saves {
  delivery {
    # Reads are public: anyone with the id may watch. canPlaySession says whether
    # this caller may also change it.
    canPlaySession(id: "demo", ownerToken: "…")
    session(id: "demo") { tick cars { id x y } }
    sessions(sort: TICK, limit: 20, mine: true) {
      id displayName ownerDisplayName ownerHandle mine loaded tick money
      cursor   # opaque page position; pass to the next call
    }
  }
}

mutation Claim {
  # Attach guest saves to the signed-in account. Each needs its own token.
  deliveryClaimSessions(claims: [{ sessionID: "demo", ownerToken: "…" }]) {
    sessionID
    status   # ATTACHED | ALREADY_YOURS | REJECTED
  }
}
```

`sessions` takes `sort` (`CREATED_AT` default, `TICK`, `MONEY`), `limit`
(default 50, capped at 500), `cursor` and `mine` (`true` keeps the signed-in
viewer's saves; signing out makes it `UNAUTHENTICATED`). Page with the `cursor`
of the last row you saw:

```graphql
query NextPage($cursor: String) {
  delivery { sessions(sort: TICK, limit: 20, cursor: $cursor) { id tick cursor } }
}
```

A `cursor` encodes the sort and the row id, so it is exact for every sort and
never skips or repeats rows that share a tick, money value or creation time;
using it with a different `sort` is `INVALID_ARGUMENT`. The older `before: Time`
argument still filters by creation time but is only valid with the default
`CREATED_AT` sort (it cannot break ties), and cannot be combined with `cursor`.
Each row comes from the save's stored counters, so a bounded list does not
decode save payloads.

Rows (`Delivery_SessionSummary`) also report `speed`, `mode` and `runOver`, so a
picker can show the run mode and finished runs without loading them.

`ownerDisplayName` is the owning account's display name, `Private player` when
its profile is private, or `Guest` for a session with no account. `displayName`
is the player's own name for the save, empty when unnamed — clients fall back to
the city name. `ownerHandle`
is null for guests and private profiles, and `mine` is true when the row belongs
to the signed-in viewer. A save made before owner tokens can never be claimed
and has no display name beyond `Guest`; it stays open for anyone with its id.

`metricHistory` is the analytics read. It never rehydrates a session: it reads
the indexed `delivery_sessions` and history projections, which the save and
autosave paths maintain. Omitted `ids` selects the newest saves; `cityId`
narrows the set; `fromTick`/`toTick` are inclusive. `maxPoints` (default 500,
capped at 2000) buckets each series by tick. Balances (`MONEY`, `REPUTATION`)
keep the last value in each bucket; count and money-flow metrics accumulate a
running total. The session's current value is appended when the window reaches
its current tick.

The metrics:

- `MONEY` — cash balance from every checking-account movement.
- `BOXES_DELIVERED` — cumulative boxes from `done` orders in
  `delivery_order_history`; expired and open orders do not count.
- `REPUTATION` — recorded standing from `delivery_reputation_entries`.
  Sessions saved before that ledger existed return one current point until
  their next reputation change, because the old history cannot be reconstructed
  from order outcomes alone.
- `DELIVERIES`, `LATE_DELIVERIES`, `EXPIRED_ORDERS`, `ORDERS_SPOILED`,
  `ORDERS_CREATED` — cumulative order counts; expiry is counted just after the
  deadline and spoilage at the cold cargo's spoil tick.
- `DELIVERY_INCOME`, `ORDER_FINES`, `OPERATIONS_SPEND`, `CHARGING_SPEND`,
  `TOW_SPEND` — cumulative cash by category. Spend is a positive magnitude.
  `ORDER_FINES` reads the cash ledger, so it reports the fine actually charged
  after the balance clamp, not the nominal penalty. `WAGE_SPEND`,
  `MAINTENANCE_SPEND` and `RENT_SPEND` split `OPERATIONS_SPEND` into its three
  recurring parts (wages and maintenance bill daily per car, rent monthly per
  depot and built charger); the remaining kinds under `OPERATIONS_SPEND` are
  `automation`, `interest` and legacy `upkeep`.
- `NET_WORTH`, `SCORE` — per-tick **levels**: cash plus fleet resale plus owned
  kitchens at bid, and the live score. Cash alone falls every time an asset is
  bought, so net worth is the series that shows whether the decisions compounded.
  Both come from the tick hook (`delivery_order_ticks.net_worth`/`score`, added
  in migration 019), are NULL on older rows, and are skipped rather than read as
  a zero that never happened.
- The decision series — `VEHICLE_UPGRADE_SPEND`, `LEASE_SPEND`,
  `GIG_SHARE_SPEND`, `INSURANCE_SPEND`, `INSURANCE_COVERED`, `BUSINESS_SPEND`,
  `BUSINESS_INCOME`, `GUARANTEE_BONUS`, `SURGE_BONUS` — are cumulative sums of
  cash kinds, so a new ledger kind is charted without a new table. Read a spend
  series against its return (`INSURANCE_SPEND` against `INSURANCE_COVERED`,
  `BUSINESS_SPEND` against `BUSINESS_INCOME`) to answer "did the decision pay".
- `ORDERS_OPEN`, `ORDERS_UNASSIGNED`, `ORDERS_CARRYING` — per-tick **levels**,
  not running totals: live orders (pending, assigned or picked up), orders
  still waiting for a car, and orders already carried. They read
  `delivery_order_ticks`, written by the tick hook alongside the tick log.
- `STREAK` — the on-time delivery streak at each tick, also a per-tick
  **level** from `delivery_order_ticks`. A late delivery or an expiry resets
  it, so the chart is the only record of how long a run survived.
  Every tick is kept for the life of the session, so the series covers the
  whole run. The series starts when that table started recording; there is no
  backfill, so a session saved before the gauges existed begins at its first
  recorded tick.


`/delivery/analytics` overlays up to six sessions on a shared tick axis.

`fleetHistory` is the fleet read. Fleet size and mix are levels, not events: a
car bought on one tick and resold later cannot be reconstructed from the cash
ledger, so the tick hook records the count per class into `delivery_fleet_ticks`
on every completed tick (one row per class present, plus a total row under the
empty class). It returns one series for the total (`carClass: ""`) and one per
class that existed. Buckets keep the last level, classes never owned have no
series at all, and a class has no point at a tick it was not owned — drawing a
zero there would invent ownership that never happened. Like `metricHistory`
there is no backfill: a session recorded before the census existed starts at its
first recorded tick after it.

`tickDurations` is the timing chart's read. It reuses `metricHistory`'s
`ids`/`cityId`/`fromTick`/`toTick`/`maxPoints` window and downsampling, but its
values are wall-clock seconds from each session's first recorded frame, taken
from `delivery_tick_snapshots.created_at`. A bucket is plotted at its first
tick and carries the elapsed time of its last recorded frame, so at the default
`maxPoints` a session under 500 ticks is sampled at every tick. Pauses between
ticks count (the line is flat while the clock is stopped), which is what makes
it answer "how long did this city take to reach tick N". Sessions with no tick
log are omitted; their history charts still render.

`tickSnapshots` is the replay read: one frame per completed tick, written from
the engine tick hook into `delivery_tick_snapshots`. Unlike `metricHistory` it
does rehydrate the session first, so city visibility and ownership rules apply
and a missing or hidden session is `NOT_FOUND`. Frames carry the mutable state
(cars, live orders, balances, counters) and deliberately omit the append-only
cash/reputation statements, the event feed and terminal orders. Filtering and
paging happen in SQL: `fromTick`/`toTick` are inclusive, `afterTick` is
exclusive and wins over `fromTick` when higher, and pass the last returned tick
as `afterTick` for the next page. There is no retention window: every recorded
tick is kept until the session is deleted, so tick 1 is always readable.

Each frame also carries `ordersSpoiled`, `batches` and `modifiers`, and `city`, `forecast` and `activeDisruptions` as they stood at that tick. The
city is rebuilt server-side from the session's original config plus the frame's
tier log, so a replay does not show a bridge, charger or district that was
added later; street works are drawn from the frame's own `closure` disruptions. Each frame's
`durationSeconds` is the wall-clock time from the session's first frame to that
one, so a replay can show elapsed run time without subtracting `recordedAt`
values. This is what `/delivery/replay/<sessionId>` (linked as **Rewatch** from
the session list and the live header) renders; `?tick=N` deep-links a position.

## Subscription — live updates instead of polling

```graphql
subscription { deliverySession(id: "demo") { tick seq paused cars { id x y } } }
```

**Order frames by `seq`, not `tick`.** `tick` is not a frame counter: a queued
move, a purchase or a rename changes the world without advancing the clock, so a
paused session legitimately emits several distinct frames that all say `tick: 0`.
`seq` increments on every state change, is monotonic per session, and is
persisted, so it also rejects a stale frame after an `evictSession`/reconnect.
Keep the highest `seq` you have rendered and drop any frame with
`seq <= lastSeen`:

```js
if (frame.seq <= lastSeen) return;   // stale, already superseded
lastSeen = frame.seq;
```

The UI opens this instead of polling. The server pushes one frame per tick while
the clock runs, **and** one frame per mutation otherwise (a manual step, a queued
move, a speed change, a purchase). That second half is not a nicety: sessions
start paused, so a stream that only fired on ticks would never move a
hand-played game.

Coalesced, not queued. If the client cannot keep up it misses intermediate
frames and gets the newest state once, rather than a backlog: a paused tab must
not bank thousands of 1 MB snapshots. Measured against a live server — a paused
session idle for 3 s makes **zero** requests, and 1.5 s at 4x delivers every tick
with zero requests:

| situation | requests from the page |
|---|---|
| 3 s idle, paused | 0 |
| 5 external ticks while paused | 0 (5 frames pushed) |
| 1.5 s at 4x (19 ticks) | 0 (19 frames pushed) |

Transports: **SSE** (`Accept: text/event-stream`, a POST whose response never
ends) and **WebSocket** for agents and the playground. SSE is what the browser
uses, because `fetch` + `ReadableStream` reads it without adding a GraphQL
client library to a dependency-free bundle.

A `: ping` comment every 15 s keeps an idle stream alive — a paused city can
legitimately go minutes without a change.

**The order payload is not the same as the query's.** `deliverySession`
trims finished orders to the most recent 20 (`streamHistory` in
`game/session/watch.go`); the query path keeps the history (up to the orders
default cap of 2000 rows). Order history
is ~96% of a late-game snapshot and never shrinks — a 42k-tick session carries
~4,200 orders, of which most are DONE or EXPIRED — so streaming all of it every
tick would cost more than polling did. Measured on that session: 1.4 MB on the
query path versus 63 KB per stream frame.

That asymmetry is deliberate and worth knowing before substituting one for the
other: agents and the CLI treat `session(id:)` as the complete record, and a
client that needs full order history must use the query, not the stream. The
statement is **not** asymmetric: both paths carry the same newest-three-months
window.

Streams are **not** gzipped. `platform/httpserve/gzip.go` buffers the whole
response so it can encode once, which a response that never ends can never
satisfy; `isStreaming` routes SSE and WebSocket upgrades around the wrapper.

## Errors

Errors are GraphQL errors whose message begins with a machine-readable code:

```
"not_found: session \"nope\": session not found"
"bad_request: count must be <= 1000"
"conflict: van costs $600, you have $0"
```

| message prefix | `extensions.code` | meaning |
|---|---|---|
| `not_found` | `NOT_FOUND` | no such session, car or order |
| `bad_request` | `INVALID_ARGUMENT` | malformed or out-of-range argument (including a month that has not started) |
| `conflict` | `CONFLICT` | legal request, wrong state (unaffordable, locked, already done) |
| `game_over` | `GAME_OVER` | the run has ended (`deliveryRetire` or bankruptcy); only reads still work |
| `limit_reached` | `LIMIT_REACHED` | a quota: more than 64 queued steps per car |
| `forbidden` | `FORBIDDEN` | owner token missing or wrong, and not the owning account |

Both forms are present on every session/statement error, so a client may keep
matching the prefix it already matches or switch to `extensions.code`. City
mutations have always carried `extensions.code` only (`UNAUTHENTICATED`,
`LIMIT_REACHED`, `INTERNAL` included).

### Locked mechanics

A mechanic whose tier has not been bought fails with `CONFLICT`; there is no
separate locked code. The message is `conflict: <capability> is not unlocked yet`,
naming the capability, for example:

```
"conflict: decline is not unlocked yet"
"conflict: route planner is not unlocked yet"
"conflict: transfer is not unlocked yet"
"conflict: contracts is not unlocked yet"
"conflict: building infrastructure is not unlocked yet"
```

Buying a tier that cannot be bought yet is also `CONFLICT`, with the reasons from
`TierView.unmet` (`conflict: tier "River Charge" is not available yet: needs tick
240 (now 0); needs 5 on-time deliveries (have 0)`), or the price when
unaffordable (`tier "…" costs $N, you have $M`). Read `tiers[].eligible` and
`unlocks` first instead of probing by mutation.

### Game over

Once a run ends (`deliveryRetire` or standard-mode bankruptcy) every
world-changing mutation fails with `game_over: the run is over; start a new
session` and `extensions.code` `GAME_OVER`. Reads keep working and report
`runOver`, `endReason` (`"retired"` or `"bankrupt"`), `endTick` and the frozen
`finalScore`. The exceptions are listed in Credit, run end and score:
`deliverySetSpeed(speed: 0)` and save management still succeed.

## Enums

Go models these as strings and gqlgen renders them as GraphQL enums, so the
client gets exhaustiveness checking:

- `Delivery_Mode` — `STANDARD` `RELAXED`
- `Delivery_Direction` — `NORTH` `SOUTH` `EAST` `WEST`
- `Delivery_License` — `ROUTE_PLANNER` `AUTOPILOT`
- `Delivery_OrderKind` — `STANDARD` `BULK` `EXPRESS` `COLD` `SCHEDULED` `BATCH` `VIP`
- `Delivery_OrderState` — `PENDING` `ASSIGNED` `PICKED_UP` `DONE` `EXPIRED` `DECLINED` `SPOILED`
- `Delivery_BuildKind` — `CHARGER` `ROAD` `BRIDGE` `DEPOT` `CHARGING_HUB`
- `Delivery_CarState` — `IDLE` `CARRYING` `CHARGING` `STRANDED`
- `Delivery_CashKind` — `OPENING` `DELIVERY` `TIP` `BATCH_BONUS` `LATE_DELIVERY` `ORDER_FINE` `WAGE` `MAINTENANCE` `RENT` `AUTOMATION` `INTEREST` `CHARGING` `TOW` `CAR_PURCHASE` `CAR_SALE` `BUILD` `LICENSE` `WIN_BACK` `GRANT`
- `Delivery_CashCategory` — `OPENING` `DELIVERY_INCOME` `REWARDS` `ORDER_FINES` `OPERATIONS` `CHARGING` `TOWS` `CAR_PURCHASES` `CAR_SALES` `BUILDS` `OTHER`
- `Delivery_AnalyticsMetric` — the balance and volume series (`MONEY` `BOXES_DELIVERED` `REPUTATION` `DELIVERIES` `LATE_DELIVERIES` `EXPIRED_ORDERS` `ORDERS_SPOILED` `ORDERS_CREATED` `DELIVERY_INCOME` `ORDER_FINES` `OPERATIONS_SPEND` `CHARGING_SPEND` `TOW_SPEND` `WAGE_SPEND` `MAINTENANCE_SPEND` `RENT_SPEND` `ORDERS_OPEN` `ORDERS_UNASSIGNED` `ORDERS_CARRYING` `STREAK`), the two capital levels (`NET_WORTH` `SCORE`) and one spend/income series per decision lever (`VEHICLE_UPGRADE_SPEND` `LEASE_SPEND` `GIG_SHARE_SPEND` `INSURANCE_SPEND` `INSURANCE_COVERED` `BUSINESS_SPEND` `BUSINESS_INCOME` `GUARANTEE_BONUS` `SURGE_BONUS`)
- `Delivery_SessionSort` — `CREATED_AT` `TICK` `MONEY`
- `Delivery_CityStatus` — `DRAFT` `PUBLISHED`
- `Delivery_ClaimStatus` — `ATTACHED` `ALREADY_YOURS` `REJECTED`
- `Delivery_RejectReason` — `BAD_DIRECTION` `OFF_GRID` `BLOCKED` `NO_BATTERY` `CLOSED`
  `OCCUPIED` `RESTRICTED`

  `OCCUPIED` means the destination tile is at capacity for cars: another car
  stands on it, or it is a depot/charger whose slots are taken. It is distinct
  from `BLOCKED` (scenery — reroute) and `CLOSED` (street works — wait) because
  the fix is different again: the tile may clear next tick, so waiting or
  reversing is the answer, not a new route.

  A `null` `lastReject` means "no refusal recorded", and it is ambiguous: a car
  that did not move may simply have had nothing queued. Before `OCCUPIED`
  existed, a car blocked by another car also reported null — that is no longer
  the case.

Adding a value makes the UI's `Record<OrderState, …>` maps fail to compile until
the new case is handled.

## Snapshot glyphs

`city.rows` uses one character per tile:

| glyph | meaning | passable |
|---|---|---|
| `#` | water | no |
| `B` | building | no |
| `.` | road | yes, 1 battery |
| `L` | bicycle lane | yes; once `vehicle_access` unlocks only `lane_access` classes may enter (`RESTRICTED`) |
| `,` | ground | yes, 2 battery |
| `D` | depot | yes, recharges fast |
| `C` | charger | yes, recharges |
| `K` | kitchen | pickup |
| `H` | customer waiting for a delivery | dropoff |
| `h` | house, no customer there right now | yes |
| `?` | unexplored | **no** |
| `X` | closed for street works | no (may drive off) |
| `1`–`9` | car by index (first nine only; a depot holding several cars draws one digit plus a `×N` badge) | — |

## A complete delivery

This walkthrough runs against the default city (`maps/city.json`): the scooter
`car_1` starts on depot `d_main` at (3,3), the pizza kitchen `k_pizza` (Pizza
Palace) is at (7,2), and tier 0 has two customers, `c_anna` (Anna's Flat, 1,7)
and `c_ben` (Ben's Workshop, 8,5). It reads the order and customer ids from the
snapshot rather than guessing them. A car picks up by stepping onto the kitchen
tile and delivers by stepping onto the customer tile; there is no separate pickup
mutation. For another city, read the same ids and coordinates from
`session { cars { id x y } city { kitchens { id x y } customers { id x y } } openOrders { … } }`
and plan a route over `city.rows`.

```bash
G=http://127.0.0.1:8181/graphql
gql() { jq -n --arg q "$1" '{query:$q}' | curl -s -X POST "$G" -H 'Content-Type: application/json' -d @-; }
ID=demo

# createSession returns the session and the ownerToken every later mutation needs.
TOKEN=$(gql "mutation { deliveryCreateSession(id: \"$ID\", seed: \"7\") { ownerToken } }" | jq -r .data.deliveryCreateSession.ownerToken)

# Sessions start paused and orders only appear on ticks: run one tick, then pause to plan.
gql "mutation { deliverySetSpeed(id: \"$ID\", speed: 4, ownerToken: \"$TOKEN\") { paused } }" >/dev/null
gql "mutation { deliveryWaitUntil(id: \"$ID\", ticks: 1, ownerToken: \"$TOKEN\") { tick } }" >/dev/null
gql "mutation { deliverySetSpeed(id: \"$ID\", speed: 0, ownerToken: \"$TOKEN\") { paused } }" >/dev/null

# Read ids from the snapshot.
ORDER=$(gql "{ delivery { session(id: \"$ID\") { openOrders { id kitchen { id } customer { id } deadlineTick reward } } } }" | jq -c '.data.delivery.session.openOrders[0]')
echo "$ORDER"
OID=$(jq -r .id <<<"$ORDER"); CUST=$(jq -r .customer.id <<<"$ORDER")
gql "mutation { deliveryAssignOrder(id: \"$ID\", orderId: \"$OID\", carId: \"car_1\", ownerToken: \"$TOKEN\") { tick } }" >/dev/null

# Routes on maps/city.json: depot (3,3) -> kitchen (7,2), then kitchen -> customer.
TO_KITCHEN="EAST EAST EAST EAST NORTH"
case "$CUST" in
  c_anna) TO_CUSTOMER="WEST SOUTH SOUTH SOUTH SOUTH WEST WEST WEST WEST WEST SOUTH" ;;  # ends at (1,7)
  c_ben)  TO_CUSTOMER="WEST SOUTH SOUTH SOUTH SOUTH EAST EAST NORTH" ;;                 # ends at (8,5)
esac
# One call per car: the whole route goes in as a list of directions.
ROUTE="$TO_KITCHEN $TO_CUSTOMER"
DIRS=$(sed 's/ /, /g' <<<"$ROUTE")
N=$(wc -w <<<"$ROUTE")
gql "mutation { deliveryMoveCar(id: \"$ID\", carId: \"car_1\", directions: [$DIRS], ownerToken: \"$TOKEN\") { id } }" >/dev/null

# Queued steps run one per tick. Resume the clock and wait for exactly that many.
gql "mutation { deliverySetSpeed(id: \"$ID\", speed: 4, ownerToken: \"$TOKEN\") { paused } }" >/dev/null
gql "mutation { deliveryWaitUntil(id: \"$ID\", ticks: $N, ownerToken: \"$TOKEN\") { tick } }" >/dev/null

gql "{ delivery { session(id: \"$ID\") { ledger { money deliveries } orders(state: [DONE]) { id state reward paid late } } } }"
```

The reward and payload differ per seed and order: `reward` is the quote and
`paid` what the job actually settled for. Pause (`deliverySetSpeed(speed: 0)`)
before queueing a route; otherwise the clock runs ticks while you are still
planning. To drive the same route without hand-queued steps, buy the route
planner and use `deliveryDriveTo` (see Purchased route planning and auto-run).

## Schema index

Every `Delivery_*` type, enum and input in `graph/schema.graphqls`, and where it
is covered.

**Queries** (`Delivery_Query`, reached through `delivery { … }`):

| field | returns | explained in |
|---|---|---|
| `health` | `Delivery_Health` | Query |
| `cities` | `[Delivery_CityInfo!]!` | City catalogue and authoring |
| `city(id)` | `Delivery_CityView` | The static `city` is fully revealed |
| `cityConfig(id)` | JSON string | City catalogue and authoring |
| `sessions(sort, limit, before, cursor, mine)` | `[Delivery_SessionSummary!]!` | Ownership, claiming and the save list |
| `leaderboard(cityId, mode, seed, finishedOnly, limit)` | `[Delivery_LeaderboardRow!]!` | Leaderboard |
| `metricHistory(metric, ids, cityId, fromTick, toTick, maxPoints)` | `[Delivery_ValueSeries!]!` | Ownership, claiming and the save list |
| `fleetHistory(ids, cityId, fromTick, toTick, maxPoints)` | `[Delivery_FleetSeries!]!` | Ownership, claiming and the save list |
| `tickDurations(ids, cityId, fromTick, toTick, maxPoints)` | `[Delivery_ValueSeries!]!` | Ownership, claiming and the save list |
| `session(id)` | `Delivery_Snapshot!` | Query |
| `tickSnapshots(sessionId, fromTick, toTick, afterTick, limit)` | `[Delivery_TickSnapshot!]!` | Ownership, claiming and the save list |
| `carView(id, carId, radius)` | `Delivery_CarWindow!` | `carView` |
| `events(id, sinceTick, limit)` | `Delivery_EventFeed!` | `events` |
| `canPlaySession(id, ownerToken)` | `Boolean!` | Ownership, claiming and the save list |
| `buildQuote(id, kind, x, y)` | `Delivery_BuildQuote!` | Infrastructure builds |
| `modQuote(id, carId, mod)` | `Delivery_ModQuote!` | Vehicle modifications |
| `kitchenEconomics(id, kitchenId)` | `Delivery_KitchenEconomics` | Kitchen economics |

**Types**

| type | role | explained in |
|---|---|---|
| `Delivery_Snapshot` | the full session view, also streamed by `deliverySession` | Query, Subscription |
| `Delivery_CityView`, `Delivery_ChargingView` | a session's map, facilities and charging rates | Query, Glyphs |
| `Delivery_CityInfo`, `Delivery_CityValidationResult` | catalogue entry; `deliveryValidateCity` result | City catalogue and authoring |
| `Delivery_PointView`, `Delivery_Point`, `Delivery_Position` | named grid entities; unnamed coordinates | Query, Purchased route planning |
| `Delivery_CarView`, `Delivery_CarClassView`, `Delivery_CarCostView` | fleet, purchasable classes, per-car costs | Query, Operating costs, Vehicle modifications |
| `Delivery_VehicleModOffer`, `Delivery_ModQuote` | the priced modification catalogue; one fit quote | Vehicle modifications |
| `Delivery_LeaseOffer`, `Delivery_LeaseView`, `Delivery_GigTerms` | priced leases, one car's live lease, the gig contract | Fleet financing |
| `Delivery_KitchenEconomics`, `Delivery_KitchenMonth` | one kitchen's trading history and trailing profit | Kitchen economics |
| `Delivery_BusinessOffer` | one kitchen as a business: worth, cost, menu price, gain | Business ownership |
| `Delivery_MarketListing`, `Delivery_SectorHistory` | an offer for sale with its deadline; a sector's recent multiples | The business market |
| `Delivery_RiskView` and the four offer types | the risk-lever catalogue and live state | Risk levers |
| `Delivery_CarWindow` | `carView` window around one car | `carView` |
| `Delivery_OrderView`, `Delivery_BatchView` | orders and linked batches | Reading order state |
| `Delivery_TierView`, `Delivery_ModifierView` | ladder rung; ascension modifier | Tiers, licences and pressure |
| `Delivery_DistrictView`, `Delivery_CalendarView` | district service rates; daily demand cycle | District service, Calendar |
| `Delivery_EconomyView` | operating-cost forecast | Operating costs |
| `Delivery_LedgerView`, `Delivery_CashEntryView`, `Delivery_CarLedgerView`, `Delivery_MonthView`, `Delivery_MonthCategoryView`, `Delivery_ItemCount` | balance, statement, monthly and per-car reports | Ledger counters, Cash statement, Monthly report |
| `Delivery_Build`, `Delivery_BuildQuote`, `Delivery_InfrastructureView`, `Delivery_InfrastructurePrices`, `Delivery_InfrastructureLimits` | builds and infrastructure pricing | Infrastructure builds |
| `Delivery_Disruption` | forecast and active disruptions, including street works (`kind: "closure"`) | Forecast disruptions |
| `Delivery_ContractOffer`, `Delivery_Contract` | contract market and commitments | Monthly contracts |
| `Delivery_EventView`, `Delivery_EventFeed` | activity events and the `events` poll | `events` |
| `Delivery_SessionSummary`, `Delivery_CreateSessionResult`, `Delivery_SessionClaimResult` | save picker row; creation result; claim outcome | Mutation, Ownership |
| `Delivery_LeaderboardRow` | one ranked run | Leaderboard |
| `Delivery_TickSnapshot`, `Delivery_TickCar`, `Delivery_TickOrder` | replay frame and its cars/orders | Ownership, claiming and the save list |
| `Delivery_ValueSeries`, `Delivery_ValuePoint` | analytics series | Ownership, claiming and the save list |
| `Delivery_FleetSeries` | per-tick fleet census for one class (or the whole fleet) | Ownership, claiming and the save list |
| `Delivery_Admin`, `Delivery_AdminDeleteResult` | operator verbs | Admin |
| `Delivery_Health` | liveness | Query |

**Inputs**: `Delivery_SessionClaimInput` (`deliveryClaimSessions`, see Ownership).

**Enums**: all listed under Enums above.
