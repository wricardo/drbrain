package main

import (
	"context"
	"fmt"
	"strings"
)

// play is the loop: read the level -> remember it -> ask Jev which target to
// pursue -> walk the shortest in-level route to that entity -> ask again. Jev
// decides every subgoal and whether to restart; the script only executes the
// route, never chooses a target and never chains a portal or stair into a
// longer plan.
func play(ctx context.Context, client *Client, jev *JevClient, cfg config) error {
	s, err := client.Session(ctx)
	if err != nil {
		return fmt.Errorf("read session: %w", err)
	}

	if cfg.name != "" {
		// Naming only labels the lobby; failing is reported, not fatal.
		if err := client.Rename(ctx, cfg.name); err != nil {
			errorf("naming session %s %q: %v", client.ID, cfg.name, err)
		} else {
			infof("session %s is named %q", client.ID, cfg.name)
		}
	}

	infof("session %s on map %s (%d levels, %d moves, par %s), model %s",
		client.ID, s.Map.Name, s.Map.LevelCount, s.Map.MaxMoves, s.Map.par(), jev.Model)
	mem := NewMemory()
	mem.Observe(s.View)

	attempts := 0 // restarts taken so far
	var recent []string
	for {
		if err := ctx.Err(); err != nil {
			infof("stopping: %v", err)
			return nil
		}

		if s.State.terminal() {
			infof("attempt %d over: %s after %d moves on level %d (%s)",
				attempts+1, s.State.Status, s.State.Moves, s.State.Pos.Level, outcome(s))
			if !mayRestart(attempts, cfg.retries) {
				return nil
			}
			again, _, err := jev.DecideAgain(ctx, endSummary(s, mem))
			if err != nil {
				return fmt.Errorf("ask jev about restarting: %w", err)
			}
			if !again {
				infof("jev chose to stop")
				return nil
			}
			fresh, err := client.Reset(ctx)
			if err != nil {
				return fmt.Errorf("reset: %w", err)
			}
			s = fresh
			mem.Observe(s.View)
			recent = nil
			attempts++
			infof("restart %d: back at %v on level %d, %d level(s) still known", attempts, s.State.Pos.local(), s.State.Pos.Level, mem.Len())
			continue
		}

		if cfg.maxMoves > 0 && s.State.Moves >= cfg.maxMoves {
			infof("move limit %d reached in this attempt; stopping", cfg.maxMoves)
			return nil
		}

		targets := visibleTargets(s, mem)
		state := BuildState(s, mem, targets, nil, recent)
		debugf("state for jev (attempt %d, move %d):\n%s", attempts+1, s.State.Moves+1, strings.TrimRight(state, "\n"))

		if len(targets) == 0 {
			// The level offers nothing reachable: the tile under the player is
			// the paired stair of the level below. Backing out is the only
			// legal action, so it is mechanics, not a decision.
			infof("no reachable target on level %d at %v: backing out through the paired stair", s.State.Pos.Level, s.State.Pos.local())
			next, err := escapeDeadEnd(ctx, client, s)
			if err != nil {
				infof("cannot back out: %v", err)
				if !mayRestart(attempts, cfg.retries) {
					return nil
				}
				again, _, err := jev.DecideAgain(ctx, endSummary(s, mem)+"\nThe player is boxed in: no target is reachable and the stair cannot be used.")
				if err != nil {
					return fmt.Errorf("ask jev about restarting: %w", err)
				}
				if !again {
					infof("jev chose to stop")
					return nil
				}
				fresh, err := client.Reset(ctx)
				if err != nil {
					return fmt.Errorf("reset: %w", err)
				}
				s = fresh
				mem.Observe(s.View)
				recent = nil
				attempts++
				continue
			}
			s = next
			mem.Observe(s.View)
			infof("back on level %d at %v", s.State.Pos.Level, s.State.Pos.local())
			continue
		}

		target, _, err := jev.DecideTarget(ctx, state, targets)
		if err != nil {
			return fmt.Errorf("jev target: %w", err)
		}
		route := routeTo(s, &target)
		names := make([]string, len(route))
		for i, d := range route {
			names[i] = d.Name
		}
		infof("attempt %d level %d target: %s (%d steps); route: %s",
			attempts+1, s.State.Pos.Level, target.Name(), target.Steps, strings.Join(names, ","))

		if cfg.dryRun {
			infof("dry run: target %s, route %v", target.Name(), names)
			return nil
		}

		if len(route) == 0 {
			return fmt.Errorf("target %s is not reachable from %v although it was offered", target.Name(), s.State.Pos.local())
		}

		for _, dir := range route {
			if cfg.maxMoves > 0 && s.State.Moves >= cfg.maxMoves {
				infof("move limit %d reached mid-route; stopping", cfg.maxMoves)
				return nil
			}
			before := s.State.Pos
			next, err := client.Move(ctx, dir.Name)
			if err != nil {
				return fmt.Errorf("move %s: %w", dir.Name, err)
			}
			s = next
			mem.Observe(s.View)
			if ev := s.LastEvent; ev != nil {
				key := ""
				if ev.CollectedKey != nil {
					key = ", collected key " + *ev.CollectedKey
				}
				recent = append(recent, fmt.Sprintf("move %-3d %-5s %v -> %v via %s%s", ev.Move, dir.Name, before.local(), s.State.Pos.local(), strings.ToLower(ev.Via), key))
				if len(recent) > 10 {
					recent = recent[len(recent)-10:]
				}
				if ev.Blocked {
					return fmt.Errorf("engine blocked %s from %v on a route tile", dir.Name, before)
				}
			}
			infof("attempt %d move %d: %-5s %v -> %v (level %d) — %s",
				attempts+1, s.State.Moves, dir.Name, before.local(), s.State.Pos.local(), s.State.Pos.Level, detail(s))
			if s.State.terminal() {
				break
			}
			if s.State.Pos.Level != before.Level {
				break // a stair was the target: the route ends here
			}
		}
	}
}

