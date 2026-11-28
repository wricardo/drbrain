# delivery_jev — a Jev player for the delivery game

One live delivery session played by Jev (TypeSafe System One) with a
deterministic planner underneath: snapshot → typed Jev questions → legal
GraphQL mutations → clock advance → re-evaluate. Every decision is made with the
clock paused, so thinking is free.

Order quotes use each order's `district` and `payMultiplier`. The ledger's
reputation is an aggregate display-only score, not a fleet-wide payout multiplier;
before district reputation is unlocked, each order's multiplier is 1.

Snapshots include order `kind` / `readyTick`, `pressure`, run `mode` / `score` /
nullable `finalScore`, `creditLimit`, `interestDueEstimate`, `bankruptcyRisk`,
owned automation `licenses`, and car `stops { x y }` / `autoRun`. The state text
explains configured kind weights, pressure-dependent quantity ceilings
(`size_by_p`), deadline and pay multipliers, without static quantity categories.
Live rewards already include kind pay; district pay is applied separately.
Standard-mode unlocked credit permits debt and monthly interest, with
bankruptcy checked at month boundaries; relaxed mode disables both. Cash runway
is not a borrowing budget. Server affordability quotes account for credit.

Specialized snapshots retain the exact decimal-string seed, nullable `spoilTick`
and `batchId`, batch completion/bonus status, and active modifier descriptions and
stacks. The existing native assignment operations reserve a batch atomically;
the planner sums all uncollected members once, including during reassignment.
Cold cargo blocks new assignments and must be dropped before other pickups.
Routes stop at kitchens until `readyTick` instead of queueing departures early;
scheduled deadlines remain fixed. Access planning reads class restrictions and
authored terrain/district geometry from `cityConfig`, using live calendar peaks
and closure overlays. Unknown geometry/access remains subject to server checks.

Triage is explicit but late: an order is declined only when its whole
uncollected group would expire during the next clock chunk and no car can serve
it now (a batch settles once; a batch with collected cargo is left to the
engine). An unservable order with time left stays pending for a later car or a
fleet purchase, because declining early still pulls the rolling reputation and
district pay down even though it scores better than an expiry. Monthly contract offers and churned customers are
put to Jev as typed choice questions (`contract`, `win_back`) with the bonus,
penalty, acceptance window and win-back price in the criteria; execution
rechecks the window, churn state and cash before spending. Active disruptions
and forecasts are in the state text (storm, outage, festival, strike) and
closure tiles still drive the router.

Optional credit, automation and procedural blocks are carried from `cityConfig`
only when present; unavailable config does not imply zero fees.
Automation is a Jev decision, not a fixed policy: typed questions buy the
`ROUTE_PLANNER` (drive-to) and `AUTOPILOT` (auto-run) licences, each with its daily fee, switch the fleet
or one car between manual planning and engine auto-run, send an idle car to a
likely next pickup with the engine route planner (`reposition`,
`car@x,y`), and retire the run while the score is still positive. Order
assignment is always Jev's own decision: there is no rule engine and no
auto-dispatch, so auto-run only drives the orders Jev assigned. Assigning to a
manual car while the licence is owned turns auto-run on automatically (the
server pairs assign with go-collect), so the `auto_run` answer `none` is how Jev
reclaims the fleet for its own planner. Cargo transfer
between two cars on one depot is offered as a choice of `order>car` pairs.
Engine-driven cars (`autoRun` or engine stops) are
left alone by the manual planner; taking one back is the `auto_run` answer, not
a side effect. Procedural tiers may extend
the authored ladder; geometry and entities are read from each current snapshot
rather than assumed from the original city.

Fleet size is unbounded and entirely Jev's decision, made as one quantity
question per unlocked class (`fleet_<class>`): keep the current count or choose
a new one. The harness trades only the difference toward that count — sells
surplus cars first (never cargo, a live order, or the last car), then buys the
shortfall at the depot while cash/credit allows. A steady answer produces no
trades, so the old buy-one/sell-one churn cannot happen; changing the target
moves the fleet once. Sells prefer cars owned at least 120 ticks and the oldest
`/`most idle first, and one cycle performs at most 10 sells and 10 buys, with
the target persisting for the next cycle. Quantity is the decision; the menu
bounds the option list, not the fleet.

