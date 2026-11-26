// Command drbrain is the offline tool for the engine: validate and print the
// city, drive cars in a terminal, and run the pacing simulation.
//
// It exists so the engine is exercised through a real program and not only
// through tests. Three subcommands:
//
//	map    validate the city file and print it as ASCII glyph rows
//	play   drive cars manually, one tick at a time, in the terminal
//	sim    run the scripted bot and print a pacing table
//	perfect  run the planning driver
//	escalation  run many seeds and print per-month evidence
//
// `sim` is the one to reach for when asking whether the game is balanced rather
// than whether it is correct: it reports the queue depth against what the fleet
// can handle. See the README for how to read its columns — two of the headings
// (`tgt`, `cls`) do not mean what their names suggest.
//
// Nothing here writes to a save file; `play` and `sim` build a world in memory
// and throw it away.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "map":
		os.Exit(cmdMap(os.Args[2:]))
	case "play":
		os.Exit(cmdPlay(os.Args[2:]))
	case "sim":
		os.Exit(cmdSim(os.Args[2:]))
	case "perfect":
		os.Exit(cmdPerfect(os.Args[2:]))
	case "oracle":
		os.Exit(cmdOracle(os.Args[2:]))
	case "beam":
		os.Exit(cmdBeam(os.Args[2:]))
	case "escalation":
		os.Exit(cmdEscalation(os.Args[2:]))
	case "-h", "--help", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `drbrain — DrBrain Delivery engine tools

usage:
  drbrain map  [-f maps/city.json] [-reveal-all] [-stats]
      Validate the city and print it as ASCII. Unexplored districts show '?'.

  drbrain play [city.json]
      Drive cars in the terminal with manual controls, one tick at a time.

  drbrain sim [-f city.json] [-ticks N] [-every N] [-seed N] [-report text|json|none] [-out PATH]
      Run a scripted bot and print a pacing table. Use it to answer
      "is the queue starved or drowning?" with numbers. -report json (or -out)
      adds the per-month escalation report.

  drbrain perfect [-f city.json] [-ticks N] [-every N] [-seed N] [-v] [-handback] [-report text|json|none] [-out PATH]
      Run the planning driver (space-time routes, tour insertion, no head-on
      locks) and print the same table plus expiries by cause. The ceiling to
      read the sim's numbers against. -handback lets cars return late orders
      to the queue; deadlines are quoted once per order, so it buys no extra time.

  drbrain oracle [-f city.json] [-ticks N] [-every N] [-seed N] [-v] [-report text|json|none] [-out PATH]
      Run the planning driver with travel skipped: cars move along the plan
      instantly and pay its battery. Same engine, same spawner, same pay and
      reputation rules. An UPPER BOUND for any policy whose route lengths are
      the real ones, not an optimum: the order stream depends on which orders
      are live, so no offline exact answer exists.

  drbrain escalation [-driver sim|perfect] [-f city.json] [-ticks N] [-seeds 1..48] [-parallel N] [-out PATH]
      Run many seeds in parallel and print per-month means across them
      (deliveries, expiries, money, runway, fleet). -out writes the full JSON
      (every run plus mean/min/max/p10/p90 per month); "-" prints only JSON.

  drbrain beam [-driver perfect|oracle] [-f city.json] [-ticks N] [-seeds 1..8]
               [-width N] [-rounds N] [-out PATH]
      Beam search over the harness policy: every candidate tuning is scored on
      EVERY seed in -seeds and ranked by the mean, then by a full rollout on the
      real engine's World.Score(). One seed cannot separate a real gain from
      seed noise. Best tuning of this policy family in this budget, NOT an exact
      optimum: the order stream depends on which orders are live, so no offline
      exact answer exists. The winning tuning is evidence to propose against the
      defaults, not a change to make silently.

flags for map:
  -f           path to the city file (default maps/city.json)
  -reveal-all  reveal every district before printing
  -stats       print a reachability/capacity summary

ASCII legend:
  #  water      B  building   .  road      ,  ground
  D  depot      C  charger    K  kitchen   H  customer
  ?  unexplored               X  closed for street works
  1-9  car (by index, first nine only)
`)
}

func cmdMap(args []string) int {
	fs := flag.NewFlagSet("map", flag.ContinueOnError)
	path := fs.String("f", "maps/city.json", "path to city file")
	revealAll := fs.Bool("reveal-all", false, "reveal all districts")
	stats := fs.Bool("stats", false, "print reachability summary")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	city, cfg, err := engine.CityFromFile(*path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	fmt.Println(city.Summary())
	fmt.Println()

	if *revealAll {
		n := city.RevealAll()
		fmt.Printf("revealed %d hidden tiles\n\n", n)
	}

	cars := make([]engine.RenderCar, 0, len(cfg.InitialCars))
	for _, ic := range cfg.InitialCars {
		cars = append(cars, engine.RenderCar{Pos: ic.Pos})
	}
	fmt.Print(city.RenderASCII(cars))

	if *stats {
		fmt.Println()
		printStats(city, cfg)
	}
	return 0
}

func printStats(city *engine.City, cfg *engine.CityConfig) {
	fmt.Printf("hidden tiles: %d of %d\n", city.HiddenCount(), city.Width*city.Height)

	depot := cfg.Depots[0]
	reach := city.Reachable(depot.Pos)
	fmt.Printf("tiles reachable from %s: %d\n", depot.ID, len(reach))

	stranded := city.StrandedEntities()
	if len(stranded) == 0 {
		fmt.Println("stranded entities: none")
	} else {
		fmt.Printf("stranded entities: %v\n", stranded)
	}

	for _, k := range city.Kitchens {
		fmt.Printf("kitchen %-10s -> depot %3d steps\n", k.ID, city.Distance(depot.Pos, k.Pos))
	}
	for _, cu := range city.Customers {
		fmt.Printf("customer %-9s -> depot %3d steps\n", cu.ID, city.Distance(depot.Pos, cu.Pos))
	}
}
