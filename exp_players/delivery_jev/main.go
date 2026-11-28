// Command jevplayer plays one live drbrain delivery session with Jev
// (TypeSafe System One) in the loop: snapshot -> typed Jev questions ->
// deterministic actions -> clock advances -> re-evaluate.
//
// Jev picks the stance, the order to prioritize, a vehicle to buy or sell; the
// deterministic planner owns routing, feasibility and safety. Every decision is
// made while the clock is paused, so thinking is free.
//
//	PLAY_ID=... PLAY_TOKEN=... go run . -cycles 10 -ticks 10
//
// Credentials come from .env or the environment: OPENCODEGO_KEY,
// OPENCODE_API_KEY or TYPESAFE_API_KEY. jev-1.13-free is the default model; if
// the key does not include it, the player falls back once to jev-1.14 and says
// so on stderr.
//
// Output is leveled: -log-level info (the default) prints the questions asked to
// Jev, its answer to each, the resulting decision and how the run ended;
// -log-level debug adds the planner's actions, the per-cycle state and the state
// text Jev classifies; failures always go to stderr as ERROR.
//
// Jev is required. A provider error stops the run: the session is paused and
// saved, then the process exits non-zero. There is no planner-only mode, because
// a run without the decision maker measures a different player.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
)

type config struct {
	id       string
	token    string
	url      string
	depot    string
	model    string
	fallback string
	cycles   int
	ticks    int
	until    int
	speed    int
	logLevel string
	dryRun   bool
	city     string
	seed     int
	name     string
}

func main() {
	cfg := config{}
	flag.StringVar(&cfg.id, "id", os.Getenv("PLAY_ID"), "session id (or PLAY_ID); with -token omitted too, a new session is created")
	flag.StringVar(&cfg.token, "token", os.Getenv("PLAY_TOKEN"), "owner token (or PLAY_TOKEN)")
	flag.StringVar(&cfg.city, "city", os.Getenv("PLAY_CITY"), "city for a new session (or PLAY_CITY); empty = a random published city")
	flag.IntVar(&cfg.seed, "seed", 0, "seed for a new session (0 = random)")
	flag.StringVar(&cfg.name, "name", os.Getenv("PLAY_NAME"), `display name to give the session (or PLAY_NAME); a new session defaults to "jev · <model> · HHMMSS"`)
	flag.StringVar(&cfg.url, "url", envOr("PLAY_URL", "http://127.0.0.1:8181/graphql"), "GraphQL endpoint (or PLAY_URL)")
	flag.StringVar(&cfg.depot, "depot", envOr("PLAY_DEPOT", "d_main"), "depot id for purchases (or PLAY_DEPOT)")
	flag.StringVar(&cfg.model, "model", ModelJev113Free, "Jev model id")
	flag.StringVar(&cfg.fallback, "fallback", ModelJev114, `model used once if the provider rejects -model ("" disables)`)
	flag.IntVar(&cfg.cycles, "cycles", 12, "decision cycles to play")
	flag.IntVar(&cfg.ticks, "ticks", 10, "game ticks to advance per cycle")
	flag.IntVar(&cfg.until, "until", 0, "stop once the session reaches this tick (0 = stop after -cycles)")
	flag.IntVar(&cfg.speed, "speed", 4, "clock speed while advancing ticks")
	flag.StringVar(&cfg.logLevel, "log-level", envOr("LOG_LEVEL", "info"), "debug, info or error (info = the questions and Jev's decisions; or LOG_LEVEL)")
	flag.BoolVar(&cfg.dryRun, "dry-run", false, "snapshot, ask Jev, print the decision, make no changes")
	flag.Parse()

	if (cfg.id == "") != (cfg.token == "") {
		fatalf("PLAY_ID and PLAY_TOKEN go together: pass both to resume a session, or neither to create one")
	}
	if cfg.id != "" && (cfg.city != "" || cfg.seed != 0) {
		fatalf("-city and -seed only apply to a new session; drop them or drop -id/-token")
	}
	if cfg.speed != 1 && cfg.speed != 2 && cfg.speed != 4 {
		fatalf("speed must be 1, 2 or 4")
	}
	if cfg.ticks < 1 || cfg.ticks > 1000 {
		fatalf("ticks must be in 1..1000")
	}
	lvl, lerr := parseLevel(cfg.logLevel)
	if lerr != nil {
		fatalf("%v", lerr)
	}
	logThreshold = lvl
	depotID = cfg.depot

	// Ctrl-C leaves the session paused and saved, never running unattended.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client := NewClient(cfg.url, cfg.id, cfg.token)
	jev, err := NewJevClient(cfg.model, cfg.fallback)
	if err != nil {
		fatalf("%v", err)
	}
	if cfg.id == "" {
		// Name at creation: the dashboard tells runs apart by name, and the
		// timestamp keeps same-model/same-city runs distinct.
		if cfg.name == "" {
			cfg.name = fmt.Sprintf("jev · %s · %s", jev.Model, time.Now().Format("150405"))
		}
		createCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		city, seed, err := client.CreateSession(createCtx, cfg.city, cfg.seed, cfg.name)
		cancel()
		if err != nil {
			fatalf("%v", err)
		}
		cfg.id, cfg.token = client.ID, client.Token
		infof("created session %s on city %s (seed %d) named %q; resume with PLAY_ID=%s PLAY_TOKEN=%s", cfg.id, city, seed, cfg.name, cfg.id, cfg.token)
	} else if cfg.name != "" {
		// A resumed session keeps its name unless one is given explicitly;
		// naming only labels the dashboard, so failing is reported, not fatal.
		renameCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		if err := client.Rename(renameCtx, cfg.name); err != nil {
			errorf("naming session %s %q: %v", cfg.id, cfg.name, err)
		} else {
			infof("session %s is named %q", cfg.id, cfg.name)
		}
		cancel()
	}

	if err := run(ctx, client, jev, cfg); err != nil {
		fatalf("%v", err)
	}
}

