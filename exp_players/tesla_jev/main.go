// Command telsajevplayer plays one live drbrain tesla session with Jev
// (TypeSafe System One) in the loop: fog window -> typed Jev questions -> a
// seen destination -> the shortest known route -> repeat. Jev decides where to
// go: which park to collect, when to charge and where, which edge to explore,
// and whether to restart after a lost run. The code only computes the route to
// that seen cell, drives it, and stops before the battery empties away from a
// charger. Routes never cross unknown ground.
//
// The session must be a fog session: the full grid is withheld, so the only
// map knowledge comes from the nearby window the run reveals. Give the player
// a session id and its owner token:
//
//	PLAY_ID=... PLAY_TOKEN=... go run . -max-moves 0
//
// Credentials come from .env or the environment: OPENCODEGO_KEY,
// OPENCODE_API_KEY or TYPESAFE_API_KEY. jev-1.13-free is the default model; if
// the key does not include it, the player falls back once to jev-1.14 and says
// so on stderr.
//
// Output is leveled: -log-level info (the default) prints the question asked to
// Jev, its answer, the move that followed and how the run ended; -log-level
// debug adds the state text Jev reads. Failures go to stderr as ERROR.
//
// By default the player keeps trying: every time a run ends without a win, Jev
// is asked whether to restart, and a restart keeps the explored map in process
// memory (only the driven trail is cleared). A victory stops the player: the
// winning run is the goal, and restarting would discard it. There is no
// persistent memory on disk. Ctrl-C stops the loop.
//
// Jev is required. A provider error stops the run: the session is left where
// it was, and the process exits non-zero. There is no planner-only mode,
// because a run without the decision maker measures a different player.
package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"syscall"
)

type config struct {
	id       string
	token    string
	url      string
	model    string
	fallback string
	name     string
	maxMoves int
	retries  int
	logLevel string
	dryRun   bool
}

func main() {
	cfg := config{}
	flag.StringVar(&cfg.id, "id", os.Getenv("PLAY_ID"), "session id to play (or PLAY_ID)")
	flag.StringVar(&cfg.token, "token", os.Getenv("PLAY_TOKEN"), "session owner token (or PLAY_TOKEN)")
	flag.StringVar(&cfg.url, "url", envOr("PLAY_URL", "http://127.0.0.1:8181/graphql"), "GraphQL endpoint (or PLAY_URL)")
	flag.StringVar(&cfg.model, "model", ModelJev113Free, "Jev model id")
	flag.StringVar(&cfg.fallback, "fallback", ModelJev114, `model used once if the provider rejects -model ("" disables)`)
	flag.StringVar(&cfg.name, "name", os.Getenv("PLAY_NAME"), "rename the session before playing (or PLAY_NAME); empty keeps its name")
	flag.IntVar(&cfg.maxMoves, "max-moves", 0, "stop after this many moves in one attempt (0 = until the engine ends the run)")
	flag.IntVar(&cfg.retries, "retries", -1, "maximum restarts after a run ends (-1 = keep trying until stopped)")
	flag.StringVar(&cfg.logLevel, "log-level", envOr("LOG_LEVEL", "info"), "debug, info or error (info = the questions and Jev's decisions; or LOG_LEVEL)")
	flag.BoolVar(&cfg.dryRun, "dry-run", false, "read the state, ask Jev for one move, print it, make no change")
	flag.Parse()

	if cfg.id == "" || cfg.token == "" {
		fatalf("a session id and owner token are required: pass -id and -token, or PLAY_ID and PLAY_TOKEN")
	}
	if cfg.maxMoves < 0 {
		fatalf("max-moves must be >= 0")
	}
	if cfg.retries < -1 {
		fatalf("retries must be >= -1 (-1 = keep trying)")
	}
	lvl, lerr := parseLevel(cfg.logLevel)
	if lerr != nil {
		fatalf("%v", lerr)
	}
	logThreshold = lvl

	// Ctrl-C stops between steps; the session is left wherever it was.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client := NewClient(cfg.url, cfg.id, cfg.token)
	jev, err := NewJevClient(cfg.model, cfg.fallback)
	if err != nil {
		fatalf("%v", err)
	}
	defer logUsage(jev)

	if err := play(ctx, client, jev, cfg); err != nil {
		fatalf("%v", err)
	}
}

// envOr returns the environment value or the default.
func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}
