package main

import (
	"context"
	"fmt"
)

// decide.go is the whole decision surface. Each decision is one typed Jev
// call: the state text, one choice question built from the seen cells the code
// can drive to, and nothing else. Jev names a destination; the code computes
// the shortest known route and drives it. When Jev names a cell that was not
// offered, the run stops instead of substituting a guess.

const targetInstructions = `You are choosing where the Tesla should drive next.
The code will drive the shortest route over already-seen cells to the coordinate
you choose, one step at a time, and will stop before a step that would empty the
battery away from a charger. You never choose individual steps; you choose the
destination.

Goal: visit every park without crashing into water, a building or the map edge,
and without running the battery to 0 away from a charger.
Choose among the listed seen cells only:
- a park: drive there to collect it. The option states how many battery units
  are needed to reach the park and then a charger; prefer feasible parks;
- a charger: drive there to refill the battery, or to move across already-seen
  ground toward a distant area. Several known chargers are listed even at full
  battery because they are the waypoints that let the car cross its own map;
- an unexplored edge: drive there to reveal more map.
Battery safety comes first: if no park is feasible with the current battery,
choose a charger, or an unexplored edge while a charger stays within reach.
Consider the moves remaining before the engine ends the attempt.`

// DecideTarget asks Jev which seen cell to drive to and returns it.
func (j *JevClient) DecideTarget(ctx context.Context, state string, dests []Destination) (Destination, *JevResult, error) {
	if len(dests) == 0 {
		return Destination{}, nil, fmt.Errorf("no destination to ask about")
	}
	criteria := make(map[string]string, len(dests))
	for _, d := range dests {
		criteria[destKey(d.P)] = destinationCriteria(d)
	}
	qs := map[string]Question{
		"target": Choice{Instructions: targetInstructions, Criteria: criteria},
	}
	res, err := j.Ask(ctx, state, qs)
	if err != nil {
		return Destination{}, nil, err
	}
	logQuestions(qs, res)
	answer, err := ChoiceOf(res, "target")
	if err != nil {
		return Destination{}, res, err
	}
	for _, d := range dests {
		if destKey(d.P) == answer.Choice {
			return d, res, nil
		}
	}
	return Destination{}, res, fmt.Errorf("jev chose %q, which is not one of the offered destinations", answer.Choice)
}

const againInstructions = `The run is over or the car cannot move. Decide what happens next.
Answer true to restart the run from the beginning on the same map, or false to
stop playing. Restarting throws away the current progress.`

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
