# delivery_llm — a chat-model operator for the delivery game

A player for the drbrain delivery game in which a chat model on OpenCode Go
(`deepseek-v4.1-flash` by default) makes every business decision, and code
does only arithmetic and mechanics. Own Go module (`module llmplayer`, stdlib
only), outside the root module's build and test patterns.

## Who decides what

| | decided by |
|---|---|
| which car serves which order, moving an order to another car, releasing or declining one | the model |
| buying and selling vehicles, building chargers, roads, bridges, depots and charging hubs, buying a tier licence | the model |
| winning back a churned customer, accepting a monthly contract offer, retiring the run | the model |
| buying the route-planner and autopilot licences, switching cars to engine auto-run / drive-to, transferring cargo at depots | the model |
| how long to let the clock run and which events wake it early | the model |
| what to remember between turns (a notebook it writes) | the model |
| routes and charging stops for the orders a car holds | code (mechanics) |
| parking a car with no orders on a depot | code (mechanics) |
| towing a car with no charge tile within its battery | code (mechanics) |

The tow test is reachability, not "battery is zero": a car with a few battery
beside a charger another car occupies can enter nothing — a standalone charger
holds one car and routing treats an occupied tile as merely expensive — so it
would idle there for the rest of the run. Depots hold any number of cars.
| whether an action is legal | the game engine; refusals are fed back verbatim |

The planner is a calculator. For every open order it prices each car and a
freshly bought car of each class (delivery ETA, charging stops, whether it
beats the deadline, which of the car's orders it would make late, and the extra
battery the car would burn with its cost at the city's cheapest energy price),
for every car the ETA of each order on its tour, and for charger tiles what they would
unlock and save. It recommends nothing and filters nothing except what the
engine can route. Charger tiles are routing hints, not legality or price
quotes. Plans use `build: [{"kind":"ROAD","x":3,"y":4}]` (or `[]`), with
`CHARGER`, `ROAD`, `BRIDGE`, `DEPOT`, and `CHARGING_HUB` kinds. Every build
uses the authoritative `delivery.buildQuote` before `deliveryBuild`; failures
are reported without falling back to another action. Prices and limits come
from canonical infrastructure state/config, never obsolete charging purchase
fields.

Estimates apply current `pressure.curves.deadline_slack` to the delivery leg
and `orders.deadhead_slack` to the approach leg (the curve on both when it is
unset), route minimums, remaining kitchen preparation, and the order kind's
`deadline_mult` on the first assignment. The deadline only extends; subsequent
assignments keep it. Battery is planned per class: each leg costs the class
`step_cost` per tile, and depots as well as chargers bill for energy.
Kind `pay_mult` is already included in the server reward. Quantities use each
eligible kind's `min_size` through the pressure-evaluated `size_by_p` ceiling
(or `max_size` when the curve is absent), never fixed fleet-size categories.

Specialized orders are carried through the live snapshot and estimates.
Scheduled work keeps its absolute promised deadline and routes wait for
`readyTick` instead of driving away before pickup. Cold cargo is routed
without intervening pickups; delivery on `spoilTick` is safe, strictly later
arrival spoils. Structured timing distinguishes that inclusive cargo boundary
from the delivery promise. Missing cold-duration configuration is explicitly
unknown, not assumed safe.

Each batch is one menu/action entry with all uncollected members, total
reserved capacity, and per-member delivery estimates. Assignment and release
use one representative order ID; collected/completed members bind the batch
to its existing car. Live batch progress and modifier descriptions/stacks are
included in each turn. Express late-premium loss and VIP eligibility and
satisfaction terms are explained using the city's specialized kind config.

## One turn

```mermaid
flowchart LR
  S[snapshot + events] --> M[planner prices options]
  M --> P[prompt: cached rules+city, turn text]
  P --> L[model: one JSON plan]
  L --> X[execute: sell, tier, buy, charger, unassign, assign]
  X --> D[mechanics: tow, route, park]
  D --> W[clock runs in slices until wake tick or subscribed event]
  W --> S
```

- One request per turn to `https://opencode.ai/inference/go/openai/v1/chat/completions`
  (`LLM_CHAT_URL` overrides it), with the clock paused, so latency costs no
  game time.
- **System message** (stable for the session, so the provider can cache it):
  the rules, the plan contract, and the static city from `delivery.cityConfig`
  — pay, late and expiry terms, reward bases, class wages/maintenance/aging, tow fees,
  charging rates, vehicle classes, depots, kitchens with their menus, every
  customer on revealed ground with what it orders and how often, and the tier
  ladder. It changes only when a tier reveals new ground.
- **User message** (the turn): ledger and the two newest accounting months by
  category, the order rate recently and over the run, a digest of the event
  feed since the last turn, the results of the last turn's actions (engine
  refusals verbatim), the model's notebook, its last 6 turns with their
  outcomes, the fleet (position, battery, boxes, depot/charger, lifetime net
  per car, resale value, open charging bill, last refused move, tour with ETA
  per order), up to 20 waiting orders with the 4 best car estimates and a new
  car of each class, assigned-not-picked-up orders with their current car and
  alternatives, charger tiles, live disruptions and announced forecasts, vehicle
  availability and the next tier.
