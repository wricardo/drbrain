// Command mazesllmplayer plays one live drbrain mazes session with a chat model
// making every decision.
//
// Each turn the model gets one request: the rules and the action contract (a
// stable, cacheable system message), then the turn — the fogged level, every
// level already seen, the reachable targets with step counts and landing
// facts, the results of its last plan, its notebook and recent turns. It
// replies with one strict-JSON plan: a reading, up to eight actions
// (goto a target / step a direction / reset), and a note to itself.
//
// The harness computes facts and executes the plan. "goto" walks the shortest
// walk-only route to that entity and stops on it; a stair or portal is a
// destination, never a through-route, so the harness never chains effects.
// It never chooses a target or adds an action.
//
//	PLAY_ID=... PLAY_TOKEN=... go run . -turns 40
//
// Credentials come from .env or the environment: OPENCODEGO_KEY or
// OPENCODE_API_KEY. A provider failure stops the run non-zero; the session is
// left where it was.
package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"syscall"
)

type config struct {
	id          string
	token       string
	url         string
	model       string
	effort      string
	name        string
	turns       int
	planRetries int
	logLevel    string
	dryRun      bool
}

func main() {
	cfg := config{}
	flag.StringVar(&cfg.id, "id", os.Getenv("PLAY_ID"), "session id to play (or PLAY_ID)")
	flag.StringVar(&cfg.token, "token", os.Getenv("PLAY_TOKEN"), "session owner token (or PLAY_TOKEN)")
	flag.StringVar(&cfg.url, "url", envOr("PLAY_URL", "http://127.0.0.1:8181/graphql"), "GraphQL endpoint (or PLAY_URL)")
	flag.StringVar(&cfg.model, "model", envOr("LLM_MODEL", DefaultModel), "OpenCode Go chat model id (or LLM_MODEL)")
	flag.StringVar(&cfg.effort, "effort", envOr("LLM_EFFORT", "low"), `reasoning effort: low, high or max ("" = provider default; or LLM_EFFORT)`)
	flag.StringVar(&cfg.name, "name", os.Getenv("PLAY_NAME"), "rename the session before playing (or PLAY_NAME)")
	flag.IntVar(&cfg.turns, "turns", 40, "decision turns to play (one model call each)")
	flag.IntVar(&cfg.planRetries, "plan-retries", 1, "extra model calls per turn when the reply is not a valid plan")
	flag.StringVar(&cfg.logLevel, "log-level", envOr("LOG_LEVEL", "info"), "debug, info or error (info = plans and results; debug adds the prompt)")
	flag.BoolVar(&cfg.dryRun, "dry-run", false, "build the prompt, ask the model for one plan, print it, change nothing")
	flag.Parse()

	if cfg.id == "" || cfg.token == "" {
		fatalf("a session id and owner token are required: pass -id and -token, or PLAY_ID and PLAY_TOKEN")
	}
	if cfg.turns <= 0 {
		fatalf("turns must be > 0")
	}
	if cfg.planRetries < 0 {
		fatalf("plan-retries must be >= 0")
	}
	lvl, err := parseLevel(cfg.logLevel)
	if err != nil {
		fatalf("%v", err)
	}
	logThreshold = lvl

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client := NewClient(cfg.url, cfg.id, cfg.token)
	llm, err := NewLLMClient(cfg.model, cfg.effort, cfg.id)
	if err != nil {
		fatalf("%v", err)
	}
	defer logUsage(llm)

	if err := play(ctx, client, llm, cfg); err != nil {
		fatalf("%v", err)
	}
}