This is a hands-on player, not a benchmark harness: it drives a real server over
`/graphql` with a real owner token, and its job is to answer "does an LLM in the
loop play this game well, and where does it fail?". It is its own Go module
(`module jevplayer`, stdlib only) so it stays out of the root module's build and
test patterns.

## Run

```bash
cd exp_players/delivery_jev
go build -o jevplayer .

# or, without building: go run . -cycles 12
PLAY_ID=<session id> PLAY_TOKEN=<owner token> \
  ./jevplayer -url http://127.0.0.1:8181/graphql -cycles 3000 -ticks 10 -until 10000

# new session: no id/token creates one and logs the pair to resume it
./jevplayer -city saopaulo -seed 777001 -cycles 3000 -until 10000
```

`-until` stops exactly on the target tick: the last chunk is clamped, so the run
does not overshoot the way `-cycles x -ticks` does once charge stops and urgent
chunks shorten an advance.

Without `PLAY_ID`/`PLAY_TOKEN` the player calls `deliveryCreateSession` on
`-city` (default: a random `PUBLISHED` city) with `-seed` (default: random),
names the save `jev · <model> · HHMMSS`, and logs the `PLAY_ID=… PLAY_TOKEN=…`
pair — the owner token is shown only once.

| flag | default | meaning |
|---|---|---|
| `-id`, `-token` | `PLAY_ID`, `PLAY_TOKEN` | session and owner token; both empty = create a new session |
| `-city` | `PLAY_CITY` or random | city for a new session (published cities only) |
| `-seed` | `0` = random | seed for a new session |
| `-name` | `PLAY_NAME`; new sessions `jev · <model> · HHMMSS` | session display name |
| `-url` | `PLAY_URL` or `http://127.0.0.1:8181/graphql` | GraphQL endpoint |
| `-depot` | `PLAY_DEPOT` or `d_main` | depot used for purchases and idle parking |
| `-model` | `jev-1.13-free` | Jev model id |
| `-fallback` | `jev-1.14` | used once if the provider rejects `-model` |
| `-cycles` | `12` | decision cycles |
| `-ticks` | `10` | ticks advanced per cycle (1..1000) |
| `-until` | `0` | stop once the session reaches this tick; 0 = stop after `-cycles` |
| `-speed` | `4` | clock speed while advancing |
| `-log-level` | `LOG_LEVEL` or `info` | `debug`, `info` or `error` |
| `-dry-run` | off | snapshot, ask Jev, print state and decision; changes nothing |

The API key comes from `OPENCODEGO_KEY`, `OPENCODE_API_KEY` or
`TYPESAFE_API_KEY`, read from `.env` in the working directory, the repo root, or
next to the binary. `.env` is gitignored; never commit it.

Ctrl-C pauses and saves the session before exiting. The player also pauses after
every clock chunk, so Jev latency cannot expire orders while it thinks.

**Jev is required.** If a call fails — no quota, a 429, a network error — the
player stops: it pauses and saves the session, logs
`ERROR cycle N: jev unavailable, stopping: …` and exits 1. There is no
planner-only mode; a run without the decision maker would measure a different
player. Resume with the same `-until` once the provider is back.

## Output

One line per event, `HH:MM:SS LEVEL message`, on three levels:

| level | what it shows | stream |
|---|---|---|
| `info` (default) | the conversation: every question asked to Jev, the answer it gave, the resulting decision, and how the run ended (`reached tick`, `run is over`, `final tick`) | stdout |
| `debug` | everything else: the state text Jev classifies, each choice's options, per-cycle state, every action and refusal (`act …`), reeval and tick deltas | stdout |
| `error` | anything that failed, on stderr: a Jev outage or rate limit (fatal — the run stops), a failed mutation, an unpausable clock, a failed save | stderr |

So a healthy run at `info` prints only what Jev was asked and what it decided, and
leaves stderr empty; `-log-level debug` reconstructs every routing and purchase
decision; `-log-level error` is silent unless something broke. A run that ends
in `fatalf` (bad flags, no API key, snapshot failure) always prints an `ERROR`
line and exits 1. The last `info` line of every run is
`jev calls this run: N` — provider requests, counting a model-fallback retry and a
failed attempt, which is what the quota sees (at `-log-level error` it is
suppressed with the rest of stdout).

