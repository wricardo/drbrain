# mazes_jev — a Jev player for the mazes game

One live mazes session on the drbrain unified GraphQL endpoint, played by Jev
(TypeSafe System One). On every step the player reads the fogged level view,
remembers it, and asks Jev one typed choice question: which legal step to take.
Jev decides every move: where to walk, when to climb, when to use a portal,
whether to descend, and whether to play again after the run ends. The code
around it only builds facts (glyphs, stairs, portal twins, step counts inside a
level) and executes the answer; there is no solver or pathfinder choosing a
route behind Jev's back.

| decision | made by |
|---|---|
| which target to pursue on this level (F, a loose key, U, D or a portal) | Jev |
| whether to restart after the run ends | Jev |
| walking the shortest in-level route to that target | code (mechanics) |
| level memory, glyph rendering, step counts | code (facts) |
| executing each move and reading the result | code (mechanics) |

The script never routes through an entity: a portal, U or D is a destination
only. It walks up to the chosen tile and stops; the effect happens once, and
Jev is asked for the next target. No portal chaining, no multi-entity plan.

### Keys and doors

A door (A, B, C) is a wall until the run holds its key (a, b, c); a key is
collected by stepping on it and opens every matching door, on any level, for
the rest of the run. The harness:

- reads `state.keysHeld` and `map.keys`/`map.doors` and prints them, so Jev
  knows what it holds and that the tower has locks at all;
- treats a shut door as a wall in the in-level search, and an open one as floor;
- lists a loose key as a target (`key a(1,4)`) unless the run already holds it;
- carries the key mask through the search, so a route may step on a key and then
  pass the door that key opens, exactly as the engine allows;
- reports `lastEvent.collectedKey` in the recent-moves block.

## Fog rules this player respects

- The server sends only the level the player stands on (`view`). Other levels,
  the finish position and portal twins are never requested ahead of time.
- The player remembers each level once seen, so a level stays usable after
  climbing away from it. That memory is process-local; nothing is written to
  disk and a new process starts blind.
- Distances in the state are BFS step counts inside one level, portals included
  as edges. They are facts, not a plan: the state never marks a preferred step.
- Jev picks a target per level (a `target` choice); the script walks the
  shortest walk-only route to that entity and stops on it. Then Jev is asked
  again, so the level sequence is Jev's: F, an untried U, a portal, or a D to
  reach a lower level. Stairs/portals already entered are reported as tried: a
  stair taken before has not moved the player past that level.

## Usage

A session id and its owner token are required. Create the session first:

```graphql
mutation { mazes { createSession(mapID: "first_steps") { ownerToken session { id } } } }
```

```bash
cd exp_players/mazes_jev

PLAY_ID=... PLAY_TOKEN=... ./mazesjevplayer -max-moves 0
# or
./mazesjevplayer -id ... -token ... -name "jev · tower run"
```

Flags: `-url` (default `http://127.0.0.1:8181/graphql`), `-model`,
`-fallback`, `-max-moves` (per attempt, 0 = the map's limit), `-retries`
(-1 = keep asking Jev to restart), `-log-level debug|info|error`, `-dry-run`
(one decision, no mutation).

Credentials come from `.env` or the environment: `OPENCODEGO_KEY`,
`OPENCODE_API_KEY` or `TYPESAFE_API_KEY`. `jev-1.13-free` is the default; a key
that lacks it falls back once to `jev-1.14` with a log line.

## Output and failure policy

- `info`: the question asked, Jev's answer, the move it caused, and the
  attempt/restart summary.
- `debug`: the full state text Jev reads, including every offered option.
- A provider error or an answer that is not one of the offered directions stops
  the process non-zero; the session is left where it was. There is no
  planner-only mode: a run without the decision maker measures a different
  player.

## Tests

```bash
go test ./...
```

`state_test.go` covers target listing, walk-only routing to an entity, the
no-chaining rule, tried targets and state rendering; `decide_test.go` covers
target answer mapping, unlisted/missing answers and restart; `exec_test.go`
covers the restart policy.
