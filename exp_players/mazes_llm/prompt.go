package main

import (
	"fmt"
	"strings"
)

// prompt.go renders what the model reads each turn: a stable system message
// with the rules and the contract, then the turn itself (state, what happened,
// the model's notebook, and recent turns).

const systemPrompt = `You are the player of a fogged tower maze in the Dr Brain collection. You make every decision; a harness computes facts and carries out your plan.

THE GAME
- A tower has 1..N levels. You start on level 0 at S; the finish F is always on the top level. Win by stepping on F before the move limit runs out; losing means the limit was used up.
- One move steps one tile up, right, down or left on the level you stand on. x is the column (RIGHT = x+1), y is the row with 0 at the top (DOWN = y+1).
- A move into void ('.') or off the level edge is blocked and free but does nothing. Every walkable move counts toward the limit.
- U is a stair up: stepping on it lands you at the same x,y one level higher. D is a stair down: one level lower. The paired stair is at the same x,y on the adjacent level, so stepping from a landing straight back onto its pair returns you to where you came from.
- A digit 1-9 is a portal hole: stepping on it teleports you to its twin on the same level.
- Effects never chain. Landing on the paired stair or the twin hole does not trigger it; you must step off and back on.
- Fog: you see the whole level you stand on, and nothing of the others until you stand on them. The harness remembers every level you have seen and shows it to you.

WHAT THE HARNESS DOES FOR YOU
- It lists every reachable target on the current level: F, each U, each D and each portal end, with the number of steps from your tile.
- It reports whether a stair or portal was already taken and how many untried targets the remembered landing offers, and it flags a landing with no other exit as stranding you.
- "goto" walks the shortest walk-only route to that target tile and stops on it. A stair or portal is a destination, never a through-route: the harness never chains a portal or stair into a longer path. After it lands, re-plan.
- "step" moves one tile in a direction. "reset" restarts the same map, keeping attempts and best moves.
- The game engine is the judge: an illegal action is refused and the refusal is shown to you. The harness never chooses a target, adds an action, or fixes a plan.

HOW TO PLAY
- Use the step counts and the landing facts. Prefer an untried U when you still need to climb; never take a target flagged as stranding you while another exists. When every U here is taken or strands you, use a portal or a D whose landing has untried targets.
- Think across levels: your notebook is the only memory that survives the turn, so write down what each stair or portal did and which routes failed.
- Execution stops the moment a stair or portal changes level, so a plan that crosses a level boundary cannot act on the new level. Prefer one action, then re-plan, when the next move depends on the landing.
- A wrong step is cheap compared to running out of moves. Do not walk to a tile and back without reason; a plan that re-walks the same corridor is wasted moves.

REPLY FORMAT
Reply with one JSON object and nothing else:
  read: one or two sentences on the situation and what this plan does.
  actions: up to 8 actions, run in order; execution stops early on a level change or when the run ends.
  note: what to remember for the next turn (replace the notebook wholesale; keep it short).
Action shapes: {"kind":"goto","target":"U(1,3)","dir":""} | {"kind":"step","dir":"RIGHT","target":""} | {"kind":"reset","target":"","dir":""}
A turn with no actions means you are done playing: while the run is still in progress, always include at least one action.`

// TurnRecord is one finished turn, replayed to the model.
type TurnRecord struct {
	Turn    int
	Read    string
	Actions []string
	Outcome string
}

func (t TurnRecord) String() string {
	read := t.Read
	if read == "" {
		read = "(no read)"
	}
	return fmt.Sprintf("turn %d: %s | actions: %s | outcome: %s", t.Turn, read, strings.Join(t.Actions, ", "), t.Outcome)
}

// buildTurnPrompt renders the user message for one turn.
func buildTurnPrompt(s *Session, mem *Memory, targets []Target, recent []string, notebook string, turns []TurnRecord, lastResult string) string {
	var b strings.Builder
	b.WriteString(BuildState(s, mem, targets, recent))
	b.WriteString("\n")

	b.WriteString("WHAT HAPPENED SINCE YOUR LAST TURN\n")
	if lastResult == "" {
		b.WriteString("  nothing yet; this is your first turn.\n")
	} else {
		b.WriteString(lastResult)
		if !strings.HasSuffix(lastResult, "\n") {
			b.WriteString("\n")
		}
	}
	b.WriteString("\n")

	b.WriteString("YOUR NOTEBOOK\n")
	if strings.TrimSpace(notebook) == "" {
		b.WriteString("  (empty)\n")
	} else {
		b.WriteString(notebook)
		if !strings.HasSuffix(notebook, "\n") {
			b.WriteString("\n")
		}
	}
	b.WriteString("\n")

	if len(turns) > 0 {
		b.WriteString("RECENT TURNS (oldest first)\n")
		for _, t := range turns {
			b.WriteString("  " + t.String() + "\n")
		}
		b.WriteString("\n")
	}

	if s.State.terminal() {
		b.WriteString("THE RUN IS OVER. Reply with a plan containing a reset action to play the same map again, or no actions to stop.\n")
	} else {
		b.WriteString("The run is still in progress. Reply with at least one action; an empty plan stops the player.\n")
	}
	return b.String()
}