```bash
./jevplayer … -log-level debug 2>&1 | grep -E 'ERROR|Q stance|A stance'
```

### Creating a session to play

Cities need an owner account (`createCity` requires a viewer) and a session
gates on **city visibility**: a DRAFT city is visible only to its owner, so a
session on an unpublished city answers `session not found` to the player's
unauthenticated reads. Publish the city, or send a bearer token.

```bash
export GRAPHQL_URL=http://127.0.0.1:8181/graphql

# 1. an account that owns the city (only needed to create/publish it)
gqlcli mutation 'mutation { account { registerWithPassword(handle:"jev10000", password:"<pw>") { token } } }' --format json
gqlcli mutation 'mutation { account { logInWithPassword(handle:"jev10000", password:"<pw>") { token } } }' --format json

# 2. a new city from a builtin one
gqlcli query '{ delivery { cityConfig(id:"saopaulo") } }' --format json \
  | python3 -c 'import json,sys
cfg = json.loads(json.load(sys.stdin)["data"]["delivery"]["cityConfig"])
cfg["name"] = "Jev City"
print(json.dumps({"id": "jev_10000", "cfg": json.dumps(cfg, ensure_ascii=False)}))' > vars.json
gqlcli mutation 'mutation($id: ID!, $cfg: String!) { deliveryCreateCity(id: $id, config: $cfg) { id status } }' \
  --variables-file vars.json -H "Authorization=Bearer <token>"
gqlcli mutation 'mutation { deliveryPublishCity(id: "jev_10000") { id status } }' -H "Authorization=Bearer <token>"

# 3. a session, and its one-time owner token
gqlcli mutation 'mutation { deliveryCreateSession(seed: "10000", cityId: "<city id>") { ownerToken session { id tick } } }' --format json
```

Sessions belong to the account that created them when one is signed in, but the
player only ever uses the owner token, so either kind works once the city is
visible.

## Experiment ledger

All runs are on `saopaulo`-derived cities (40×40, 7 tiers) at `-ticks 10`,
`-speed 4`. Runs 1–5 continued one save, each picking up where the previous
stopped; run 6 was a fresh city (`jev_10000`, seed 10000) from tick 0. Logs live
in `tmp/` (gitignored) and are not committed.

| run | ticks | deliveries | late | expired | cash at end | Jev in the loop | notes |
|---|---|---|---|---|---|---|---|
| 1 | 386 → 2059 | 114 | 0 | 11 | \$24,208 | whole run | resumed an existing save |
| 2 | 2059 → 2750 | 177 | 0 | 21 | \$47,934 | whole run | reputation dipped to 4.88; 1 charger bought |
| 3 | 2750 → 3613 | 251 | 0 | 27 | \$75,257 | whole run | 2 chargers bought |
| 4 | 3613 → 4459 | 331 | 0 | 32 | \$107,458 | whole run | reputation 4.96 |
| 5 | 4459 → 5295 | 416 | 0 | 37 | \$157,937 | whole run | 65 `sell_car` answers dropped by the fleet-target guard |
| 6 | 0 → 8395 | 841 | 0 | 73 | \$376,667 | cycles 1–393 only | free-tier quota hit at cycle 394 (429), planner alone after; 3 chargers, 3 tiers, 8 vehicles, 9 reassignments, 3 tows |

Zero late deliveries in every run; the loss is always expiries.

### What run 6 measured

Run 6 is the first with the 2026-11-25 fixes (game-over handling, late-order
reassignment, idle cars parking at a depot) and the first from tick 0 on a full
ladder. Because Jev died at cycle 394, it reads as two experiments in one. It also
predates the rule that a Jev outage stops the run, which is why it kept playing:

| | ticks | expiries | per 100 ticks |
|---|---|---|---|
| Jev in the loop (cycles 1–393) | 3439 | 25 | 0.73 |
| deterministic planner alone (394–974) | 4956 | 48 | 0.97 |

The planner alone expires about a third more often per tick than the same
player with Jev answering. Everything still delivered on time — the deterministic
layer owns feasibility, so a Jev outage costs orders, never lateness.

