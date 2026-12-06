package main

import (
	"context"
	"fmt"
	"strings"
)

// exec.go executes the model's plan. It contains no strategy: each action is
// carried out as asked, and the engine is the judge of legality. Execution
// stops early on a level change, a win/loss, or the first refused action, and
// the remainder is reported back as not reached.

// ActionResult is one action and what came of it.
type ActionResult struct {
	Index  int
	Action Action
	OK     bool
	Detail string
}

func (r ActionResult) String() string {
	status := "ok"
	if !r.OK {
		status = "refused"
		if strings.HasPrefix(r.Detail, "not reached") {
			status = "not run"
		}
	}
	detail := r.Detail
	if detail != "" {
		detail = ": " + detail
	}
	return fmt.Sprintf("action %d (%s)%s %s", r.Index, actionText(r.Action), detail, status)
}

func actionText(a Action) string {
	switch a.Kind {
	case "goto":
		return "goto " + a.Target
	case "step":
		return "step " + a.Dir
	}
	return a.Kind
}

// findTarget matches a target by its exact name from the offered list.
func findTarget(targets []Target, name string) (Target, bool) {
	for _, t := range targets {
		if t.Name() == name {
			return t, true
		}
	}
	return Target{}, false
}

// play is the turn loop: read the session, render the state, ask the model for
// one plan, execute it, feed the results into the next turn.
func play(ctx context.Context, client *Client, llm *LLMClient, cfg config) error {
	s, err := client.Session(ctx)
	if err != nil {
		return fmt.Errorf("read session: %w", err)
	}
	if cfg.name != "" {
		if err := client.Rename(ctx, cfg.name); err != nil {
			errorf("naming session %s %q: %v", client.ID, cfg.name, err)
		} else {
			infof("session %s is named %q", client.ID, cfg.name)
		}
	}
	infof("session %s on map %s (%d levels, %d moves, par %s), model %s",
		client.ID, s.Map.Name, s.Map.LevelCount, s.Map.MaxMoves, s.Map.par(), llm.Model)

	mem := NewMemory()
	mem.Observe(s.View)
	notebook := ""
	var recent []string
	var turns []TurnRecord
	lastResult := ""

	for turn := 1; turn <= cfg.turns; turn++ {
		if err := ctx.Err(); err != nil {
			infof("stopping: %v", err)
			return nil
		}
		targets := visibleTargets(s, mem)
		if len(targets) == 0 && !s.State.terminal() {
			// No F, U, D or portal is reachable. The only legal action is to step
			// off the paired stair and back onto it, which descends one level.
			// That is mechanics, not a decision, so the harness does it.
			infof("no reachable target on level %d at %v: backing out through the paired stair", s.State.Pos.Level, s.State.Pos.local())
			next, err := escapeDeadEnd(ctx, client, s)
			if err != nil {
				return fmt.Errorf("no target and cannot back out: %w", err)
			}
			s = next
			mem.Observe(s.View)
			continue
		}
		user := buildTurnPrompt(s, mem, targets, recent, notebook, turns, lastResult)
		debugf("prompt for turn %d:\n%s", turn, user)

		var plan Plan
		var model string
		for attempt := 0; ; attempt++ {
			content, answered, _, err := llm.Ask(ctx, systemPrompt, user, planSchema())
			if err != nil {
				return fmt.Errorf("llm: %w", err)
			}
			model = answered
			plan, err = parsePlan(content)
			if err == nil {
				break
			}
			errorf("turn %d: invalid plan (%v); reply: %s", turn, err, content)
			if attempt >= cfg.planRetries {
				return fmt.Errorf("turn %d plan: %w", turn, err)
			}
		}
		infof("turn %d (%s): %s", turn, model, plan.summary())
		if plan.Read != "" {
			infof("  read: %s", plan.Read)
		}

		if cfg.dryRun {
			infof("dry run: %s", plan.summary())
			return nil
		}

		if s.State.terminal() && !planHasReset(plan) {
			infof("run over and the plan does not reset; stopping")
			return nil
		}
		if len(plan.Actions) == 0 {
			infof("the plan is empty; stopping")
			return nil
		}

		next, results := executePlan(ctx, client, s, mem, plan, &recent)
		s = next
		lastResult = renderResults(results)
		infof("%s", strings.TrimRight(lastResult, "\n"))
		notebook = plan.Note
		turns = append(turns, TurnRecord{
			Turn:    turn,
			Read:    plan.Read,
			Actions: actionTexts(plan.Actions),
			Outcome: outcomeLine(s),
		})
		if len(turns) > 6 {
			turns = turns[len(turns)-6:]
		}
	}
	infof("turn limit %d reached; stopping", cfg.turns)
	return nil
}