- **Reply**: a strict `json_schema` plan whose enums are this turn's ids:
  `read`, `assign [{order, car}]` (car may be `new_<class>`, the car this
  turn's purchase of that class creates), `unassign`, `decline` (triage: a
  batch settles once, ID-by-group), `buy`, `sell`, `build [{kind,x,y}]`,
  `buy_license` (`ROUTE_PLANNER`, `AUTOPILOT`), `transfer`
  `[{order,car}]` for carried cargo at one depot, `auto_run [{car,enabled}]`,
  `drive_to [{car,x,y}]`, `win_back` (churned customer ids), `accept_contract`
  (offer ids inside their window), `wake_in_ticks`
  (5–120 from a fixed list), `wake_on` (`new_order`, `delivery`, `expiry`,
  `car_free`, `low_battery`, `late_risk`, `closure`, `tier`, `contract`,
  `churn`, `bankruptcy`), `notebook` (≤ 800 characters). A field with
  nothing to name this turn is left out of the schema. An action naming an id
  that is not valid is dropped and reported; the rest of the plan stands.
- **Waiting**: the clock runs in `-slice`-tick steps. Between steps it is
  paused while the mechanics keep routes going (charging stops, refused moves)
  and the waker checks the feed and the fleet. A towed or stranded car always
  wakes the model.

Headers: `x-opencode-session: ses_drbrain_delivery_llm_<session id>` (stable
per play session, for routing and prompt caching) and
`User-Agent: drbrain-llmplayer/2.0`. The logged cost is
`usage.opencode.list_cost`.

### GraphQL data the player reads, and what it leaves out

| read every turn | why |
|---|---|
| `session` cars, open orders, classes, tiers, active disruptions and forecast, city | the state decisions act on |
| `ledger` counters including `operationsPaid`, `reputation`, `onTimeStreak` | money and aggregate reputation (display-only) |
| `ledger.months(limit: 2)` | where money comes from and goes, by category |
| `ledger.cars` (lifetime per-car net), car `resaleValue`, `chargeDue` | sell decisions |
| `customers` (satisfaction, churn), `contractOffers`, `activeContracts` | triage, win-back, contract decisions |
| `events(sinceTick)` minus moves, pickups and spawns | what happened while asleep; wake triggers |
| `cityConfig` once | static economy and demand for the cached prefix |

`economy` is nullable: when inactive, no operating estimates are invented.
When active it supplies daily/monthly estimates, nullable runway, next billing
tick and per-car wages, maintenance, odometer and sale quotes. Depot parking
uses the configured wage share, not universally free holding; maintenance
grows with mileage and bills on moved days. Extra depots and purchased chargers
incur configured monthly rent. Sales use server quotes with configured aging,
not a global fixed percentage. Orders request `readyTick` for preparation.

The snapshot also carries `kind`, `mode`, `score`, nullable `finalScore`,
`creditLimit`, `interestDueEstimate`, `bankruptcyRisk`, `licenses`, `pressure`,
and car `stops { x y }` / `autoRun`. The engine dispatcher is retired: assignment
is always the model's decision, and auto-run only drives the work the model
assigned. With the autopilot licence owned, assigning to a car that is not
already driving turns auto-run on, so a plan does not need a separate `auto_run`
answer for every assignment; a car already driving is left alone. Standard-mode unlocked credit
permits debt and monthly interest; bankruptcy is checked at month boundaries.
Relaxed runs have neither interest nor bankruptcy. Runway measures cash, not
spendable credit. Optional credit, automation and procedural config
blocks are shown only when provided; missing config never means a free licence
or a known budget.

Automation is a decision, not a hard-coded policy. The model may buy the
`ROUTE_PLANNER` (drive-to) and `AUTOPILOT` (auto-run) licences, the second requiring the first (daily fees are billed while owned), switch individual
cars between manual planning and engine `autoRun`, and send a car to an
engine-planned destination. Assignment is never automated: the model picks every
order/car pairing itself, and no rule engine can take that decision away, so
auto-run only ever drives work the model assigned. Once the licence is owned,
**assigning to a car that is not already auto-running turns auto-run on for it**
(the server pairs "assign" with "go collect it"); the model sends
`auto_run false` to reclaim that car for manual planning. Cars on `autoRun` or
with engine `stops` are driven by the engine and the manual planner leaves them
alone; towing or a manual move cancels a car's automation server-side.
Procedural tiers extend the authored ladder; current geometry, customers and
kitchens always come from the session snapshot.