Other things run 6 exercised:

- 9 orders were reassigned from a car that had gone late to one that could still
  make the deadline (`reassign.go`). Before that pass existed, those 9 were
  late deliveries or expiries.
- Idle cars parked on depot tiles for free charging instead of standing on
  paid standalone chargers. Active economy now applies configured parked wages.
- `runOver`/`endReason` are read on every snapshot. They never fired: the engine
  has no bankruptcy trigger yet (`EndBankrupt` has no caller), so a STANDARD run
  cannot end except by retiring.

## Charging, depots and chargers

The three numbers that decide a charging stop come from `cityConfig`, and the one
that used to be missing comes from the snapshot:

| fact | source | used for |
|---|---|---|
| depot rate + price (`depot_rate`, `depot_price_per_tick`) | cityConfig | charge time and cost at the depot (0 price = free) |
| depot **bays** (`Delivery_PointView.chargeSlots`) | snapshot | shared rate: the engine charges at most N cars per depot tick, so 9 cars at 8 bays fill at 8/9 of the rate |
| charger rate + price (`charger_rate`, `charger_price_per_tick`) | cityConfig | charge time and cost away from the depot |
| class `step_cost` (`car_classes`) | cityConfig | battery per tile: the planner scales every leg by it (van 2, truck 3 on the shipped maps) |
| infrastructure prices, limits and kinds | snapshot `infrastructure` | candidate kinds; authoritative build quotes determine actual price and validity |

`chargeSlots` is the live value: the shipped São Paulo map authors 4 bays and the
`upgrade_depot` tier raises it to 8, which `cityConfig` alone would not show (it
reports the authored 4). Idle cars park on the depot, whose energy is cheaper
and faster than a charger's but no longer free.
With economy active, parking uses the configured wage share; it does not
guarantee zero costs. Maintenance grows with mileage and bills on moved days;
extra depots and purchased chargers incur configured monthly rent.
Snapshots expose nullable economy estimates, runway, billing tick and per-car
costs/odometer/sale quotes; `operationsPaid` tracks operating spending.
Sales use server quotes with configured aging, never a fixed percentage.
Orders include `readyTick` for kitchen preparation.

A charger is offered to Jev only when it is worth one:

- it makes at least one currently unservable order **deliverable**, or
- it saves at least `chargerMinSteps` (12) **steps** of detour across the map's
  kitchens and customers.

Steps, not squared distance: one step is one tick and one unit of battery, so
"cuts 30 steps" is a number a reader can price against a $350 delivery, while a
sum of squared distances is not. On the tier-6 map with eleven chargers already
placed, the best remaining spot saves 11 steps — just under the bar — so the
question stops being asked instead of costing four options every cycle. Walk
`-log-level debug` and the `charger offer:` line states the counts and the bar.

Infrastructure uses the `build` choice and `deliveryBuild(kind, x, y, ownerToken)`,
with `CHARGER`, `ROAD`, `BRIDGE`, `DEPOT`, and `CHARGING_HUB` kinds. The
player offers only server-quoted valid, affordable options, and sends session
credentials only through the game client, never to Jev. Charger candidates retain
the range/detour benefit threshold above; other kinds are considered near current
kitchens and customers. Quotes are refreshed immediately before execution, because
an earlier vehicle or tier purchase can change affordability. City charging config
contains rates and usage prices only, not infrastructure purchase prices or caps.


## Known gaps

- **Routing still ignores price.** Charging cost is stated in the state text and
  in the charger question, but a route never compares a near paid charger with a
  cheaper depot detour, and assignment picks the earliest arrival without
  pricing the energy it burns (`assignQuote` exists for that); operating
  estimates, `cargo` and `deadlineTick` are not part of the routing arithmetic
  either.
- **One depot.** `-depot` is a single id used for every purchase and for the
  `Depot()` fallback; multi-depot cities would need a per-purchase choice.
- **The free tier runs out.** `jev-1.13-free` answers 429
  `FreeUsageLimitError` once its quota is spent, and that now ends the run (see
  Run). Use a paid model, or resume once quota resets; the session is left paused
  and saved.
- **`-until` is the only exact stop condition.** A run interrupted by Ctrl-C
  stops wherever it was; resume with the same command and it continues.
