package graph

import (
	"context"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/wricardo/drbrain/games/motor/game/engine"
	"github.com/wricardo/drbrain/games/motor/game/service"
	"github.com/wricardo/drbrain/games/motor/game/session"
	"github.com/wricardo/drbrain/games/motor/graph/model"
	"github.com/wricardo/drbrain/games/motor/transport/websocket"
)

// memMaps is an in-memory service.MapStore: every map is player-made.
type memMaps struct {
	mu sync.Mutex
	m  map[string]service.MapEntry
}

func (s *memMaps) List() []*engine.Map {
	var out []*engine.Map
	for _, e := range s.ListEntries() {
		out = append(out, e.Map)
	}
	return out
}

func (s *memMaps) ListEntries() []service.MapEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]service.MapEntry, 0, len(s.m))
	for _, e := range s.m {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Map.ID < out[j].Map.ID })
	return out
}

func (s *memMaps) Get(id string) (*engine.Map, error) {
	e, err := s.Entry(id)
	return e.Map, err
}

func (s *memMaps) Entry(id string) (service.MapEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.m[id]
	if !ok {
		return service.MapEntry{}, service.Errorf(service.CodeNotFound, "map %q not found", id)
	}
	return e, nil
}

func (s *memMaps) Builtin(string) bool { return false }

func (s *memMaps) put(cfg engine.MapConfig, owner string, createOnly bool) (*engine.Map, error) {
	m, err := engine.NewMap(cfg)
	if err != nil {
		return nil, service.Errorf(service.CodeInvalidArgument, "invalid map: %v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.m[cfg.ID]; ok {
		if createOnly {
			return nil, service.Errorf(service.CodeInvalidArgument, "map %q already exists", cfg.ID)
		}
		owner = old.OwnerID
	}
	s.m[cfg.ID] = service.MapEntry{Map: m, OwnerID: owner, Status: engine.MapStatusDraft}
	return m, nil
}

func (s *memMaps) Save(cfg engine.MapConfig, a service.MapActor) (*engine.Map, error) {
	return s.put(cfg, a.AccountID, false)
}

func (s *memMaps) Create(cfg engine.MapConfig, owner string) (*engine.Map, error) {
	return s.put(cfg, owner, true)
}

func (s *memMaps) Publish(id string, _ service.MapActor) (*engine.Map, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.m[id]
	if !ok {
		return nil, service.Errorf(service.CodeNotFound, "map %q not found", id)
	}
	e.Status = engine.MapStatusPublished
	s.m[id] = e
	return e.Map, nil
}

func (s *memMaps) Delete(id string, _ service.MapActor) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, id)
	return nil
}

// memPersistence is an in-memory session.SessionPersistence.
type memPersistence struct {
	mu sync.Mutex
	m  map[string]*service.Session
}

func (p *memPersistence) Save(s *service.Session) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.m[s.ID] = s
	return nil
}

func (p *memPersistence) Load(id string) (*service.Session, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.m[id]
	if !ok {
		return nil, session.ErrNotFound
	}
	return s.Clone(), nil
}

func (p *memPersistence) Delete(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.m, id)
	return nil
}

func (p *memPersistence) ListAll() ([]string, error) { return nil, nil }

type flowEnv struct {
	q   *queryResolver
	m   *mutationResolver
	sub *subscriptionResolver
}

// newFlowEnv wires the resolvers to the real service, session manager and hub;
// only storage is in memory.
func newFlowEnv(t *testing.T) *flowEnv {
	t.Helper()
	hub := websocket.NewHub()
	mgr := session.NewManager(&memPersistence{m: map[string]*service.Session{}}, 100)
	svc := service.New(&memMaps{m: map[string]service.MapEntry{}}, mgr, hub, service.Options{})
	t.Cleanup(svc.Shutdown)
	r := &Resolver{Service: svc, Hub: hub}
	return &flowEnv{q: &queryResolver{r}, m: &mutationResolver{r}, sub: &subscriptionResolver{r}}
}

func progInput(main ...model.Instruction) model.ProgramInput {
	// The map below has a 6-slot main tape and one 2-slot sub.
	for len(main) < 6 {
		main = append(main, model.InstructionEmpty)
	}
	return model.ProgramInput{Main: main, Subs: [][]model.Instruction{{model.InstructionEmpty, model.InstructionEmpty}}}
}