// escapeDeadEnd steps off the paired stair and back onto it, which drops the
// player one level. It is the only legal action on a level with no target.
func escapeDeadEnd(ctx context.Context, client *Client, s *Session) (*Session, error) {
	from := s.State.Pos
	for _, d := range directions {
		p := local{X: from.X + d.Dx, Y: from.Y + d.Dy}
		g := tileOf(s.View.Rows, p.X, p.Y)
		if g != 'o' && g != 'S' && g != 'F' {
			continue // only plain tile to step onto
		}
		if _, err := client.Move(ctx, d.Name); err != nil {
			return nil, err
		}
		next, err := client.Move(ctx, opposite(d).Name)
		if err != nil {
			return nil, err
		}
		if next.State.Pos.Level == from.Level {
			return nil, fmt.Errorf("stepping back onto %v did not change level", from.local())
		}
		return next, nil
	}
	return nil, fmt.Errorf("no plain neighbour to step off %v", from.local())
}

// opposite returns the direction that undoes d, name included.
func opposite(d direction) direction {
	for _, o := range directions {
		if o.Dx == -d.Dx && o.Dy == -d.Dy {
			return o
		}
	}
	return d
}

// mayRestart reports whether another attempt is allowed. A negative limit
// means keep trying until Jev declines or the process is stopped.
func mayRestart(attempts, retries int) bool {
	return retries < 0 || attempts < retries
}

// detail is the closing fact on a move line.
func detail(s *Session) string {
	var parts []string
	if s.State.Status == "WON" {
		parts = append(parts, fmt.Sprintf("WON in %d moves (par %s)", s.State.Moves, s.Map.par()))
	}
	if s.State.Status == "LOST" {
		parts = append(parts, "LOST: move limit reached")
	}
	if s.Map.MaxMoves-s.State.Moves <= 5 && s.State.Status == "PLAYING" {
		parts = append(parts, fmt.Sprintf("%d move(s) left", s.Map.MaxMoves-s.State.Moves))
	}
	if len(parts) == 0 {
		parts = append(parts, fmt.Sprintf("%d move(s) left", max(0, s.Map.MaxMoves-s.State.Moves)))
	}
	return strings.Join(parts, ", ")
}

// outcome is a short score line for the attempt summary.
func outcome(s *Session) string {
	switch s.State.Status {
	case "WON":
		return fmt.Sprintf("won in %d moves, par %s, best %s", s.State.Moves, s.Map.par(), s.best())
	case "LOST":
		return fmt.Sprintf("lost at the %d-move limit, best %s", s.Map.MaxMoves, s.best())
	}
	return s.State.Status
}

// endSummary is the compact state Jev sees when deciding whether to restart.
func endSummary(s *Session, mem *Memory) string {
	var b strings.Builder
	fmt.Fprintf(&b, "MAZES — attempt over. Session %s, map %s.\n", s.ID, s.Map.Name)
	fmt.Fprintf(&b, "Outcome: %s.\n", outcome(s))
	fmt.Fprintf(&b, "Moves used: %d of %d. Attempts so far: %d. Best won attempt: %s.\n", s.State.Moves, s.Map.MaxMoves, s.Attempts, s.best())
	fmt.Fprintf(&b, "Final position: %v on level %d; finish is on level %d.\n", s.State.Pos.local(), s.State.Pos.Level, s.goalLevel())
	fmt.Fprintf(&b, "Levels seen so far: %v.\n", mem.Levels())
	return b.String()
}

// logUsage prints what the run cost in provider calls.
func logUsage(j *JevClient) {
	u := j.Usage()
	infof("jev calls: %d, tokens in/out: %d/%d, cost: $%.4f", j.Calls(), u.InputTokens, u.OutputTokens, u.Cost)
}
