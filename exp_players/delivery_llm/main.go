// Command llmplayer plays one live drbrain delivery session with a chat model
// making every business decision.
//
// Each turn the clock is paused and the model gets one request: the rules and
// the static city (a stable, cacheable prefix), then the turn — ledger, what
// happened, its own notebook and recent outcomes, the fleet, and every open
// order priced by the planner for each car and for a car of each class bought
// now. It replies with one strict-JSON action plan: assignments, moves,
// purchases, sales, a charger, a tier licence, its notebook, and when to wake.
// The harness executes the plan, routes the cars, and lets the clock run until
// the model's chosen tick or the first event it subscribed to.
//
// The planner computes; it decides nothing. Mechanics stay in code: routing
// and charging stops for the orders the model assigned, parking idle cars on a
// depot, and towing a car stranded with no charger in reach.
//
//	PLAY_ID=... PLAY_TOKEN=... go run . -turns 50
//
// Credentials come from .env or the environment: OPENCODEGO_KEY or
// OPENCODE_API_KEY. The model is required: a provider failure pauses and saves
// the session and exits non-zero.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

type config struct {
	id       string
	token    string
	url      string
	depot    string
	model    string
	effort   string
	turns    int
	slice    int
	until    int
	speed    int
	logLevel string
	dryRun   bool
	check    bool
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
	flag.StringVar(&cfg.name, "name", os.Getenv("PLAY_NAME"), `display name to give the session (or PLAY_NAME); a new session defaults to "llm · <model> · HHMMSS"`)
	flag.StringVar(&cfg.url, "url", envOr("PLAY_URL", "http://127.0.0.1:8181/graphql"), "GraphQL endpoint (or PLAY_URL)")
	flag.StringVar(&cfg.depot, "depot", envOr("PLAY_DEPOT", "d_main"), "depot id for purchases (or PLAY_DEPOT)")
	flag.StringVar(&cfg.model, "model", envOr("LLM_MODEL", DefaultModel), "OpenCode Go chat model id (or LLM_MODEL)")
	flag.StringVar(&cfg.effort, "effort", envOr("LLM_EFFORT", "low"), `reasoning effort: low, high or max ("" = provider default; or LLM_EFFORT)`)
	flag.IntVar(&cfg.turns, "turns", 12, "decision turns to play (one model call each)")
	flag.IntVar(&cfg.slice, "slice", 5, "ticks between wake-event checks and route upkeep while the clock runs")
	flag.IntVar(&cfg.until, "until", 0, "stop once the session reaches this tick (0 = stop after -turns)")
	flag.IntVar(&cfg.speed, "speed", 4, "clock speed while advancing")
	flag.StringVar(&cfg.logLevel, "log-level", envOr("LOG_LEVEL", "info"), "debug, info or error (info = plans and outcomes; debug adds the prompt; or LOG_LEVEL)")
	flag.BoolVar(&cfg.dryRun, "dry-run", false, "build the prompt, ask the model, print both and the plan, change nothing")
	flag.BoolVar(&cfg.check, "check", false, "read one existing session with -id/-token, print what the turn would see, and exit without calling the model or mutating")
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
	if cfg.slice < 1 || cfg.slice > 1000 {
		fatalf("slice must be in 1..1000")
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
	if cfg.check {
		if cfg.id == "" {
			fatalf("-check reads an existing session: pass PLAY_ID and PLAY_TOKEN (it must not create or mutate one)")
		}
		if err := checkSession(ctx, client, cfg); err != nil {
			fatalf("%v", err)
		}
		return
	}
	// Credentials first: a missing key must not leave an orphan session behind.
	llm, err := NewLLMClient(cfg.model, cfg.effort)
	if err != nil {
		fatalf("%v", err)
	}
	if cfg.id == "" {
		// Name at creation: the dashboard tells runs apart by name, and the
		// timestamp keeps same-model/same-city runs distinct.
		if cfg.name == "" {
			cfg.name = fmt.Sprintf("llm · %s · %s", cfg.model, time.Now().Format("150405"))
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
	llm.Session = sessionHeader(cfg.id)

	if err := run(ctx, client, llm, cfg); err != nil {
		fatalf("%v", err)
	}
}

func run(ctx context.Context, client *Client, llm *LLMClient, cfg config) error {
	debugf("session %s on %s, model %s effort %q, %d turns, %d-tick slices at %dx", cfg.id, cfg.url, llm.Model, llm.Effort, cfg.turns, cfg.slice, cfg.speed)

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
	rules, err := client.LoadCityRules(ctx, s.City.ID)
	if err != nil {
		// The game is still playable; the prompt only loses the economy numbers.
		errorf("city config unavailable (%v); the prompt carries no economy table", err)
	}

	mem := newMemory()
	since := max(0, s.Tick-50) // a resumed session shows its recent past
	woke := "Start of play."
	var runErr error
	reported := false
	var cost float64
	for turn := 1; turn <= cfg.turns; turn++ {
		if ctx.Err() != nil {
			break
		}
		if logRunOver(s) {
			reported = true
			break
		}
		if cfg.until > 0 && s.Tick >= cfg.until {
			infof("reached tick %d of %d; stopping", s.Tick, cfg.until)
			break
		}

		mem.observe(s)
		events, truncated, err := client.Events(ctx, since)
		if err != nil {
			errorf("turn %d: events: %v", turn, err)
		} else if truncated {
			debugf("turn %d: event feed truncated before tick %d", turn, since)
		}
		menu := buildMenu(s, rules, mem.quoted)
		spec := newPlanSpec(s, menu)
		schema, _ := spec.schema()
		system := systemRules + "\n\n" + staticCity(s, rules)
		user := turnText(TurnInput{Turn: turn, S: s, Menu: menu, Mem: mem, Events: events, Since: since, Woke: woke, Rules: rules})
		debugf("prompt for turn %d (tick %d):\n%s", turn, s.Tick, user)

		askCtx, cancel := context.WithTimeout(ctx, askTimeout(llm))
		plan, dropped, model, usage, content, err := llm.askPlan(askCtx, system, user, schema, spec)
		cancel()
		if err != nil {
			// The model is the decision maker. Without it there is no player:
			// stop, leave the session paused and saved, exit non-zero.
			errorf("turn %d: llm unavailable, stopping: %v", turn, err)
			runErr = fmt.Errorf("llm unavailable: %w", err)
			break
		}
		cost += usage.Cost
		infof("turn %d tick %d [%s, %d in (%d cached) + %d out (%d reasoning), list $%.5f]: %s",
			turn, s.Tick, model, usage.InputTokens, usage.CachedTokens, usage.OutputTokens, usage.ReasoningTokens, usage.Cost, plan.summary())
		infof("  read: %s", plan.Read)
		for _, d := range dropped {
			errorf("  plan: %s", d)
		}

		if cfg.dryRun {
			fmt.Println("--- system ---\n" + system)
			fmt.Println("--- user ---\n" + user)
			fmt.Println("--- reply ---\n" + content)
			break
		}

		start := s
		results, after, changed := Execute(ctx, client, s, plan, menu.Spots)
		for _, r := range results {
			infof("  act %s", r)
		}
		after, _ = drive(ctx, client, after, changed)

		s, woke = advance(ctx, client, after, plan, cfg)
		mem.record(turn, plan, results, dropped, start, s, woke)
		infof("  woke at tick %d: %s", s.Tick, woke)
		woke = "Woke: " + woke + "."
		since = start.Tick

		// An ended run is sealed: saving it only errors.
		if !s.RunOver {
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
	// Provider requests, not turns: a failed attempt still counts because it
	// spends quota.
	infof("llm calls this run: %d, list cost $%.4f", llm.Calls(), cost)
	return runErr
}

// advance runs the clock in slices until the plan's wake tick, the -until
// tick, or the first subscribed event. Between slices the clock is paused while
// the harness keeps routes going (charging stops, refused moves, a car that
// reached a stop) and checks the feed.
func advance(ctx context.Context, client *Client, s *Snapshot, plan Plan, cfg config) (*Snapshot, string) {
	w := newWaker(plan.WakeOn, s)
	target := s.Tick + plan.WakeIn
	if cfg.until > 0 && target > cfg.until {
		target = cfg.until
	}
	for s.Tick < target {
		if ctx.Err() != nil {
			return s, "interrupted"
		}
		n := min(cfg.slice, target-s.Tick)
		if err := client.SetSpeed(ctx, cfg.speed); err != nil {
			errorf("  resume failed: %v", err)
			// A sealed run refuses every mutation, pausing included. The stale
			// snapshot still looks live, so without this read the player would
			// keep paying for turns it can never act on.
			if fresh, serr := client.Session(ctx); serr == nil && fresh.RunOver {
				return fresh, "the run ended"
			}
			return s, "the clock could not be resumed"
		}
		next, err := client.WaitUntil(ctx, n)
		// Pause at once: a running clock expires the orders being decided on.
		if pauseErr := pause(client); pauseErr != nil && (next == nil || !next.RunOver) {
			errorf("  PANIC: could not pause session: %v", pauseErr)
		}
		if err != nil || next == nil {
			errorf("  waitUntil(%d) failed: %v", n, err)
			if fresh, serr := client.Session(ctx); serr == nil && fresh.RunOver {
				return fresh, "the run ended"
			}
			return s, "the clock could not be advanced"
		}
		// Feed rows carry the zero-based index of the tick being processed, so
		// this slice's events are the ones at prev.Tick and later.
		prev := s
		s = next
		if s.RunOver {
			return s, "the run ended"
		}
		var towed []string
		s, towed = drive(ctx, client, s, nil)
		events, _, err := client.Events(ctx, prev.Tick)
		if err != nil {
			errorf("  events: %v", err)
		}
		if why := w.check(prev, s, events, towed); why != "" {
			return s, why
		}
	}
	return s, fmt.Sprintf("the %d ticks you asked for passed", plan.WakeIn)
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

// pause stops the clock on a fresh context: the run context may already be
// canceled by Ctrl-C, and leaving a session running unattended is the one
// failure mode that cannot be undone.
func pause(client *Client) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return client.SetSpeed(ctx, 0)
}

// checkSession exercises the read path a turn depends on — snapshot decode,
// city config, planner menu, prompt render — against a live server without
// calling the model or changing the world. It exists because a schema or a
// city-config change breaks this player before the first paid turn otherwise.
func checkSession(ctx context.Context, client *Client, cfg config) error {
	s, err := client.Session(ctx)
	if err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	rules, rulesErr := client.LoadCityRules(ctx, s.City.ID)
	if rulesErr != nil {
		errorf("city config unavailable (%v); the prompt loses its economy table", rulesErr)
	}
	events, _, eventErr := client.Events(ctx, max(0, s.Tick-50))
	if eventErr != nil {
		errorf("events: %v", eventErr)
	}
	menu := buildMenu(s, rules, map[string]bool{})
	system := systemRules + "\n\n" + staticCity(s, rules)
	user := turnText(TurnInput{Turn: 0, S: s, Menu: menu, Mem: newMemory(), Events: events, Since: max(0, s.Tick-50), Woke: "check", Rules: rules})

	infof("check ok: session %s city %s tick %d mode %s tier %d pressure %.2f", s.ID, s.City.ID, s.Tick, s.Mode, s.Tier, s.Pressure)
	infof("  %d cars, %d open orders (%d pending), %d batches, %d disruptions (%d forecast), %d contract offers (%d active), %d churned customers",
		len(s.Cars), len(s.OpenOrders), len(s.PendingOrders()), len(s.Batches), len(s.Disruptions), len(s.Forecast), len(s.ContractOffers), len(s.ActiveContracts), len(s.ChurnedCustomers()))
	infof("  event feed %d rows; menu %d pending, %d movable, %d build spots; prompt %d system + %d turn bytes", len(events), len(menu.Pending), len(menu.Movable), len(menu.Spots), len(system), len(user))
	if logRunOver(s) {
		return nil
	}
	if logThreshold == levelDebug {
		infof("system prompt:\n%s", system)
		infof("turn prompt:\n%s", user)
	}
	return nil
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

// fatalf reports a startup or run-ending failure and exits non-zero.
func fatalf(format string, args ...any) {
	errorf("llmplayer: "+strings.TrimSpace(format), args...)
	os.Exit(1)
}
