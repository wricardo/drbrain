# mazes_llm — a chat-model player for the mazes game

One live mazes session on the drbrain unified GraphQL endpoint, played by a chat
model on OpenCode Go (`deepseek-v4.1-flash` by default). The model makes every
decision; code computes facts and executes. Own Go module
(`module mazesllmplayer`, stdlib only), outside the root module.

## Who decides what

| | decided by |
|---|---|
| which target to pursue on this level (F, a loose key, U, D or a portal) | the model |
| when to leave a level, which stair or portal to take | the model |
| what to do at a dead end and when to restart | the model |
| what to remember between turns (its notebook) | the model |
| the shortest walk-only route to the chosen entity | code (mechanics) |
| fog memory, glyph rendering, step counts, tried/landing facts | code (facts) |
| whether an action is legal | the game engine; refusals are fed back verbatim |

The harness never chooses a target, adds an action or fixes a plan. `goto`
walks to the named entity on the current level and stops: a stair or portal is
a destination, never a through-route, so no effect is ever chained.

Keys and doors are facts the harness handles: it reads `state.keysHeld` and
`map.keys`/`map.doors`, treats a shut door as a wall and an open one as floor in
its in-level search, lists a loose key as a target (`key a(1,4)`) until it is
held, carries the key mask so a route may collect a key and then pass the door it
opens, and reports `lastEvent.collectedKey` back to the model.

## Turn loop

1. Read the session. The server sends only the level you stand on; the harness
   remembers every level seen and renders all of them.
2. Render the turn: goal, rules, current and known levels, every reachable
   target with steps / tried count / landing facts, recent moves, the results
   of the last plan, the model's notebook and its last six turns.
   The render lists the held keys, the letters the tower uses, every lock on the
   level with its state, and every loose key as a target.
3. Ask the model for one strict-JSON plan:
   `read`, up to 8 `actions`, `note`.
   Actions: `{"kind":"goto","target":"U(1,3)"}`, `{"kind":"step","dir":"RIGHT"}`,
   `{"kind":"reset"}`.
4. Execute in order. Execution stops early on a level change, a win/loss, a
   reset, or the first refused action; the rest is reported as not reached.
5. Feed the outcomes into the next turn. An empty plan means the model is done.

## Usage

```bash
cd exp_players/mazes_llm

PLAY_ID=... PLAY_TOKEN=... ./mazesllmplayer -turns 40
# or
./mazesllmplayer -id ... -token ... -model deepseek-v4.1-flash -turns 40
```

Flags: `-url` (default `http://127.0.0.1:8181/graphql`), `-model`, `-effort`
(`low`/`high`/`max`), `-turns`, `-name`, `-log-level debug|info|error`,
`-dry-run` (one plan, no mutation).

Credentials come from `.env` or the environment: `OPENCODEGO_KEY` or
`OPENCODE_API_KEY`. Optional: `LLM_CHAT_URL`, `LLM_TIMEOUT_SECONDS`,
`LLM_RETRIES`.

## Failure policy

- A provider error is retried (429/5xx/transport) up to `LLM_RETRIES`, then the
  run stops non-zero and leaves the session where it was.
- A reply that is not one valid plan rejects the turn: the run stops rather
  than executing half a plan.
- There is no planner-only mode; a run without the model measures a different
  player.

## Tests

```bash
go test ./...
```

- `plan_test.go`: the action schema, parsing, all-or-nothing validation.
- `exec_test.go`: goto walks and stops on the finish, unknown targets are
  refused with the offered list, reset starts a new attempt, one turn of the
  loop executes against a fake GraphQL server and a fake model.
- `state_test.go`: target listing, walk-only routing, no portal chaining,
  tried targets, dead-end landings, state rendering.
