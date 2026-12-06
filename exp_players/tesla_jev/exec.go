package main

import (
	"context"
	"fmt"
	"strings"
)

// play is the decision loop: read the fog window -> merge it into the explored
// map -> let Jev pick a seen destination -> drive the shortest known route ->
// repeat. The engine can end the run at any step; only Jev decides whether to
// restart a lost run, and a victory stops the player.
//
// Jev makes every decision that matters: which park to collect, when to charge
// and where, and which unexplored edge to probe. The code only drives the route
// Jev named, over cells the car has already seen, and refuses to step when the
// battery would empty away from a charger.
func play(ctx context.Context, client *Client, jev *JevClient, cfg config) error {
	s, err := client.Session(ctx)
	if err != nil {
		return fmt.Errorf("read session: %w", err)
	}
	if s.GameState == nil {
		return fmt.Errorf("session %s returned no game state", client.ID)
	}
	if !s.GameState.FogEnabled {
		return fmt.Errorf("session %s is not a fog session: this player only plays fog runs; create it with fogEnabled: true", client.ID)
	}

	if cfg.name != "" {
		// Naming only labels the lobby; failing is reported, not fatal.
		if err := client.Rename(ctx, cfg.name); err != nil {
			errorf("naming session %s %q: %v", client.ID, cfg.name, err)
		} else {
			infof("session %s is named %q", client.ID, cfg.name)
		}
	}

	infof("session %s on map %s, model %s, fog radius %d", client.ID, s.MapName, jev.Model, s.GameState.FogRadius)
	world := NewWorld()
	world.Observe(s.GameState.NearbyGrid)

	attempts := 0 // restarts taken so far
	var recent []string
	for {
		if err := ctx.Err(); err != nil {
			infof("stopping: %v", err)
			return nil
		}
		g := s.GameState

		if g.GameOver {
			if g.Victory {
				// A win is the goal: report it and stop. Restarting would throw
				// the winning run away, so Jev is not asked.
				infof("VICTORY after %d moves: all %d parks visited (resets %d); stopping", g.TotalMoves, g.TotalParks, g.ResetCount)
				return nil
			}
			infof("run over after %d moves: %s (parks %d/%d, resets %d)", g.TotalMoves, g.Message, g.Score, g.TotalParks, g.ResetCount)
			ok, err := tryRestart(ctx, client, jev, cfg, s, world, &attempts, &recent, "")
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
			continue
		}

		if cfg.maxMoves > 0 && g.CurrentMovesCount >= cfg.maxMoves {
			infof("move limit %d reached in this attempt; stopping", cfg.maxMoves)
			return nil
		}

		if !canMakeSafeStep(g, world) {
			// The engine has not ended the run yet, but the only moves left
			// would empty the battery away from a charger. Do not spend a
			// decision call on a doomed choice.
			infof("no safe step from %v at battery %d/%d", g.PlayerPos, g.Battery, g.MaxBattery)
			ok, err := tryRestart(ctx, client, jev, cfg, s, world, &attempts, &recent,
				"The car has too little battery to make any safe move and cannot reach a charger.")
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
			continue
		}

		gridSize := 0
		if s.GameMap != nil {
			gridSize = s.GameMap.GridSize
		}
		dests := destinations(g, world, gridSize)
		state := BuildState(s, world, dests, recent)
		debugf("state for jev (attempt %d, move %d):\n%s", attempts+1, g.CurrentMovesCount+1, strings.TrimRight(state, "\n"))

		if cfg.dryRun {
			if len(dests) == 0 {
				infof("dry run: no destination at %v", g.PlayerPos)
				return nil
			}
			target, _, err := jev.DecideTarget(ctx, state, dests)
			if err != nil {
				return fmt.Errorf("jev: %w", err)
			}
			infof("dry run target: %s %v, %d steps (battery on arrival %d/%d)",
				target.Kind, target.P, target.Dist, target.Arrival, g.MaxBattery)
			return nil
		}

		if len(dests) == 0 {
			infof("no destination at %v (battery %d/%d): the car is boxed in", g.PlayerPos, g.Battery, g.MaxBattery)
			ok, err := tryRestart(ctx, client, jev, cfg, s, world, &attempts, &recent,
				"The car is boxed in: no reachable seen cell exists.")
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
			continue
		}

		target, _, err := jev.DecideTarget(ctx, state, dests)
		if err != nil {
			return fmt.Errorf("jev: %w", err)
		}
		if len(target.Path) == 0 {
			return fmt.Errorf("destination %v has an empty route", target.P)
		}
		infof("target: %s at %v, %d steps, battery on arrival %d/%d (parks %d/%d)",
			target.Kind, target.P, target.Dist, target.Arrival, g.MaxBattery, g.Score, g.TotalParks)

		steps, reached, reason, err := driveTo(ctx, client, s, world, target.Path, target.P, &recent)
		if err != nil {
			return err
		}
		g = s.GameState
		infof("%s at %v: %s (battery %d/%d, parks %d/%d, moves %d)",
			reason, g.PlayerPos, target.Kind, g.Battery, g.MaxBattery, g.Score, g.TotalParks, g.CurrentMovesCount)
		if steps == 0 && !g.GameOver {
			// The engine has not ended the run but no safe step exists: the car
			// would strand on the very next move. Treat it as a dead end rather
			// than asking Jev forever from the same state.
			infof("no safe step from %v: the next move would strand the car", g.PlayerPos)
			ok, err := tryRestart(ctx, client, jev, cfg, s, world, &attempts, &recent,
				"The car has too little battery to make any safe move and cannot reach a charger.")
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
			continue
		}
		if !reached && !g.GameOver {
			debugf("destination %v not reached; re-deciding", target.P)
		}
	}
}

