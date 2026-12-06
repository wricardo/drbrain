package main

import (
	"context"
	"fmt"
	"strings"
)

// decide.go is the whole decision surface: which subgoal Jev pursues on this
// level, and whether to play again after a run ends. The route to the chosen
// target is executed by exec.go and is never chosen here or there.

const targetInstructions = `You are on one level of a fogged tower maze and must pick a subgoal for it.
Goal: reach F on the top level within the move limit. You start on level 0;
only stairs (U lifts you one level, D drops you one) and portals (a digit
teleports you to its twin on the same level) change your tile or level.

Pick the target that best advances the goal:
1. If F is on this level, pick F.
2. Otherwise pick a U you have not taken yet: taking it climbs one level. If
   every listed U says it was already taken, it did not move you past this
   level; prefer a portal or a D that opens a way to an untried U elsewhere.
3. Prefer fewer steps, and prefer an untried target over a tried one.
   A door (A, B, C) is a wall until you hold its key (a, b, c); a loose key is
   listed as a target. Collect it when a door you need is shut, and remember
   that a key opens every door with its letter, on any level, for good.
4. A D takes you away from the top; take one only to reach a lower level that
   still has an untried target (the option says how many are reachable there).
   When every U on this level is taken or strands you, pick the D whose
   remembered landing has the most untried targets.
5. A target that says its landing has no other exit strands you: never pick it
   while any other target is offered.

Each option lists the steps from your tile, what reaching it does, and whether
it was already taken. Every reachable F, U, D and portal end on this level is
listed; nothing is ranked by the game. The script will walk the shortest
in-level route to the target, stopping at the target entity, and then ask you
for the next target. It never routes through a portal or stair: a portal only
teleports you once you step on it.`

// DecideTarget asks Jev which target to pursue on the current level.
func (j *JevClient) DecideTarget(ctx context.Context, state string, targets []Target) (Target, *JevResult, error) {
	if len(targets) == 0 {
		return Target{}, nil, fmt.Errorf("no target to ask about")
	}
	criteria := make(map[string]string, len(targets))
	for _, t := range targets {
		criteria[t.Name()] = targetCriteria(t)
	}
	qs := map[string]Question{
		"target": Choice{Instructions: targetInstructions, Criteria: criteria},
	}
	res, err := j.Ask(ctx, state, qs)
	if err != nil {
		return Target{}, nil, err
	}
	logQuestions(qs, res)
	answer, err := ChoiceOf(res, "target")
	if err != nil {
		return Target{}, res, err
	}
	for _, t := range targets {
		if t.Name() == answer.Choice {
			return t, res, nil
		}
	}
	return Target{}, res, fmt.Errorf("jev chose target %q, which is not one of the offered targets", answer.Choice)
}

// targetCriteria describes one target for the choice question.
func targetCriteria(t Target) string {
	parts := []string{fmt.Sprintf("%d steps from you", t.Steps)}
	if t.Glyph == 'F' {
		parts = append(parts, "the finish; reaching it wins the run")
	}
	if t.Glyph == 'U' {
		parts = append(parts, "stairs up: climbs one level")
	}
	if t.Glyph == 'D' {
		parts = append(parts, "stairs down: descends one level, away from the top")
	}
	if t.Glyph >= '1' && t.Glyph <= '9' {
		parts = append(parts, "portal hole: stepping on it teleports you to its twin on this level")
	}
	if t.Glyph >= 'a' && t.Glyph <= 'c' {
		parts = append(parts, fmt.Sprintf("key %c: collected on arrival, opens every door %c on any level for the rest of the run", t.Glyph, t.Glyph-'a'+'A'))
	}
	if t.Tried > 0 {
		parts = append(parts, fmt.Sprintf("already taken %d time(s); it has not moved you past this level", t.Tried))
	} else if t.Glyph != 'F' {
		parts = append(parts, "not taken yet")
	}
	switch {
	case t.DeadEnd:
		parts = append(parts, "the remembered landing has no other exit: taking this strands you and you must back out")
	case t.LandingKnown:
		parts = append(parts, fmt.Sprintf("the remembered landing has %d untried target(s) reachable", t.LandingUntried))
	}
	return strings.Join(parts, "; ")
}

const againInstructions = `The run is over (won or out of moves) or no legal step remains.
Decide what happens next. Answer true to restart the same map from the start,
or false to stop playing. Restarting keeps attempts and the best score and
discards only this attempt's progress.`

// DecideAgain asks Jev whether to restart after the run ended.
func (j *JevClient) DecideAgain(ctx context.Context, state string) (bool, *JevResult, error) {
	qs := map[string]Question{"again": Noul{Instructions: againInstructions}}
	res, err := j.Ask(ctx, state, qs)
	if err != nil {
		return false, nil, err
	}
	logQuestions(qs, res)
	again, _, err := NoulOf(res, "again")
	return again, res, err
}
