# tesla_jev — a Jev player for the tesla game

One live tesla session on the drbrain unified GraphQL endpoint, played by Jev
(TypeSafe System One). Jev **picks a destination**: a park to collect, a charger
to refill at, or an unexplored edge to probe. The code then drives the shortest
route to that already-seen cell, one engine step at a time, and refuses to step
when the battery would empty away from a charger. Routes never cross unknown
ground.

Fog only. The player requires a fog session: the full grid is never requested
(the grid password is not used), so map knowledge comes only from the nearby
window revealed as the car drives. A non-fog session is refused.

| decision | made by |
|---|---|
| which park to collect next, when to charge and where, which edge to explore, whether to restart after a loss | Jev (typed `choice`/`noul` questions) |
| the route to the chosen cell, which steps it contains, when to stop early | code (directed BFS over the seen map) |
| which cells exist to choose from | code (seen parks, useful seen chargers, seen unexplored edges, deepest route-safe first) |
| legality, battery simulation, executing the move | code (engine rules) |

There is no chat and no persistent state: each call is a fresh typed question
about the current state, and the explored map lives only in the process.

## Usage

A session id and its owner token are required:

```bash
cd exp_players/tesla_jev

PLAY_ID=cd50 PLAY_TOKEN=... ./telsajevplayer -model jev-1.14
```

Create a fog session first (GraphQL, unified endpoint):

```graphql
mutation {
  tesla {
    createSession(mapName: "Classic Layout", fogEnabled: true, fogRadius: 1, moveDelayMs: 0) {
      id
      ownerToken
    }
  }
}
```

Flags / environment:

| flag | env | default | meaning |
|---|---|---|---|
| `-id` | `PLAY_ID` | — | session id (required) |
| `-token` | `PLAY_TOKEN` | — | owner token (required) |
| `-url` | `PLAY_URL` | `http://127.0.0.1:8181/graphql` | unified GraphQL endpoint |
| `-model` | — | `jev-1.13-free` | Jev model id |
| `-fallback` | — | `jev-1.14` | used once if the provider rejects `-model` |
| `-name` | `PLAY_NAME` | — | rename the session before playing |
| `-max-moves` | — | `0` | stop after N moves in one attempt (0 = engine decides) |
| `-retries` | — | `-1` | maximum restarts after a lost run; `-1` keeps trying, `0` stops at the first loss |
| `-log-level` | `LOG_LEVEL` | `info` | `debug` also prints the state Jev reads and every route step |
| `-dry-run` | — | false | one Jev destination decision, print it, make no change |

Credentials come from `.env` (gitignored) or the environment:
`OPENCODEGO_KEY`, `OPENCODE_API_KEY` or `TYPESAFE_API_KEY`.

A **victory is terminal**: the player logs it and stops without asking, because
restarting would discard the win. A lost or boxed-in run asks Jev `again`; by
default the player keeps trying, and each restart keeps the explored map (only
the driven trail is cleared). `-retries` bounds that.

A provider error (including a free-tier 429) stops the process with a non-zero
exit; the session stays wherever it was.

## How a decision works

```mermaid
flowchart LR
  A[read fog window] --> B[merge into in-process map]
  B --> C[list seen destinations]
  C --> D["1 Jev call: 'target' choice"]
  D --> E[shortest known route]
  E --> F[drive step by step, stop before stranding]
  F --> G{game over?}
  G -- no --> A
  G -- won --> H[stop]
  G -- lost --> I["1 Jev call: 'again'"]
  I -- yes --> J[reset, keep map] --> A
  I -- no --> H
```

**One Jev call per destination**, not per step. A destination usually covers
several steps; a run typically needs tens of calls, not hundreds.

### What Jev sees

One state text per destination decision, then a `target` choice whose options
are `"x,y"` keys of the seen cells the code can reach:

```
DESTINATIONS (seen cells only; pick the coordinate to drive to next)
  park p3 at (12,4): 5 steps; charger 4 steps after it; need 9 of 14 battery (feasible)
  park p7 at (2,11): 18 steps; charger 3 steps after it; need 21 of 14 battery (NOT feasible now)
  charger at (9,7): 6 steps; entering refills the battery to max
  unexplored edge at (13,9): 4 steps; reveals up to 3 unknown cells
```

The state also carries the rules, car position/battery, moves used vs the
engine cap, coverage of the known grid, an ASCII map of everything explored
(`@` car, `p`/`P` parks, `C`/`H` chargers, `~` water, `#` walls/edge, `?`
unknown, `+` driven road), known one-way cells, nearest park/charger/edge
distances, the battery budget, and the last few moves. It states facts, never a
preference.

### Driving the route