Open orders include their `district` and `payMultiplier`; payout quotes use that
order's district multiplier, not the aggregate reputation score. Before district
reputation is unlocked, each order's multiplier is 1.

Left out: finished order history and `cashEntries` rows (the month report
and per-car totals carry them in a few lines), `tickSnapshots`,
`metricHistory`, `tickDurations` (replay and cross-session analytics), the
glyph map and `carView` windows (the planner turns geometry into ETAs; a model
reads coordinates better than a 40x40 grid), `deliveriesByItem`.

DeepSeek V4.1 Flash is a restricted Go model: a workspace owner must select
**Global** under **Settings › Privacy › Regions**, otherwise the provider
rejects the request and the run stops on the first turn.

## Run

```bash
cd exp_players/delivery_llm
go build -o llmplayer .

# new session on a random published city, random seed
./llmplayer -turns 300 -until 10000

# new session on a chosen city and seed
./llmplayer -city saopaulo -seed 10000 -until 10000

# resume an existing session
PLAY_ID=<session id> PLAY_TOKEN=<owner token> ./llmplayer -until 10000
```

Without `PLAY_ID`/`PLAY_TOKEN` the player calls `deliveryCreateSession` on
`-city` (default: a random `PUBLISHED` city) with `-seed` (default: random)
and logs the `PLAY_ID=… PLAY_TOKEN=…` pair to resume it — the owner token is
shown only once. Passing only one of id/token, or `-city`/`-seed` with an id,
is an error.

| flag | default | meaning |
|---|---|---|
| `-id`, `-token` | `PLAY_ID`, `PLAY_TOKEN` | session and owner token; both empty = create a new session |
| `-city` | `PLAY_CITY` or random | city for a new session (published cities only) |
| `-seed` | `0` = random | seed for a new session |
| `-name` | `PLAY_NAME`; new sessions `llm · <model> · HHMMSS` | session display name |
| `-url` | `PLAY_URL` or `http://127.0.0.1:8181/graphql` | GraphQL endpoint |
| `-depot` | `PLAY_DEPOT` or `d_main` | depot used for purchases |
| `-model` | `LLM_MODEL` or `deepseek-v4.1-flash` | OpenCode Go chat model id |
| `-effort` | `LLM_EFFORT` or `low` | `reasoning_effort` (`low`, `high`, `max`); `""` = provider default |
| `-turns` | `12` | decision turns (one model call each) |
| `-slice` | `5` | ticks between wake checks and route upkeep while the clock runs |
| `-until` | `0` | stop once the session reaches this tick; 0 = stop after `-turns` |
| `-speed` | `4` | clock speed while advancing |
| `-log-level` | `LOG_LEVEL` or `info` | `debug` adds the full turn prompt and routing; `error` only failures |
| `-dry-run` | off | build the prompt, ask the model, print system, user and reply; change nothing |
| `-check` | off | with `-id`/`-token`: read the session, decode the city config, plan the menu and render both prompts, then exit; no model call, no mutation |

The API key comes from `OPENCODEGO_KEY` or `OPENCODE_API_KEY`, read from `.env`
in the working directory, `exp_players/delivery_llm/.env` from the repo root, or
next to the binary. `.env` is gitignored; never commit it.

`LLM_TIMEOUT_SECONDS` (default 300) is the wall clock one request may take, and
`LLM_RETRIES` (default 2) how many extra attempts a turn gets after a timeout, a
429/5xx or a reply that does not decode. A model the account cannot call, a bad
key or an empty balance is not retried. A reasoning-heavy free model can take
minutes per turn, so these matter on long runs.

Ctrl-C pauses and saves the session before exiting. The model is required: a
failed call (no quota, 429, network, rejected model, undecodable reply) pauses
and saves the session, logs `ERROR turn N: llm unavailable, stopping: …` and
exits 1. Resume with the same `-until`.

## Output

`info` prints, per turn, the plan summary with token counts (cached and
reasoning included) and cost, the model's `read`, each action's result, and
why and when the clock stopped; the last lines are the final ledger and
`llm calls this run: N, list cost $X`. `debug` adds the full turn prompt and
the harness's routing. Errors go to stderr.

## History

Until 2026-11-25 this player was a copy of [`delivery_jev`](../delivery_jev/README.md):
a fixed set of typed questions (stance, fleet target, buy class, take order
yes/no, …) answered independently, with the planner choosing the car for each
order, re-assigning late orders and overriding tier purchases. Runs from
before that date are not comparable with this design.