func wantCode(t *testing.T, what string, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: want %s, got no error", what, code)
	}
	if got := codeOf(t, err); got != code {
		t.Fatalf("%s: code = %s (%v), want %s", what, got, err, code)
	}
}

var fwd = model.InstructionMoveForward

// A player authors a map, publishes it, a guest plays it with an owner token:
// program set, stepped to a win, reset, replayed on the server clock with a
// subscriber watching, then deleted.
func TestMotorProgrammingFlow(t *testing.T) {
	e := newFlowEnv(t)
	author := withViewer(context.Background())
	guest := context.Background()
	layout := []string{".....", ">...*", "....."}
	in := model.MapInput{ID: "flow", Name: "Flow", Layout: layout, MainTapeLength: ptr(6), SubTapeLengths: []int{2}}

	// --- map lifecycle ---
	if v, err := e.m.ValidateMap(author, in); err != nil || !v.Valid {
		t.Fatalf("validateMap = %+v, %v", v, err)
	}
	mp, err := e.m.CreateMap(author, in)
	if err != nil || mp.ID != "flow" {
		t.Fatalf("createMap = %+v, %v", mp, err)
	}
	// A draft is invisible and unplayable for everyone but its owner.
	if got, err := e.q.Map(guest, "flow"); err != nil || got != nil {
		t.Fatalf("guest sees draft: %v, %v", got, err)
	}
	_, err = e.m.CreateSession(guest, "flow")
	wantCode(t, "guest createSession on draft", err, service.CodeNotFound)
	if _, err := e.m.PublishMap(author, "flow"); err != nil {
		t.Fatalf("publishMap: %v", err)
	}
	if list, err := e.q.Maps(guest); err != nil || len(list) != 1 || list[0].ID != "flow" {
		t.Fatalf("maps(guest) = %v, %v", list, err)
	}

	// --- session ---
	created, err := e.m.CreateSession(guest, "flow")
	if err != nil || created.OwnerToken == nil || *created.OwnerToken == "" {
		t.Fatalf("createSession = %+v, %v", created, err)
	}
	id, tok := created.ID, created.OwnerToken
	if created.VM.Status != model.StatusReady || created.VM.Steps != 0 || created.Map.ID != "flow" {
		t.Fatalf("fresh session vm = %+v", created.VM)
	}
	// Program is private: stranger and wrong token cannot write it.
	prog := progInput(fwd, fwd, fwd, fwd)
	wrong := "nope"
	_, err = e.m.SetProgram(guest, id, prog, nil)
	wantCode(t, "setProgram without token", err, service.CodeForbidden)
	_, err = e.m.SetProgram(guest, id, prog, &wrong)
	wantCode(t, "setProgram wrong token", err, service.CodeForbidden)
	// Invalid program (wrong tape length) is INVALID_PROGRAM.
	_, err = e.m.SetProgram(guest, id, model.ProgramInput{Main: []model.Instruction{fwd}}, tok)
	wantCode(t, "setProgram bad length", err, service.CodeInvalidProgram)

	s, err := e.m.SetProgram(guest, id, prog, tok)
	if err != nil || s.Program == nil || s.Program.Main[0] != fwd {
		t.Fatalf("setProgram = %+v, %v", s, err)
	}
	if ok, err := e.q.CanPlaySession(guest, id, tok); err != nil || !ok {
		t.Fatalf("canPlay(owner) = %v, %v", ok, err)
	}
	if ok, err := e.q.CanPlaySession(guest, id, nil); err != nil || ok {
		t.Fatalf("canPlay(spectator) = %v, %v", ok, err)
	}
	// Spectators watch without seeing the program or the token.
	if w, err := e.q.Session(guest, id, nil); err != nil || w == nil || w.Program != nil || w.OwnerToken != nil {
		t.Fatalf("spectator view = %+v, %v", w, err)
	}
	if w, err := e.q.Session(guest, id, tok); err != nil || w.Program == nil || w.OwnerToken != nil {
		t.Fatalf("owner view = %+v, %v", w, err)
	}

	// --- step to a win: four forward moves along the corridor ---
	for i := 1; i <= 4; i++ {
		s, err = e.m.Step(guest, id, nil)
		if err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		if s.VM.Steps != i || s.VM.Pos.X != i || s.VM.Pos.Y != 1 {
			t.Fatalf("step %d: steps=%d pos=%+v", i, s.VM.Steps, s.VM.Pos)
		}
		if s.LastEvent == nil {
			t.Fatalf("step %d: no lastEvent", i)
		}
	}
	if s.VM.Status != model.StatusWon || len(s.VM.TreatsRemaining) != 0 {
		t.Fatalf("after 4 steps: %+v", s.VM)
	}
	if s.Attempts != 1 || s.BestSteps == nil || *s.BestSteps != 4 {
		t.Fatalf("attempts=%d best=%v", s.Attempts, s.BestSteps)
	}
	// A finished run cannot be stepped again.
	_, err = e.m.Step(guest, id, nil)
	wantCode(t, "step after win", err, service.CodeSessionTerminal)

	// --- reset keeps the program and the best score ---
	s, err = e.m.Reset(guest, id, nil)
	if err != nil || s.VM.Status != model.StatusReady || s.VM.Steps != 0 || s.VM.Pos.X != 0 {
		t.Fatalf("reset = %+v, %v", s, err)
	}
	if s.BestSteps == nil || *s.BestSteps != 4 {
		t.Fatalf("reset lost best: %v", s.BestSteps)
	}

	// --- run on the server clock while a subscriber watches ---
	ctx, cancel := context.WithTimeout(guest, 10*time.Second)
	defer cancel()
	ch, err := e.sub.SessionUpdated(ctx, id, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err = e.m.Run(guest, id, ptr(50), nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if s.Program != nil {
		t.Fatal("run revealed the program to a spectator")
	}
	var last *model.SessionUpdate
	for last == nil || last.Session.VM.Status != model.StatusWon {
		select {
		case u, ok := <-ch:
			if !ok {
				t.Fatal("subscription closed before WON")
			}
			if last != nil && u.Seq <= last.Seq {
				t.Fatalf("seq not increasing: %d after %d", u.Seq, last.Seq)
			}
			if u.Session.Program != nil || u.Session.OwnerToken != nil {
				t.Fatal("subscription leaked program or token")
			}
			last = u
		case <-ctx.Done():
			t.Fatal("timed out waiting for WON over the subscription")
		}
	}
	final, err := e.q.Session(guest, id, nil)
	if err != nil || final.Playing || final.Attempts != 2 {
		t.Fatalf("after run: %+v, %v", final, err)
	}

	// --- delete (a guest-owned session has no account gate) ---
	if ok, err := e.m.DeleteSession(guest, id, tok); err != nil || !ok {
		t.Fatalf("delete = %v, %v", ok, err)
	}
	if got, err := e.q.Session(guest, id, nil); err != nil || got != nil {
		t.Fatalf("deleted session = %v, %v", got, err)
	}
}

// A program that walks off the tape ends LOST/PROGRAM_ENDED; the loss is
// reported and counts as an attempt without a best score.
func TestMotorProgrammingLossFlow(t *testing.T) {
	e := newFlowEnv(t)
	ctx := context.Background()
	if _, err := e.m.CreateMap(withViewer(ctx), model.MapInput{ID: "lose", Name: "Lose", Layout: []string{".....", ">...*", "....."}, MainTapeLength: ptr(6), SubTapeLengths: []int{2}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.PublishMap(withViewer(ctx), "lose"); err != nil {
		t.Fatal(err)
	}
	c, err := e.m.CreateSession(ctx, "lose")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.SetProgram(ctx, c.ID, progInput(fwd), c.OwnerToken); err != nil {
		t.Fatal(err)
	}
	var s *model.Session
	for i := 0; i < 1; i++ { // one move; the rest is empty, so the run ends
		if s, err = e.m.Step(ctx, c.ID, nil); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	if s.VM.Status != model.StatusLost || s.VM.LossReason == nil || *s.VM.LossReason != model.LossReasonProgramEnded {
		t.Fatalf("vm = %+v", s.VM)
	}
	if s.Attempts != 1 || s.BestSteps != nil {
		t.Fatalf("attempts=%d best=%v", s.Attempts, s.BestSteps)
	}
}