func run(ctx context.Context, client *Client, jev *JevClient, cfg config) error {
	debugf("session %s on %s, model %s, %d cycles x %d ticks at %dx", cfg.id, cfg.url, jev.Model, cfg.cycles, cfg.ticks, cfg.speed)

	// Start from a paused clock: planning must never race the world.
	if err := client.SetSpeed(ctx, 0); err != nil {
		// A finished run refuses every mutation, pausing included.
		if over, serr := client.Session(ctx); serr == nil && logRunOver(over) {
			return nil
		}
		return fmt.Errorf("pause: %w", err)
	}
	s, err := client.Session(ctx)
	if err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	if logRunOver(s) {
		return nil
	}
	// A random or custom city may not have the default depot: buy at the
	// city's first depot instead of failing every purchase.
	if d := s.Depot(); d.ID != "" && d.ID != depotID {
		infof("depot %s is not in city %s; using %s", depotID, s.City.ID, d.ID)
		depotID = d.ID
	}
	if err := client.LoadCityRules(ctx, s.City.ID); err != nil {
		debugf("city config unavailable (%v); assuming depot %d / charger %d battery per tick", err, rates.Depot, rates.Charger)
	} else {
		debugf("charging: depot %d/tick, charger %d/tick", rates.Depot, rates.Charger)
	}
	debugf("tier %d of %d applied; next: %s", s.Tier, max(len(s.Tiers)-1, 0), nextTierSummary(s))
	var prev *Snapshot
	// Cars already in the save are absent from the ledger, which reads as
	// "owned for a long time": only purchases this run carry the cooldown.
	fleet := newFleetLedger()

	var runErr error
	reported := false // the end of the run was already logged
	for cycle := 1; cycle <= cfg.cycles; cycle++ {
		if ctx.Err() != nil {
			break
		}
		snapCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		fresh, err := client.Session(snapCtx)
		cancel()
		if err != nil {
			errorf("cycle %d: snapshot failed: %v", cycle, err)
			runErr = fmt.Errorf("snapshot: %w", err)
			break
		}
		s = fresh
		if logRunOver(s) {
			reported = true
			break
		}
		if cfg.until > 0 && s.Tick >= cfg.until {
			infof("reached tick %d of %d; stopping", s.Tick, cfg.until)
			break
		}

		fleet.observe(fresh)
		askCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
		decision, err := jev.Decide(askCtx, client, s, prev, cycle, cfg.ticks, fleet)
		cancel()
		if err != nil {
			// Jev is the decision maker. Without it there is no player, only a
			// deterministic planner playing a different experiment: stop, save
			// the session paused, and exit non-zero.
			errorf("cycle %d: jev unavailable, stopping: %v", cycle, err)
			runErr = fmt.Errorf("jev unavailable: %w", err)
			break
		}

		debugf("cycle %d tick %d: tier %d cash $%.0f rep %.2f fleet %d pending %d expires %d",
			cycle, s.Tick, s.Tier, s.Ledger.Money, s.Ledger.Reputation, len(s.Cars), len(s.PendingOrders()), s.Ledger.ExpiredOrders)
		infof("decision cycle %d (tick %d): %s [%s, %d in + %d out tokens, $%.5f]",
			cycle, s.Tick, decision, decision.Model, decision.InputTokens, decision.OutputTokens, decision.Cost)
		for _, n := range decision.Notes {
			debugf("  jev note: %s", n)
		}

		if cfg.dryRun {
			fmt.Println("--- state ---")
			fmt.Print(BuildState(s, prev, analyze(s), cycle, cfg.ticks))
			fmt.Println("--- end state ---")
			break
		}

		actCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		res, execErr := Execute(actCtx, client, s, decision, fleet, cfg.ticks)
		cancel()
		for _, a := range res.Logs {
			logAt(a.Level, "  act %s", a.Text)
		}
		if execErr != nil {
			errorf("  actions failed: %v", execErr)
		}

		// Re-evaluate right after acting, before the clock moves: this is the
		// state the next decision will reason about, plus the immediate delta.
		if after, err := client.Session(ctx); err == nil {
			prev = s
			s = after
			debugf("  reeval tick %d: pending %d, in flight %d, free boxes %d, cash $%.0f",
				s.Tick, len(s.PendingOrders()), inFlight(s), freeBoxes(s), s.Ledger.Money)
		}

		// Advance the world, then pause again. An urgent decision means order
		// deadlines are close: re-evaluate sooner instead of returning in 30
		// ticks with the queue already expired.
		advance := cfg.ticks
		if decision.Urgent && advance > 10 {
			advance = 10
			debugf("  urgent: shortening chunk to %d ticks", advance)
		}
		// Continue immediately after a charge/readiness wait or peak boundary,
		// rather than leaving the fleet idle until the full chunk finishes.
		if res.WakeIn > 0 && res.WakeIn < advance {
			advance = res.WakeIn
			debugf("  route wait/access boundary: shortening chunk to %d ticks", advance)
		}
		if cfg.until > 0 && s.Tick+advance > cfg.until {
			advance = cfg.until - s.Tick
		}
		if advance > 0 {
			if err := client.SetSpeed(ctx, cfg.speed); err != nil {
				errorf("  resume failed: %v", err)
				// A sealed run refuses pausing too; without this read the stale
				// snapshot looks live and the player keeps paying for decisions
				// it can never act on.
				if fresh, serr := client.Session(ctx); serr == nil && fresh.RunOver {
					prev, s = s, fresh
				}
			} else {
				before := s
				next, err := client.WaitUntil(ctx, advance)
				// Pause immediately: Jev latency is seconds, which is dozens of
				// ticks at 4x, and a running clock expires the orders we are
				// about to decide on.
				// A run that ended during the chunk is already stopped.
				if pauseErr := pause(client); pauseErr != nil && (next == nil || !next.RunOver) {
					errorf("  PANIC: could not pause session: %v", pauseErr)
				}
				if err != nil {
					errorf("  waitUntil(%d) failed: %v", advance, err)
					if fresh, serr := client.Session(ctx); serr == nil && fresh.RunOver {
						prev, s = before, fresh
					}
				} else if next != nil {
					logDelta(before, next)
					prev = before
					s = next
				}
			}
		}

		// An ended run is sealed: saving it only errors.
		if s == nil || !s.RunOver {
			if err := client.Save(ctx); err != nil {
				errorf("  save failed: %v", err)
			}
		}
	}

	// An ended run is already stopped: pausing or saving it only errors.
	if s == nil || !s.RunOver {
		if err := pause(client); err != nil {
			if runErr == nil {
				return fmt.Errorf("final pause: %w", err)
			}
			errorf("final pause failed after a fatal error: %v", err)
		}
		_ = client.Save(ctx)
	} else if !reported {
		logRunOver(s)
	}
	if ctx.Err() != nil {
		infof("interrupted; session paused and saved")
	}
	if s != nil {
		infof("final tick %d: cash $%.0f rep %.2f deliveries %d late %d expired %d tows %d",
			s.Tick, s.Ledger.Money, s.Ledger.Reputation, s.Ledger.Deliveries,
			s.Ledger.LateDeliveries, s.Ledger.ExpiredOrders, s.Ledger.Tows)
	}
	// Provider requests, not cycles: a model fallback retry is two, and a failed
	// attempt still counts because it spends quota.
	infof("jev calls this run: %d", jev.Calls())
	return runErr
}

