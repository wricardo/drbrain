package graph

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/jackc/pgx/v5/pgxpool"

	cityconfig "github.com/wricardo/drbrain/games/delivery/game/config"
	"github.com/wricardo/drbrain/games/delivery/game/engine"
	"github.com/wricardo/drbrain/games/delivery/game/session"
	"github.com/wricardo/drbrain/games/delivery/graph/generated"
	"github.com/wricardo/drbrain/platform/pgdb/pgtest"
)

// testHandler is the per-game executor used by resolver tests. Production
// serves the unified platform executor; this stays test-only.
func testHandler(mgr *session.Manager, catalog *cityconfig.Manager) http.Handler {
	srv := handler.New(generated.NewExecutableSchema(generated.Config{
		Resolvers: &Resolver{Mgr: mgr, Catalog: catalog},
	}))
	srv.AddTransport(transport.POST{})
	srv.AddTransport(transport.GET{})
	srv.AddTransport(transport.Options{})
	srv.Use(extension.Introspection{})
	return srv
}

// testRoute plans a shortest path across rendered glyph rows and returns the
// directions to drive.
//
// It reasons about the same rows the client receives, so it routes around
// buildings without knowing the map. Test-only: the engine has no pathfinding
// on the player's behalf by design (D1), and this must never grow into a game
// feature.
func testRoute(rows []string, from, to engine.Position) []engine.Direction {
	if from == to {
		return nil
	}
	walkable := func(p engine.Position) bool {
		if p.Y < 0 || p.Y >= len(rows) || p.X < 0 || p.X >= len(rows[p.Y]) {
			return false
		}
		switch rows[p.Y][p.X] {
		case '.', ',', 'D', 'C', 'K', 'H', 'h', '1', '2', '3', '4', '5', '6', '7', '8', '9':
			return true
		}
		return false
	}
	type node struct {
		p    engine.Position
		path []engine.Direction
	}
	seen := map[engine.Position]bool{from: true}
	queue := []node{{p: from}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, d := range engine.AllDirections {
			n, ok := cur.p.Neighbour(d)
			if !ok || seen[n] || !walkable(n) {
				continue
			}
			path := append(append([]engine.Direction(nil), cur.path...), d)
			if n == to {
				return path
			}
			seen[n] = true
			queue = append(queue, node{p: n, path: path})
		}
	}
	return nil
}

// newTestServer wires the real GraphQL handler over a fresh test schema.
func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	ts, _ := newTestServerAndManager(t)
	return ts
}