// driveTo follows a precomputed route one engine step at a time. It stops
// before a step that would leave 0 battery away from a charger, and stops on
// any game over. Every step is still executed through the engine, so a
// rejected move is a real error.
func driveTo(ctx context.Context, client *Client, s *Session, w *World, path []direction, goal point, recent *[]string) (int, bool, string, error) {
	if len(path) == 0 {
		return 0, true, "already there", nil
	}
	steps := 0
	for _, d := range path {
		g := s.GameState
		if g.GameOver {
			return steps, false, "run ended", nil
		}
		from := g.PlayerPos.point()
		fromCell, ok := w.Cell(from)
		if !ok {
			return steps, false, "", fmt.Errorf("car position %v is unknown to the map", from)
		}
		to := point{X: from.X + d.Dx, Y: from.Y + d.Dy}
		toCell, known := w.Cell(to)
		if !known || !toCell.passable() || !stepAllowed(fromCell, toCell, d) {
			return steps, false, "route blocked", nil
		}
		if !toCell.isCharger() && g.Battery <= 1 {
			return steps, false, fmt.Sprintf("stopped before the battery emptied (at %v)", from), nil
		}
		res, err := client.Move(ctx, strings.ToUpper(d.Name))
		if err != nil {
			return steps, false, "", fmt.Errorf("move %s: %w", d.Name, err)
		}
		steps++
		*recent = append(*recent, fmt.Sprintf("%d %-5s %v -> %v", res.GameState.CurrentMovesCount, d.Name, from, res.GameState.PlayerPos))
		if len(*recent) > 8 {
			*recent = (*recent)[len(*recent)-8:]
		}
		s.GameState = res.GameState
		w.Observe(res.GameState.NearbyGrid)
		debugf("  move %d: %-5s -> %v battery %d/%d parks %d/%d",
			res.GameState.CurrentMovesCount, d.Name, res.GameState.PlayerPos,
			res.GameState.Battery, res.GameState.MaxBattery, res.GameState.Score, res.GameState.TotalParks)
		if !res.Success && !res.GameState.GameOver {
			return steps, false, "", fmt.Errorf("engine rejected legal route step %s: %s", d.Name, res.Message)
		}
		g = res.GameState
		if g.GameOver {
			if g.Victory {
				return steps, true, "VICTORY", nil
			}
			return steps, false, "run ended: " + g.Message, nil
		}
		if g.PlayerPos.point() == goal {
			return steps, true, "destination reached", nil
		}
	}
	return steps, false, "route exhausted", nil
}

// canMakeSafeStep reports whether at least one adjacent step would not strand
// the car. The engine only ends a run when the battery is 0, so a car at 1
// battery next to no charger must be reset rather than asked to choose.
func canMakeSafeStep(g *GameState, w *World) bool {
	if g.Battery > 1 {
		return true
	}
	here := g.PlayerPos.point()
	from, ok := w.Cell(here)
	if !ok {
		return false
	}
	for _, d := range directions {
		to := point{X: here.X + d.Dx, Y: here.Y + d.Dy}
		c, known := w.Cell(to)
		if known && c.passable() && stepAllowed(from, c, d) && c.isCharger() {
			return true
		}
	}
	return false
}

// tryRestart asks Jev whether to restart and, on yes, resets the run while
// keeping the explored map. It returns false when the player should stop.
func tryRestart(ctx context.Context, client *Client, jev *JevClient, cfg config, s *Session, w *World, attempts *int, recent *[]string, why string) (bool, error) {
	if !mayRestart(*attempts, cfg.retries) {
		return false, nil
	}
	summary := endSummary(s)
	if why != "" {
		summary += "\n" + why
	}
	again, _, err := jev.DecideAgain(ctx, summary)
	if err != nil {
		return false, fmt.Errorf("ask jev about restarting: %w", err)
	}
	if !again {
		infof("jev chose to stop")
		return false, nil
	}
	fresh, err := client.Reset(ctx)
	if err != nil {
		return false, fmt.Errorf("reset: %w", err)
	}
	s.GameState = fresh
	w.ClearVisited()
	w.Observe(fresh.NearbyGrid)
	*recent = nil
	*attempts++
	infof("restart %d: car at %v, battery %d/%d, %d map cells still known", *attempts, fresh.PlayerPos, fresh.Battery, fresh.MaxBattery, w.Len())
	return true, nil
}

// mayRestart reports whether another attempt is allowed. A negative limit
// means keep trying until Jev declines or the process is stopped.
func mayRestart(attempts, retries int) bool {
	return retries < 0 || attempts < retries
}

// endSummary is the compact state Jev sees when deciding whether to restart.
func endSummary(s *Session) string {
	g := s.GameState
	var b strings.Builder
	fmt.Fprintf(&b, "TESLA — run ended. Session %s, map %s.\n", s.ID, s.MapName)
	if g.Victory {
		b.WriteString("Outcome: victory (every park visited).\n")
	} else {
		b.WriteString("Outcome: run over.\n")
	}
	fmt.Fprintf(&b, "Parks collected: %d of %d.\n", g.Score, g.TotalParks)
	fmt.Fprintf(&b, "Moves: %d total this attempt; resets so far: %d.\n", g.CurrentMovesCount, g.ResetCount)
	if g.Message != "" {
		fmt.Fprintf(&b, "Last message: %s\n", g.Message)
	}
	fmt.Fprintf(&b, "Battery when it ended: %d/%d at %v.\n", g.Battery, g.MaxBattery, g.PlayerPos)
	return b.String()
}

// logUsage prints what the run cost in provider calls.
func logUsage(j *JevClient) {
	u := j.Usage()
	infof("jev calls: %d, tokens in/out: %d/%d, cost: $%.4f", j.Calls(), u.InputTokens, u.OutputTokens, u.Cost)
}