// logRunOver reports a finished run and returns true. Playing on would only
// produce GAME_OVER errors.
func logRunOver(s *Snapshot) bool {
	why, over := s.EndedWhy()
	if over {
		infof("run is over (%s) at tick %d: nothing left to play", why, s.Tick)
	}
	return over
}

func logDelta(before, after *Snapshot) {
	if before == nil || after == nil {
		return
	}
	debugf("  tick %d->%d: deliveries +%d, expired +%d, spoiled +%d, cash %+.0f, rep %+.2f, tows +%d",
		before.Tick, after.Tick,
		after.Ledger.Deliveries-before.Ledger.Deliveries,
		after.Ledger.ExpiredOrders-before.Ledger.ExpiredOrders,
		after.Ledger.OrdersSpoiled-before.Ledger.OrdersSpoiled,
		after.Ledger.Money-before.Ledger.Money,
		after.Ledger.Reputation-before.Ledger.Reputation,
		after.Ledger.Tows-before.Ledger.Tows)
}

// pause stops the clock on a fresh context: the run context may already be
// canceled by Ctrl-C, and leaving a session running unattended is the one
// failure mode that cannot be undone.
func pause(client *Client) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return client.SetSpeed(ctx, 0)
}

func inFlight(s *Snapshot) int {
	n := 0
	for _, o := range s.OpenOrders {
		if o.State == "ASSIGNED" || o.State == "PICKED_UP" {
			n++
		}
	}
	return n
}

func freeBoxes(s *Snapshot) int {
	n := 0
	for _, c := range s.Cars {
		if len(s.LiveOrdersFor(c.ID)) == 0 {
			n += c.FreeBoxes
		}
	}
	return n
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

// fatalf reports a startup or run-ending failure and exits non-zero.
func fatalf(format string, args ...any) {
	errorf("jevplayer: "+format, args...)
	os.Exit(1)
}