// newTestServerAndManager adds the live session manager to the plain test
// server so a test can step the world directly. The API has no manual tick:
// tests that need a later world state drive it the way the clock does.
func newTestServerAndManager(t *testing.T) (*httptest.Server, *session.Manager) {
	t.Helper()

	city, err := filepath.Abs(filepath.Join("..", "testdata", "maps", "city.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(city); err != nil {
		t.Fatalf("city file: %v", err)
	}
	pool := pgtest.Pool(t)
	cat := newCityCatalog(t, pool)
	mgr, err := session.NewManager(cat, pool)
	if err != nil {
		t.Fatalf("manager: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })

	ts := httptest.NewServer(testHandler(mgr, cat))
	t.Cleanup(ts.Close)
	return ts, mgr
}

// advanceTicks steps a live session's world n times, exactly as its clock
// does. Production exposes no manual tick; this is the test-only replacement
// used to reach later world states without waiting on wall-clock time.
func advanceTicks(t *testing.T, mgr *session.Manager, id string, n int) {
	t.Helper()
	sess, ok := mgr.Get(id)
	if !ok {
		t.Fatalf("session %q is not live", id)
	}
	sess.Do(func(w *engine.World) {
		for range n {
			w.Advance()
		}
	})
}

// newCityCatalog serves the repo's shipped city as builtin id "city" and, when
// pool is non-nil, the delivery PostgreSQL partition for community cities.
func newCityCatalog(t *testing.T, pool *pgxpool.Pool) *cityconfig.Manager {
	t.Helper()
	cat, err := cityconfig.Open(cityconfig.Options{
		BuiltinDir:    filepath.Dir(deliveryCityPath(t)),
		DefaultCityID: "city",
		Pool:          pool,
	})
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	return cat
}

// gqlResponse is the GraphQL envelope.
type gqlResponse struct {
	Data   json.RawMessage `json:"data"`
	Errors []struct {
		Message    string         `json:"message"`
		Extensions map[string]any `json:"extensions"`
	} `json:"errors"`
}

// query posts a GraphQL operation and returns the decoded envelope.
func query(t *testing.T, ts *httptest.Server, q string, vars map[string]any) gqlResponse {
	t.Helper()
	body, err := json.Marshal(map[string]any{"query": q, "variables": vars})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(ts.URL, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	var out gqlResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return out
}

// mustQuery fails the test on any GraphQL error and returns data.
func mustQuery(t *testing.T, ts *httptest.Server, q string, vars map[string]any, into any) {
	t.Helper()
	res := query(t, ts, q, vars)
	if len(res.Errors) > 0 {
		t.Fatalf("graphql errors: %v", res.Errors)
	}
	if into == nil {
		return
	}
	if err := json.Unmarshal(res.Data, into); err != nil {
		t.Fatalf("decode data: %v (raw: %s)", err, res.Data)
	}
}

// createSession starts a session over GraphQL and returns its owner token, the
// credential every state-changing mutation needs.
func createSession(t *testing.T, ts *httptest.Server, id string, seed int) string {
	t.Helper()
	var out struct {
		CreateSession struct {
			Session    struct{ ID string }
			OwnerToken string `json:"ownerToken"`
		}
	}
	mustQuery(t, ts, `mutation ($id: ID, $seed: String) {
		createSession(id: $id, seed: $seed) { session { id } ownerToken }
	}`, map[string]any{"id": id, "seed": strconv.Itoa(seed)}, &out)
	if out.CreateSession.Session.ID != id {
		t.Fatalf("created session id = %q, want %q", out.CreateSession.Session.ID, id)
	}
	if out.CreateSession.OwnerToken == "" {
		t.Fatal("createSession returned no owner token")
	}
	return out.CreateSession.OwnerToken
}

func TestHealthQuery(t *testing.T) {
	ts := newTestServer(t)
	var out struct {
		Health struct{ Status string }
	}
	mustQuery(t, ts, `{ health { status } }`, nil, &out)
	if out.Health.Status != "ok" {
		t.Fatalf("status = %q", out.Health.Status)
	}
}

func TestCreateSessionReturnsSnapshot(t *testing.T) {
	ts := newTestServer(t)
	var out struct {
		CreateSession struct {
			OwnerToken string `json:"ownerToken"`
			Session    struct {
				ID     string
				Tick   int
				Paused bool
				City   struct {
					Width  int
					Height int
					Rows   []string
					Hidden int `json:"hiddenTiles"`
				}
				Cars []struct {
					ID        string
					ClassName string `json:"className"`
					Battery   int
					State     string
				}
			}
		}
	}
	mustQuery(t, ts, `mutation { createSession(id: "t1", seed: "7") {
		ownerToken
		session {
			id tick paused
			city { width height rows hiddenTiles }
			cars { id className battery state }
		}
	} }`, nil, &out)

	if out.CreateSession.OwnerToken == "" {
		t.Error("createSession returned no owner token")
	}
	s := out.CreateSession.Session
	if s.ID != "t1" {
		t.Errorf("id = %q", s.ID)
	}
	// Sessions start paused: manual driving must not fight a live clock.
	if !s.Paused {
		t.Error("new session should be paused")
	}
	// The map is generated, so assert internal consistency rather than a
	// literal size: the rows returned must match the declared grid.
	if s.City.Width < 20 || s.City.Height < 20 {
		t.Errorf("size = %dx%d, want at least 20x20", s.City.Width, s.City.Height)
	}
	if len(s.City.Rows) != s.City.Height {
		t.Errorf("rows = %d, want %d", len(s.City.Rows), s.City.Height)
	}
	if s.City.Hidden == 0 {
		t.Error("expected hidden tiles in a fresh city")
	}
	if len(s.Cars) != 1 {
		t.Fatalf("cars = %d", len(s.Cars))
	}
	if s.Cars[0].ClassName != "scooter" {
		t.Errorf("className = %q", s.Cars[0].ClassName)
	}
	if s.Cars[0].State != "IDLE" {
		t.Errorf("state = %q, want IDLE", s.Cars[0].State)
	}
}

// TestCreateSessionNamesTheSave covers displayName on createSession: the name is
// set with the session, so no second rename is needed, and a blank name leaves
// the save unnamed (views fall back to the city name).
func TestCreateSessionNamesTheSave(t *testing.T) {
	ts := newTestServer(t)
	var out struct {
		CreateSession struct {
			Session struct {
				ID          string
				DisplayName string `json:"displayName"`
			}
			OwnerToken string `json:"ownerToken"`
		}
	}
	mustQuery(t, ts, `mutation { createSession(id: "named", seed: "3", displayName: "  Rush hour  ") {
		ownerToken
		session { id displayName }
	} }`, nil, &out)
	if got := out.CreateSession.Session.DisplayName; got != "Rush hour" {
		t.Errorf("created displayName = %q, want trimmed %q", got, "Rush hour")
	}

	// Persisted, not just echoed in memory: evict (save + unload) and read the
	// save back from the store.
	mustQuery(t, ts, `mutation ($t: String) { evictSession(id: "named", ownerToken: $t) }`,
		map[string]any{"t": out.CreateSession.OwnerToken}, nil)
	var read struct {
		Session struct {
			DisplayName string `json:"displayName"`
		}
	}
	mustQuery(t, ts, `{ session(id: "named") { displayName } }`, nil, &read)
	if got := read.Session.DisplayName; got != "Rush hour" {
		t.Errorf("stored displayName = %q, want %q", got, "Rush hour")
	}

	var blank struct {
		CreateSession struct {
			Session struct {
				DisplayName string `json:"displayName"`
			}
		}
	}
	mustQuery(t, ts, `mutation { createSession(id: "unnamed", seed: "3", displayName: "   ") {
		session { displayName }
	} }`, nil, &blank)
	if got := blank.CreateSession.Session.DisplayName; got != "" {
		t.Errorf("blank displayName = %q, want empty", got)
	}
}

func TestMoveQueuesAndWorldStepApplies(t *testing.T) {
	ts, mgr := newTestServerAndManager(t)
	tok := createSession(t, ts, "m1", 1)
	_ = tok

	var before struct {
		Session struct {
			Cars []struct{ X, Y int }
		}
	}
	mustQuery(t, ts, `query { session(id: "m1") { cars { x y } } }`, nil, &before)
	startX, startY := before.Session.Cars[0].X, before.Session.Cars[0].Y

	// Queue only: position must not change.
	var queued struct {
		MoveCar struct {
			X, Y        int
			QueuedMove  *string  `json:"queuedMove"`
			QueuedMoves []string `json:"queuedMoves"`
		}
	}
	mustQuery(t, ts, `mutation { moveCar(id: "m1", carId: "car_1", directions: [SOUTH]`+`, ownerToken: "`+tok+`") {
		x y queuedMove queuedMoves
	} }`, nil, &queued)
	c := queued.MoveCar
	if c.X != startX || c.Y != startY {
		t.Fatalf("car moved on command: (%d,%d) -> (%d,%d)", startX, startY, c.X, c.Y)
	}
	if c.QueuedMove == nil || *c.QueuedMove != "SOUTH" {
		t.Fatalf("queuedMove = %v, want SOUTH", c.QueuedMove)
	}
	if len(c.QueuedMoves) != 1 || c.QueuedMoves[0] != "SOUTH" {
		t.Fatalf("queuedMoves = %v, want [SOUTH]", c.QueuedMoves)
	}

	// A second command appends: the backlog is two steps, head still SOUTH.
	mustQuery(t, ts, `mutation { moveCar(id: "m1", carId: "car_1", directions: [SOUTH]`+`, ownerToken: "`+tok+`") {
		queuedMove queuedMoves
	} }`, nil, &queued)
	c = queued.MoveCar
	if c.QueuedMove == nil || *c.QueuedMove != "SOUTH" || len(c.QueuedMoves) != 2 {
		t.Fatalf("after second command queuedMove = %v, queuedMoves = %v, want SOUTH and two steps", c.QueuedMove, c.QueuedMoves)
	}

	// One world step applies the head and promotes the tail.
	var after struct {
		Session struct {
			Tick int
			Cars []struct {
				X, Y        int
				Battery     int
				QueuedMove  *string  `json:"queuedMove"`
				QueuedMoves []string `json:"queuedMoves"`
			}
		}
	}
	advanceTicks(t, mgr, "m1", 1)
	mustQuery(t, ts, `query { session(id: "m1") { tick cars { x y battery queuedMove queuedMoves } } }`, nil, &after)
	if after.Session.Tick != 1 {
		t.Errorf("tick = %d, want 1", after.Session.Tick)
	}
	if after.Session.Cars[0].Y != startY+1 {
		t.Errorf("y after step = %d, want %d", after.Session.Cars[0].Y, startY+1)
	}
	if len(after.Session.Cars[0].QueuedMoves) != 1 || after.Session.Cars[0].QueuedMoves[0] != "SOUTH" {
		t.Errorf("queuedMoves after step = %v, want [SOUTH]", after.Session.Cars[0].QueuedMoves)
	}

	// clearMoves drops the rest, so the next tick moves nothing.
	var cleared struct {
		ClearMoves struct {
			QueuedMove  *string  `json:"queuedMove"`
			QueuedMoves []string `json:"queuedMoves"`
		}
	}
	mustQuery(t, ts, `mutation { clearMoves(id: "m1", carId: "car_1"`+`, ownerToken: "`+tok+`") {
		queuedMove queuedMoves
	} }`, nil, &cleared)
	if cleared.ClearMoves.QueuedMove != nil || len(cleared.ClearMoves.QueuedMoves) != 0 {
		t.Fatalf("after clear queuedMove = %v, queuedMoves = %v, want empty", cleared.ClearMoves.QueuedMove, cleared.ClearMoves.QueuedMoves)
	}
	advanceTicks(t, mgr, "m1", 1)
	var still struct {
		Session struct {
			Cars []struct{ Y int }
		}
	}
	mustQuery(t, ts, `query { session(id: "m1") { cars { y } } }`, nil, &still)
	if still.Session.Cars[0].Y != startY+1 {
		t.Errorf("y after cleared step = %d, want %d (no queued step)", still.Session.Cars[0].Y, startY+1)
	}
}

// TestMoveCarQueuesRoute covers the batched form: one mutation queues a whole
// path, so a client does not need one call — or a batch of aliased mutations —
// per tile. A route that would overflow the 64-step cap queues nothing.
func TestMoveCarQueuesRoute(t *testing.T) {
	ts, mgr := newTestServerAndManager(t)
	tok := createSession(t, ts, "r1", 13)

	var before struct {
		Session struct {
			Cars []struct{ X, Y int }
		}
	}
	mustQuery(t, ts, `query { session(id: "r1") { cars { x y } } }`, nil, &before)
	startX, startY := before.Session.Cars[0].X, before.Session.Cars[0].Y

	var queued struct {
		MoveCar struct {
			X, Y        int
			QueuedMove  *string  `json:"queuedMove"`
			QueuedMoves []string `json:"queuedMoves"`
		}
	}
	mustQuery(t, ts, `mutation { moveCar(id: "r1", carId: "car_1", directions: [EAST, EAST, SOUTH, SOUTH]`+`, ownerToken: "`+tok+`") {
		x y queuedMove queuedMoves
	} }`, nil, &queued)
	c := queued.MoveCar
	if c.X != startX || c.Y != startY {
		t.Fatalf("route moved the car on command: (%d,%d) -> (%d,%d)", startX, startY, c.X, c.Y)
	}
	if c.QueuedMove == nil || *c.QueuedMove != "EAST" {
		t.Fatalf("queuedMove = %v, want EAST", c.QueuedMove)
	}
	want := []string{"EAST", "EAST", "SOUTH", "SOUTH"}
	if len(c.QueuedMoves) != len(want) {
		t.Fatalf("queuedMoves = %v, want %v", c.QueuedMoves, want)
	}
	for i, dir := range want {
		if c.QueuedMoves[i] != dir {
			t.Fatalf("queuedMoves = %v, want %v", c.QueuedMoves, want)
		}
	}

	// The route runs one step per tick, in order.
	advanceTicks(t, mgr, "r1", 2)
	var stepped struct {
		Session struct {
			Cars []struct {
				X, Y        int
				QueuedMove  *string  `json:"queuedMove"`
				QueuedMoves []string `json:"queuedMoves"`
			}
		}
	}
	mustQuery(t, ts, `query { session(id: "r1") { cars { x y queuedMove queuedMoves } } }`, nil, &stepped)
	if stepped.Session.Cars[0].X != startX+2 {
		t.Errorf("x after two steps = %d, want %d", stepped.Session.Cars[0].X, startX+2)
	}
	if got := stepped.Session.Cars[0].QueuedMoves; len(got) != 2 || got[0] != "SOUTH" {
		t.Errorf("queuedMoves after two steps = %v, want the SOUTH tail", got)
	}

	// An empty route is a caller bug, not a silent no-op.
	res := query(t, ts, `mutation { moveCar(id: "r1", carId: "car_1", directions: []`+`, ownerToken: "`+tok+`") { id } }`, nil)
	if code := cityErrCode(res); code != codeInvalidArgument {
		t.Fatalf("empty route code = %q, want %s", code, codeInvalidArgument)
	}

	// A route that does not fit the cap queues nothing at all, so a rejected
	// batch cannot leave half a plan behind.
	var queuedNow struct {
		Session struct {
			Cars []struct {
				QueuedMoves []string `json:"queuedMoves"`
			}
		}
	}
	mustQuery(t, ts, `query { session(id: "r1") { cars { queuedMoves } } }`, nil, &queuedNow)
	have := len(queuedNow.Session.Cars[0].QueuedMoves)
	overflow := `mutation { moveCar(id: "r1", carId: "car_1", directions: [`
	for i := range 65 {
		if i > 0 {
			overflow += ", "
		}
		overflow += "EAST"
	}
	overflow += `]` + `, ownerToken: "` + tok + `") { queuedMoves } }`
	res = query(t, ts, overflow, nil)
	if code := cityErrCode(res); code != codeLimitReached {
		t.Fatalf("overflowing route code = %q, want %s", code, codeLimitReached)
	}
	var after struct {
		Session struct {
			Cars []struct {
				QueuedMoves []string `json:"queuedMoves"`
			}
		}
	}
	mustQuery(t, ts, `query { session(id: "r1") { cars { queuedMoves } } }`, nil, &after)
	if got := len(after.Session.Cars[0].QueuedMoves); got != have {
		t.Fatalf("rejected route changed the queue: %d steps, want the %d already there", got, have)
	}
}

func TestFullDeliveryThroughGraphQL(t *testing.T) {
	ts, mgr := newTestServerAndManager(t)
	tok := createSession(t, ts, "d1", 5)
	_ = tok

	// Let the first world step spawn an order.
	advanceTicks(t, mgr, "d1", 1)
	var ticked struct {
		Session struct {
			Orders []struct {
				ID       string
				State    string
				ItemName string `json:"itemName"`
				// Both endpoints arrive as objects, so the test routes straight
				// off the order — the whole point of the fields.
				Kitchen struct {
					ID   string
					Name string
					X, Y int
				}
				Customer struct {
					ID   string
					Name string
					X, Y int
				}
			}
		}
	}
	mustQuery(t, ts, `query { session(id: "d1") { orders { id state itemName kitchen { id name x y } customer { id name x y } } } }`, nil, &ticked)
	if len(ticked.Session.Orders) == 0 {
		t.Fatal("no order spawned")
	}
	o := ticked.Session.Orders[0]
	if o.ItemName == "" || o.Kitchen.ID == "" || o.Kitchen.Name == "" || o.Customer.ID == "" || o.Customer.Name == "" {
		t.Fatalf("order missing display data: %+v", o)
	}

	var assigned struct {
		AssignOrder struct {
			Orders []struct{ State string }
		}
	}
	mustQuery(t, ts, `mutation { assignOrder(id: "d1", orderId: "`+o.ID+`", carId: "car_1"`+`, ownerToken: "`+tok+`") {
		orders { state }
	} }`, nil, &assigned)

	drive := func(dir string) {
		mustQuery(t, ts, `mutation { moveCar(id: "d1", carId: "car_1", directions: [`+dir+`]`+`, ownerToken: "`+tok+`") { id } }`, nil, nil)
		advanceTicks(t, mgr, "d1", 1)
	}

	// Read the city once: rows let the test plan a real route, and the entity
	// lists give the target coordinates. Hardcoding "EAST EAST" would pin this
	// test to one layout, and the city file is edited by hand.
	var view struct {
		Session struct {
			City struct {
				Rows     []string
				Kitchens []struct {
					ID   string
					X, Y int
				}
				Customers []struct {
					ID   string
					X, Y int
				}
			}
			Cars []struct{ X, Y int }
		}
	}
	mustQuery(t, ts, `query { session(id: "d1") { city { rows kitchens { id x y } customers { id x y } } cars { x y } } }`, nil, &view)

	// The order already carries both endpoints: no second lookup into the city.
	kx, ky, cx, cy := o.Kitchen.X, o.Kitchen.Y, o.Customer.X, o.Customer.Y
	if kx == 0 && ky == 0 || cx == 0 && cy == 0 {
		t.Fatalf("order endpoints missing coordinates: kitchen=(%d,%d) customer=(%d,%d)", kx, ky, cx, cy)
	}

	// driveTo follows a BFS route across the rendered grid, one queued step at
	// a time, so it goes around buildings exactly as a player would.
	driveTo := func(toX, toY int) {
		from := engine.Position{X: view.Session.Cars[0].X, Y: view.Session.Cars[0].Y}
		path := testRoute(view.Session.City.Rows, from, engine.Position{X: toX, Y: toY})
		if len(path) == 0 {
			t.Fatalf("no route from %v to (%d,%d)", from, toX, toY)
		}
		for _, d := range path {
			drive(strings.ToUpper(string(d)))
		}
		// Keep the local copy of the position in step for the next leg.
		view.Session.Cars[0].X, view.Session.Cars[0].Y = toX, toY
	}

	driveTo(kx, ky)

	var picked struct {
		Session struct {
			Orders []struct {
				State string
				Paid  *int
			}
			Cars []struct {
				Cargo []string
			}
		}
	}
	mustQuery(t, ts, `query { session(id: "d1") { orders { state paid } cars { cargo } } }`, nil, &picked)
	if picked.Session.Orders[0].State != "PICKED_UP" {
		t.Fatalf("state after kitchen = %q, want PICKED_UP", picked.Session.Orders[0].State)
	}
	if len(picked.Session.Cars[0].Cargo) != 1 {
		t.Fatalf("cargo = %v", picked.Session.Cars[0].Cargo)
	}

	driveTo(cx, cy)

	var done struct {
		Session struct {
			Orders []struct {
				ID    string
				State string
				Paid  *int
			}
			Cars []struct {
				ID string
			}
			Ledger struct {
				Deliveries  int
				Money       int
				CashEntries []struct {
					Kind    string
					Amount  int
					Balance int
					CarID   *string
					OrderID *string
				}
			}
		}
	}
	mustQuery(t, ts, `query { session(id: "d1") {
		orders { id state paid }
		cars { id }
		ledger { deliveries money cashEntries { kind amount balance carId orderId } }
	} }`, nil, &done)

	// The order list is newest-first, so index 0 may be a later order. Find the
	// one this test actually drove.
	var state string
	var paid *int
	for _, x := range done.Session.Orders {
		if x.ID == o.ID {
			state = x.State
			paid = x.Paid
		}
	}
	if state != "DONE" {
		t.Fatalf("final state = %q, want DONE", state)
	}
	if done.Session.Ledger.Deliveries != 1 {
		t.Errorf("deliveries = %d, want 1", done.Session.Ledger.Deliveries)
	}
	if done.Session.Ledger.Money <= 0 {
		t.Errorf("money = %d, want > 0", done.Session.Ledger.Money)
	}

	// The statement is the API half of the feature: one delivery row, tagged
	// with the delivering car and the order, and its running balance must
	// agree with the ledger's money.
	entries := done.Session.Ledger.CashEntries
	if len(entries) != 1 {
		t.Fatalf("cash entries = %d, want the delivery only: %+v", len(entries), entries)
	}
	e := entries[0]
	if e.Kind != "DELIVERY" {
		t.Errorf("cash kind = %q, want DELIVERY", e.Kind)
	}
	if paid == nil || e.Amount != *paid {
		t.Errorf("cash amount = %d, want the order payment %v", e.Amount, paid)
	}
	if e.Balance != done.Session.Ledger.Money {
		t.Errorf("cash balance = %d, want money %d", e.Balance, done.Session.Ledger.Money)
	}
	if e.CarID == nil || *e.CarID != done.Session.Cars[0].ID {
		t.Errorf("cash car = %v, want %q", e.CarID, done.Session.Cars[0].ID)
	}
	if e.OrderID == nil || *e.OrderID != o.ID {
		t.Errorf("cash order = %v, want %q", e.OrderID, o.ID)
	}
}

func TestCarViewWindow(t *testing.T) {
	ts := newTestServer(t)
	tok := createSession(t, ts, "w1", 1)
	_ = tok

	var out struct {
		CarView struct {
			OriginX, OriginY int
			RowSpan, ColSpan int
			Rows             []string
			Car              struct{ ID string }
			VisibleCars      []struct{ ID string }
		}
	}
	mustQuery(t, ts, `query { carView(id: "w1", carId: "car_1", radius: 2) {
		originX originY rowSpan colSpan rows
		car { id }
		visibleCars { id }
	} }`, nil, &out)

	w := out.CarView
	if w.RowSpan != 5 || w.ColSpan != 5 {
		t.Errorf("span = %dx%d, want 5x5", w.RowSpan, w.ColSpan)
	}
	if len(w.Rows) != w.RowSpan {
		t.Errorf("rows = %d, want %d", len(w.Rows), w.RowSpan)
	}
	for _, r := range w.Rows {
		if len([]rune(r)) != w.ColSpan {
			t.Errorf("row %q has %d cols, want %d", r, len([]rune(r)), w.ColSpan)
		}
	}
	if w.Car.ID != "car_1" {
		t.Errorf("car = %q", w.Car.ID)
	}
	if len(w.VisibleCars) == 0 {
		t.Error("the car itself should be visible in its own window")
	}
}

func TestCarViewRejectsUnknownCar(t *testing.T) {
	ts := newTestServer(t)
	tok := createSession(t, ts, "w2", 1)
	_ = tok

	res := query(t, ts, `query { carView(id: "w2", carId: "nope") { rowSpan } }`, nil)
	if len(res.Errors) == 0 {
		t.Fatal("expected an error for an unknown car")
	}
	if !contains(res.Errors[0].Message, "not_found") {
		t.Errorf("error message = %q, want a not_found code", res.Errors[0].Message)
	}
}

func TestUnknownSessionIsNotFound(t *testing.T) {
	ts := newTestServer(t)
	res := query(t, ts, `query { session(id: "does-not-exist") { id } }`, nil)
	if len(res.Errors) == 0 {
		t.Fatal("expected an error for a missing session")
	}
	if !contains(res.Errors[0].Message, "not_found") {
		t.Errorf("message = %q", res.Errors[0].Message)
	}
}

func TestSessionsListIsNeverNull(t *testing.T) {
	ts := newTestServer(t)
	var out struct {
		Sessions []struct{ ID string }
	}
	mustQuery(t, ts, `query { sessions { id } }`, nil, &out)
	// An empty list must decode as [] rather than erroring on null.
	if out.Sessions == nil {
		t.Fatal("sessions returned null; expected an empty list")
	}
}

func TestBuyCarRejectedWhenLocked(t *testing.T) {
	ts := newTestServer(t)
	tok := createSession(t, ts, "b1", 1)
	_ = tok

	res := query(t, ts, `mutation { buyCar(id: "b1", className: "van"`+`, ownerToken: "`+tok+`") { id } }`, nil)
	if len(res.Errors) == 0 {
		t.Fatal("expected buying a locked class to fail")
	}
	if !contains(res.Errors[0].Message, "conflict") {
		t.Errorf("message = %q, want a conflict code", res.Errors[0].Message)
	}
}

func TestCityQueryRevealsEverything(t *testing.T) {
	ts := newTestServer(t)
	var out struct {
		City struct {
			Hidden int `json:"hiddenTiles"`
			Rows   []string
		}
	}
	mustQuery(t, ts, `query { city { hiddenTiles rows } }`, nil, &out)
	if out.City.Hidden != 0 {
		t.Errorf("hiddenTiles = %d, want 0 for the static preview", out.City.Hidden)
	}
	for _, r := range out.City.Rows {
		if contains(r, "?") {
			t.Fatal("city preview should not contain fog")
		}
	}
}

func TestSpeedValidation(t *testing.T) {
	ts := newTestServer(t)
	tok := createSession(t, ts, "s1", 1)
	_ = tok

	for _, sp := range []int{0, 1, 2, 4} {
		mustQuery(t, ts, `mutation { setSpeed(id: "s1", speed: `+itoa(sp)+``+`, ownerToken: "`+tok+`") { speed } }`, nil, nil)
	}
	res := query(t, ts, `mutation { setSpeed(id: "s1", speed: 99`+`, ownerToken: "`+tok+`") { speed } }`, nil)
	if len(res.Errors) == 0 {
		t.Fatal("speed 99 should be rejected")
	}
}

func TestEventsSinceTick(t *testing.T) {
	ts, mgr := newTestServerAndManager(t)
	tok := createSession(t, ts, "e1", 1)

	// The feed carries outcomes, not every tick: a tow is one, so two tows
	// with a gap between them give a known tick for each row.
	tow := `mutation { towCar(id: "e1", carId: "car_1", ownerToken: "` + tok + `") { id } }`
	mustQuery(t, ts, tow, nil, nil)
	advanceTicks(t, mgr, "e1", 3)
	mustQuery(t, ts, tow, nil, nil)
	advanceTicks(t, mgr, "e1", 1)

	var all struct {
		Events struct{ Events []struct{ Tick int } }
	}
	mustQuery(t, ts, `query { events(id: "e1", sinceTick: 0) { events { tick } } }`, nil, &all)
	if len(all.Events.Events) < 2 {
		t.Fatalf("events after two tows = %v, want both reported", all.Events.Events)
	}

	var later struct {
		Events struct{ Events []struct{ Tick int } }
	}
	mustQuery(t, ts, `query { events(id: "e1", sinceTick: 2) { events { tick } } }`, nil, &later)
	for _, e := range later.Events.Events {
		if e.Tick < 2 {
			t.Errorf("event at tick %d is older than sinceTick 2", e.Tick)
		}
	}
	if len(later.Events.Events) >= len(all.Events.Events) {
		t.Error("sinceTick should filter out older events")
	}
}

func TestPersistAcrossReload(t *testing.T) {
	ts, mgr := newTestServerAndManager(t)
	tok := createSession(t, ts, "p1", 11)
	_ = tok
	advanceTicks(t, mgr, "p1", 10)
	mustQuery(t, ts, `mutation { saveSession(id: "p1"`+`, ownerToken: "`+tok+`") { tick } }`, nil, nil)
	mustQuery(t, ts, `mutation { evictSession(id: "p1"`+`, ownerToken: "`+tok+`") }`, nil, nil)

	var out struct {
		Session struct{ Tick int }
	}
	mustQuery(t, ts, `query { session(id: "p1") { tick } }`, nil, &out)
	if out.Session.Tick != 10 {
		t.Fatalf("tick after reload = %d, want 10", out.Session.Tick)
	}
}

func TestSchemaIntrospectionWorks(t *testing.T) {
	ts := newTestServer(t)
	var out struct {
		Schema struct {
			QueryType struct{ Name string } `json:"queryType"`
		} `json:"__schema"`
	}
	mustQuery(t, ts, `{ __schema { queryType { name } } }`, nil, &out)
	if out.Schema.QueryType.Name != "Query" {
		t.Fatalf("queryType = %q", out.Schema.QueryType.Name)
	}
}

// --- tiny helpers ----------------------------------------------------------

func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) && bytes.Contains([]byte(haystack), []byte(needle))
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [8]byte
	pos := len(b)
	for i > 0 {
		pos--
		b[pos] = byte('0' + i%10)
		i /= 10
	}
	return string(b[pos:])
}

func TestCarViewClampsAtMapEdge(t *testing.T) {
	ts := newTestServer(t)
	tok := createSession(t, ts, "edge", 1)
	_ = tok

	// The starter car sits at (2,2), so a radius of 5 must be clamped by the
	// grid rather than producing negative origins or short rows.
	var out struct {
		CarView struct {
			OriginX, OriginY int
			RowSpan, ColSpan int
			Rows             []string
		}
	}
	mustQuery(t, ts, `query { carView(id: "edge", carId: "car_1", radius: 5) {
		originX originY rowSpan colSpan rows
	} }`, nil, &out)

	w := out.CarView
	if w.OriginX < 0 || w.OriginY < 0 {
		t.Errorf("origin (%d,%d) must not be negative", w.OriginX, w.OriginY)
	}
	if w.RowSpan != len(w.Rows) {
		t.Errorf("rowSpan %d != rows %d", w.RowSpan, len(w.Rows))
	}
	for i, r := range w.Rows {
		if got := len([]rune(r)); got != w.ColSpan {
			t.Errorf("row %d has %d cols, want %d: %q", i, got, w.ColSpan, r)
		}
	}
}

func TestCarViewRadiusIsClamped(t *testing.T) {
	ts := newTestServer(t)
	tok := createSession(t, ts, "r", 1)
	_ = tok

	var out struct {
		CarView struct{ RowSpan int }
	}
	// A huge radius must not try to render the whole map.
	mustQuery(t, ts, `query { carView(id: "r", carId: "car_1", radius: 99) { rowSpan } }`, nil, &out)
	if out.CarView.RowSpan > 21 {
		t.Errorf("rowSpan = %d; radius should clamp to 10 (max 21 rows)", out.CarView.RowSpan)
	}
}

func TestCarViewRejectsNegativeRadius(t *testing.T) {
	ts := newTestServer(t)
	tok := createSession(t, ts, "neg", 1)
	_ = tok
	res := query(t, ts, `query { carView(id: "neg", carId: "car_1", radius: -1) { rowSpan } }`, nil)
	if len(res.Errors) == 0 {
		t.Fatal("expected a negative radius to be rejected")
	}
}

// TestCashEntriesConvertEveryKind guards the engine-to-enum boundary. A kind
// with no schema member would marshal as an invalid enum and fail the whole
// snapshot subscription, not just one row, so every engine kind is checked.
func TestCashEntriesConvertEveryKind(t *testing.T) {
	kinds := []engine.CashEntryKind{
		engine.CashOpening,
		engine.CashDelivery,
		engine.CashLateDelivery,
		engine.CashOrderFine,
		engine.CashWage,
		engine.CashMaintenance,
		engine.CashRent,
		engine.CashAutomation,
		engine.CashInterest,
		engine.CashCharging,
		engine.CashTow,
		engine.CashCarPurchase,
		engine.CashBuild,
		engine.CashGrant,
	}
	views := make([]session.CashEntryView, 0, len(kinds))
	for i, k := range kinds {
		views = append(views, session.CashEntryView{
			Seq: i + 1, Tick: int64(i), Kind: string(k),
			Category: string(k.Category()),
			Amount:   -i - 1, Balance: 100 - i, Memo: "memo",
		})
	}
	out := cashEntriesFrom(views)
	if len(out) != len(views) {
		t.Fatalf("converted %d entries, want %d", len(out), len(views))
	}
	for i, e := range out {
		if !e.Kind.IsValid() {
			t.Errorf("kind %q (%s) is not a schema enum member", e.Kind, kinds[i])
		}
		if !e.Category.IsValid() {
			t.Errorf("category %q (%s) is not a schema enum member", e.Category, kinds[i])
		}
		if e.Seq != views[i].Seq || e.Amount != views[i].Amount || e.Balance != views[i].Balance {
			t.Errorf("entry %d lost fields: %+v", i, e)
		}
	}
}

// TestMonthsConvertEveryCategory guards the monthly report at the same enum
// boundary: a category the schema does not know would fail the whole snapshot.
func TestMonthsConvertEveryCategory(t *testing.T) {
	categories := []engine.CashCategory{
		engine.CashCategoryOpening,
		engine.CashCategoryDeliveryIncome,
		engine.CashCategoryRewards,
		engine.CashCategoryOrderFines,
		engine.CashCategoryOperations,
		engine.CashCategoryCharging,
		engine.CashCategoryTows,
		engine.CashCategoryCarPurchases,
		engine.CashCategoryBuilds,
		engine.CashCategoryOther,
	}
	month := session.MonthView{
		Index: 3, StartTick: 1200, EndTick: 1799, Income: 100, Expenses: 40, Net: 60,
	}
	for _, c := range categories {
		month.Categories = append(month.Categories, session.MonthCategoryView{
			Category: string(c), Income: 10, Expenses: 4,
		})
	}
	out := monthsFrom([]session.MonthView{month})
	if len(out) != 1 {
		t.Fatalf("months = %d, want 1", len(out))
	}
	if out[0].Index != 3 || out[0].Net != 60 || len(out[0].Categories) != len(categories) {
		t.Fatalf("month lost fields: %+v", out[0])
	}
	for i, c := range out[0].Categories {
		if !c.Category.IsValid() {
			t.Errorf("category %q (%s) is not a schema enum member", c.Category, categories[i])
		}
	}
}

// TestRejectClosedIsMapped guards the closure reject reason crossing the
// GraphQL boundary. rejectFrom is the only translation point between the
// engine's string reasons and the schema enum, and a missing case silently
// degrades to null -- the client sees "no reason" for a move that was refused.
func TestRejectClosedIsMapped(t *testing.T) {
	// Every engine RejectReason must have an enum member. A missing mapping is
	// invisible: convert.go quietly omits the field, so the client sees a null
	// lastReject and reads it as "the move was legal".
	for _, reason := range []string{
		string(engine.RejectBadDirection),
		string(engine.RejectOffGrid),
		string(engine.RejectBlocked),
		string(engine.RejectNoBattery),
		string(engine.RejectClosed),
		string(engine.RejectOccupied),
		string(engine.RejectTowed),
	} {
		if _, ok := rejectFrom(reason); !ok {
			t.Errorf("rejectFrom(%q) is unmapped; the enum has a case for it", reason)
		}
	}
}

// TestMetricHistoryQuery exercises every projection-backed analytics series
// through the generated executor.
func TestMetricHistoryQuery(t *testing.T) {
	ts, mgr := newTestServerAndManager(t)
	token := createSession(t, ts, "metric-hist", 5)
	advanceTicks(t, mgr, "metric-hist", 50)
	mustQuery(t, ts, `mutation ($id: ID!, $token: String) {
		saveSession(id: $id, ownerToken: $token) { tick }
	}`, map[string]any{"id": "metric-hist", "token": token}, nil)

	type series struct {
		SessionID string `json:"sessionId"`
		CityID    string `json:"cityId"`
		Points    []struct {
			Tick  int
			Value float64
		}
	}
	var out struct {
		Money      []series `json:"money"`
		Boxes      []series `json:"boxes"`
		Reputation []series `json:"reputation"`
		Deliveries []series `json:"deliveries"`
	}
	mustQuery(t, ts, `query ($ids: [ID!]) {
		money: metricHistory(metric: MONEY, ids: $ids, maxPoints: 50) {
			sessionId
			cityId
			points { tick value }
		}
		boxes: metricHistory(metric: BOXES_DELIVERED, ids: $ids, maxPoints: 50) {
			sessionId
			cityId
			points { tick value }
		}
		reputation: metricHistory(metric: REPUTATION, ids: $ids, maxPoints: 50) {
			sessionId
			cityId
			points { tick value }
		}
		deliveries: metricHistory(metric: DELIVERIES, ids: $ids, maxPoints: 50) {
			sessionId
			cityId
			points { tick value }
		}
	}`, map[string]any{"ids": []string{"metric-hist"}}, &out)

	for name, rows := range map[string][]series{
		"money": out.Money, "boxes": out.Boxes, "reputation": out.Reputation, "deliveries": out.Deliveries,
	} {
		if len(rows) != 1 {
			t.Fatalf("%s series = %d, want 1", name, len(rows))
		}
		got := rows[0]
		if got.SessionID != "metric-hist" || got.CityID != "city" {
			t.Fatalf("%s series = %+v, want metric-hist/city", name, got)
		}
		if len(got.Points) < 2 {
			t.Fatalf("%s points = %d, want start and current", name, len(got.Points))
		}
		if first, last := got.Points[0], got.Points[len(got.Points)-1]; first.Tick != 0 || last.Tick != 50 {
			t.Fatalf("%s first/last = %+v/%+v, want ticks 0 and 50", name, first, last)
		}
	}
	if last := out.Money[0].Points[len(out.Money[0].Points)-1]; last.Value != 0 {
		t.Fatalf("money last = %+v, want 0", last)
	}
	if last := out.Boxes[0].Points[len(out.Boxes[0].Points)-1]; last.Value != 0 {
		t.Fatalf("boxes last = %+v, want 0 delivered", last)
	}
	if rep := out.Reputation[0].Points; rep[0].Value < 0 || rep[0].Value > 5 || rep[len(rep)-1].Value < 0 || rep[len(rep)-1].Value > 5 {
		t.Fatalf("reputation = %+v, want 0..5", rep)
	}
}

// tierSnapshot is the slice of the snapshot the tier tests read.
type tierSnapshot struct {
	Tier  int `json:"tier"`
	Tiers []struct {
		ID          string
		Index       int
		Applied     bool
		AppliedTick int `json:"appliedTick"`
		Eligible    bool
		Unmet       []string
		Unlocks     []string
	}
}

const tierFields = `tier tiers { id index applied appliedTick eligible unmet unlocks }`

// TestSnapshotExposesTiersAndTheyApplyWithTheClock pins the tier ladder as the
// API reports it. A tier is earned by play and applies itself the tick its
// requirements are met, so there is no buy mutation: the test walks the clock
// to the requirement and reads the applied tier back through GraphQL.
func TestSnapshotExposesTiersAndTheyApplyWithTheClock(t *testing.T) {
	ts, mgr := newTestServerAndManager(t)
	createSession(t, ts, "tier1", 1)

	var out struct{ Session tierSnapshot }
	mustQuery(t, ts, `query { session(id: "tier1") { `+tierFields+` } }`, nil, &out)
	s := out.Session
	if s.Tier != 0 || len(s.Tiers) < 2 {
		t.Fatalf("tier %d with %d tiers, want tier 0 and a ladder", s.Tier, len(s.Tiers))
	}
	if !s.Tiers[0].Applied || s.Tiers[0].Index != 0 || len(s.Tiers[0].Unlocks) == 0 {
		t.Errorf("tier 0 = %+v, want applied and unlocking charging", s.Tiers[0])
	}
	next := s.Tiers[1]
	if next.Applied || next.Eligible || len(next.Unmet) == 0 {
		t.Errorf("tier 1 = %+v, want pending with unmet requirements", next)
	}

	// Run past the tick the migrated tier becomes eligible (the tick before the
	// old stage). stepTiers runs as part of Advance, so the tier applies on the
	// first step that observes the requirement met.
	sess, _ := mgr.Get("tier1")
	sess.Do(func(w *engine.World) {
		w.Ledger.Money = 100 // Cover wages while testing the tier eligibility clock.
		for w.Tick <= 179 {
			w.AdvanceNoPause()
		}
	})
	mustQuery(t, ts, `query { session(id: "tier1") { `+tierFields+` } }`, nil, &out)
	got := out.Session
	if got.Tier != 1 || !got.Tiers[1].Applied || got.Tiers[1].AppliedTick != 179 {
		t.Fatalf("after the clock ran: tier %d, tier 1 = %+v, want tier 1 applied at tick 179", got.Tier, got.Tiers[1])
	}
	if got.Tiers[1].Eligible || len(got.Tiers[1].Unmet) != 0 {
		t.Errorf("applied tier 1 = %+v, want neither eligible nor unmet", got.Tiers[1])
	}
}

// TestCreateSessionSeedRoundTrip covers the whole point of the label transport:
// whatever a snapshot reports as its seed can be fed straight back to
// createSession and reproduce the same world — for numeric seeds at the top of
// the uint64 range, and for arbitrary text that has no numeric value at all.
func TestCreateSessionSeedRoundTrip(t *testing.T) {
	ts := newTestServer(t)

	for i, seed := range []string{"0", "7", "9007199254740993", "9223372036854775808", "18446744073709551615", "euaeuaeu", "Rush Hour #4"} {
		firstID, replayID := "rt"+itoa(i), "rt2"+itoa(i)
		var first struct {
			CreateSession struct {
				Session struct {
					ID   string
					Seed string
					Cars []struct{ X, Y, Battery int }
				}
			}
		}
		mustQuery(t, ts, `mutation ($id: ID, $seed: String) { createSession(id: $id, seed: $seed) {
			session { id seed cars { x y battery } }
		} }`, map[string]any{"id": firstID, "seed": seed}, &first)
		if got := first.CreateSession.Session.Seed; got != seed {
			t.Fatalf("seed %q round-tripped as %q", seed, got)
		}

		// Replay with exactly what the snapshot reported.
		var second struct {
			CreateSession struct {
				Session struct {
					Cars []struct{ X, Y, Battery int }
				}
			}
		}
		mustQuery(t, ts, `mutation ($id: ID, $seed: String) { createSession(id: $id, seed: $seed) {
			session { cars { x y battery } }
		} }`, map[string]any{"id": replayID, "seed": first.CreateSession.Session.Seed}, &second)
		if fmt.Sprint(second.CreateSession.Session.Cars) != fmt.Sprint(first.CreateSession.Session.Cars) {
			t.Fatalf("seed %q replayed a different world: %v vs %v",
				seed, first.CreateSession.Session.Cars, second.CreateSession.Session.Cars)
		}
	}
}

// TestCreateSessionRejectsBlankSeed covers the only invalid seed: a seed names a
// world, so any text works, but an empty one names nothing.
func TestCreateSessionRejectsBlankSeed(t *testing.T) {
	ts := newTestServer(t)
	for _, seed := range []string{"", "   ", strings.Repeat("x", 65)} {
		res := query(t, ts, `mutation ($seed: String) { createSession(seed: $seed) { session { id } } }`, map[string]any{"seed": seed})
		if code := cityErrCode(res); code != codeInvalidArgument {
			t.Errorf("seed %q code = %q, want %s", seed, code, codeInvalidArgument)
		}
	}
}