- The route is the shortest directed BFS path over cells the car has **already
  seen**, so one-way rules are respected and no step crosses unknown ground.
- The player stops before a step that would leave 0 battery away from a
  charger, then asks Jev again from there.
- A route that passes a charger refills on entry; that is the engine's rule,
  simulated in the same step loop.
- Every step goes through the real `move` mutation; a rejected step is treated
  as an error, not silently retried.

## Files

| file | role |
|---|---|
| `main.go` | flags, endpoint, model, signal handling |
| `graphql.go` | session/move/reset/rename over the unified `/graphql` |
| `model.go` | GraphQL snapshot types and cell helpers |
| `map.go` | explored map merge, render, directed BFS, path search |
| `state.go` | destination list and the state text |
| `decide.go` | the two typed Jev questions (`target`, `again`) |
| `exec.go` | decision loop, route driving, run-end handling |
| `jev.go` | Jev client (typed questions, `.env`, usage) |
| `log.go` | leveled output |

## Observed runs

All runs used fog radius 1 and `moveDelayMs: 0`.

Move-by-move era (before destinations), `jev-1.13-free` / `jev-1.14`:

| map | mode | moves | parks | result |
|---|---|---|---|---|
| Easy Mode | per-move | 30 | 0/4 | max-moves stop |
| Circuit Track Easy | per-move | 41 | 4/7 | stranded |
| Classic Layout | per-move, free | 451 | 2/10 | engine move cap, then quota |
| Classic Layout | per-move, 1.14 | 450 + 166 | 9/10 + **10/10** | cap, then **victory** in the second attempt with the full map known |

Destination mode (this design), `jev-1.14`, Classic Layout:

| session | process | Jev calls | winning attempt | result |
|---|---|---|---|---|
| `cd50` | 5 restarts, then win | **140** (including 5 `again` questions) | 130 moves | **10/10 parks, victory, stopped at once** |
| `70a0` (fresh) | 8 restarts, then win | **153** (including 8 `again` questions) | 216 moves | **10/10 parks, victory, stopped at once** |

Every destination was decided by Jev; the code drove the routes. One call now
covers several moves (a 9-step park run was one decision), and the total calls
for the whole process stayed at 140 instead of one per move.

## Campaign: every shipped map

Played one map at a time, fresh fog session each time, `jev-1.14`, fog radius 1.
**23 of 26 published maps won.**

| result | maps |
|---|---|
| won | Easy Mode, Easy Mode - Trapped Park, Suburban Easy, Garden Path Easy, Highway Cruise, One Way City, Coastal Crossing, Classic Layout, Downtown Grid, Harbor Hop, Sarah's Circuit, Bayou Braids, Caldera Circuit, Metro Ring, Strategic Maze, Strategic, Island Chain, Everglades Fork, Switchback Ridge, Peninsula Loop, Hub Maze, Keys Run |
| not won | Circuit Track Easy (ceiling 161/196 cells, best 6/7 parks), Medium Island (ceiling 118/196) |
| not playable | Local 50x50 Labyrinth — the server refuses to create it (`too complex to verify winnability`) |
| won after fixes | Century City (100×100): the campaign run stalled at 1,407 known cells because resets marooned the car at home. With charger waypoints, per-sector exploration and the last-park exception it won: 5/5 parks, 318 moves in the winning attempt, 3,371 Jev calls, 563 resets, ~104 minutes |

## Known gaps

- **Curated destinations.** Jev chooses among seen parks, useful seen chargers
  (a refill at ≤ half battery, or a waypoint that moves closer to the unexplored
  frontier), and seen unexplored edges, listed deepest-route-safe first. It
  cannot name an arbitrary seen coordinate, because a typed choice needs a
  finite option list. Charger waypoints are what let a reset leave home: without
  them, a map whose frontier is more than one battery leg away maroons the car.
- **Transient failures are retried.** A brief `session not found` from a dev
  server reload, a dropped GraphQL connection, and a provider connection
  reset/5xx are retried (3–4 attempts with backoff). A real 4xx/auth error still
  stops the run.
- **Battery traps are filtered, with one deliberate exception.** A destination
  is offered only when its route can be driven without stranding. A known park
  is dropped unless the simulated return route reaches a charger; unexplored
  edges stay available with a `CANNOT return` warning, because fog may hide a
  charger next to the destination and refusing to look would leave the map
  forever unknown. When nothing at all is survivable, the player asks Jev about
  restarting instead of driving a doomed route.
- **Only seen ground.** A route can never cross an unknown cell, so a
  destination behind unexplored fog is unreachable until an edge probe reveals
  it. That is deliberate: the map is never assumed.
- **Memory is in-process only, by design.** Restarts inside one process keep the
  explored map; nothing is written to disk, so a new process starts blind.