// escapeDeadEnd steps off the paired stair and back onto it, which drops the
// player one level. It is the only legal action on a level with no target.
func escapeDeadEnd(ctx context.Context, client *Client, s *Session) (*Session, error) {
	from := s.State.Pos
	for _, d := range directions {
		p := local{X: from.X + d.Dx, Y: from.Y + d.Dy}
		g := tileOf(s.View.Rows, p.X, p.Y)
		if g != 'o' && g != 'S' && g != 'F' {
			continue // only a plain tile to step onto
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

// planHasReset reports whether the plan asks to restart.
func planHasReset(p Plan) bool {
	for _, a := range p.Actions {
		if a.Kind == "reset" {
			return true
		}
	}
	return false
}

func actionTexts(actions []Action) []string {
	out := make([]string, len(actions))
	for i, a := range actions {
		out[i] = actionText(a)
	}
	return out
}

// renderResults is the "what happened" block the next turn reads.
func renderResults(results []ActionResult) string {
	var b strings.Builder
	for _, r := range results {
		b.WriteString("  " + r.String() + "\n")
	}
	return b.String()
}

// executePlan runs the actions in order and returns the session after them,
// every result, and whether the run is over. A level change, a terminal state
// or a refusal stops the remaining actions.
func executePlan(ctx context.Context, client *Client, s *Session, mem *Memory, plan Plan, recent *[]string) (*Session, []ActionResult) {
	if recent == nil {
		recent = new([]string)
	}
	var results []ActionResult
	stop := false
	for i, a := range plan.Actions {
		if stop {
			results = append(results, ActionResult{Index: i + 1, Action: a, OK: false, Detail: "not reached: the plan stopped earlier"})
			continue
		}
		switch a.Kind {
		case "reset":
			fresh, err := client.Reset(ctx)
			if err != nil {
				results = append(results, ActionResult{Index: i + 1, Action: a, OK: false, Detail: err.Error()})
				stop = true
				continue
			}
			s = fresh
			mem.Observe(s.View)
			*recent = nil
			results = append(results, ActionResult{Index: i + 1, Action: a, OK: true, Detail: fmt.Sprintf("restarted at %v on level %d", s.State.Pos.local(), s.State.Pos.Level)})
			stop = true // a reset invalidates the rest of the plan

		case "step":
			before := s.State.Pos
			next, err := client.Move(ctx, a.Dir)
			if err != nil {
				results = append(results, ActionResult{Index: i + 1, Action: a, OK: false, Detail: err.Error()})
				stop = true
				continue
			}
			s = next
			mem.Observe(s.View)
			appendRecent(recent, s, before, a.Dir)
			detail := fmt.Sprintf("moved %v -> %v (level %d)", before.local(), s.State.Pos.local(), s.State.Pos.Level)
			if s.LastEvent != nil && s.LastEvent.CollectedKey != nil {
				detail += ", collected key " + *s.LastEvent.CollectedKey
			}
			results = append(results, ActionResult{Index: i + 1, Action: a, OK: true, Detail: detail})
			if s.State.terminal() || s.State.Pos.Level != before.Level {
				stop = true
			}

		case "goto":
			targets := visibleTargets(s, mem)
			t, ok := findTarget(targets, a.Target)
			if !ok {
				results = append(results, ActionResult{Index: i + 1, Action: a, OK: false, Detail: "no such target on this level; offered: " + targetNames(targets)})
				stop = true
				continue
			}
			route := routeTo(s, &t)
			if len(route) == 0 {
				results = append(results, ActionResult{Index: i + 1, Action: a, OK: false, Detail: "the target is not reachable by walking"})
				stop = true
				continue
			}
			from := s.State.Pos
			for _, d := range route {
				next, err := client.Move(ctx, d.Name)
				if err != nil {
					results = append(results, ActionResult{Index: i + 1, Action: a, OK: false, Detail: fmt.Sprintf("walking to %s: %v", t.Name(), err)})
					stop = true
					break
				}
				s = next
				mem.Observe(s.View)
				appendRecent(recent, s, from, d.Name)
				if s.State.terminal() || s.State.Pos.Level != from.Level {
					break
				}
			}
			if stop {
				continue
			}
			detail := fmt.Sprintf("walked %d step(s) to %v (level %d)", len(route), s.State.Pos.local(), s.State.Pos.Level)
			if s.LastEvent != nil && s.LastEvent.CollectedKey != nil {
				detail += ", collected key " + *s.LastEvent.CollectedKey
			}
			results = append(results, ActionResult{Index: i + 1, Action: a, OK: true, Detail: detail})
			if s.State.terminal() || s.State.Pos.Level != from.Level {
				stop = true
			}

		default:
			results = append(results, ActionResult{Index: i + 1, Action: a, OK: false, Detail: "unknown action kind"})
			stop = true
		}
	}
	return s, results
}

// appendRecent records one executed move for the prompt's recent-moves block.
func appendRecent(recent *[]string, s *Session, from Position, dir string) {
	if recent == nil {
		return
	}
	via := ""
	key := ""
	if s.LastEvent != nil {
		via = strings.ToLower(s.LastEvent.Via)
		if s.LastEvent.CollectedKey != nil {
			key = ", collected key " + *s.LastEvent.CollectedKey
		}
	}
	*recent = append(*recent, fmt.Sprintf("%-5s %v -> %v via %s%s", strings.ToLower(dir), from.local(), s.State.Pos.local(), via, key))
	if len(*recent) > 10 {
		*recent = (*recent)[len(*recent)-10:]
	}
}

// targetNames renders the offered targets for a refusal message.
func targetNames(targets []Target) string {
	names := make([]string, len(targets))
	for i, t := range targets {
		names[i] = t.Name()
	}
	return strings.Join(names, ", ")
}

// outcomeLine is the one-line outcome recorded for the turn history.
func outcomeLine(s *Session) string {
	switch s.State.Status {
	case "WON":
		return fmt.Sprintf("WON in %d moves", s.State.Moves)
	case "LOST":
		return "LOST at the move limit"
	}
	return fmt.Sprintf("playing on level %d at %v", s.State.Pos.Level, s.State.Pos.local())
}

// logUsage prints what the run cost.
func logUsage(llm *LLMClient) {
	u := llm.Usage()
	infof("llm calls: %d, tokens in/out: %d/%d, cost: $%.4f", llm.Calls(), u.InputTokens, u.OutputTokens, u.Cost)
}
