package service

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wricardo/drbrain/games/mazes/game/engine"
)

const (
	// DefaultMaxDisplayName is the display-name limit in characters.
	DefaultMaxDisplayName = 40

	// DefaultListLimit and MaxListLimit bound ListSessions.
	DefaultListLimit = 50
	MaxListLimit     = 500

	// MaxDirections bounds the directions accepted by one BulkMove
	// call. Blocked attempts are free, so without a cap a request
	// could ask for an unbounded amount of work and events.
	MaxDirections = 20000
)

// Options tunes New. The zero value selects the defaults.
type Options struct {
	// SessionTTL: on New, sessions whose LastActionAt is older than this are
	// deleted. 0 (default) disables sweeping.
	SessionTTL time.Duration
	// MaxDisplayName is the maximum display-name length in characters
	// (default DefaultMaxDisplayName).
	MaxDisplayName int
}

// gameService implements GameService.
//
// Concurrency model: every Session is guarded by its own lock. The mutate
// pattern is lock -> mutate -> touch (Seq++) -> Clone -> unlock -> persist ->
// broadcast: nothing persists or broadcasts while holding a session lock.
type gameService struct {
	maps     MapStore
	sessions SessionStore
	bc       Broadcaster // may be nil
	opts     Options
}

// New creates the game service. bc may be nil (no subscribers). If
// opts.SessionTTL > 0 expired sessions already present in sessions (e.g. just
// loaded by session.Manager.LoadAll) are swept before New returns.
func New(maps MapStore, sessions SessionStore, bc Broadcaster, opts Options) GameService {
	if opts.MaxDisplayName <= 0 {
		opts.MaxDisplayName = DefaultMaxDisplayName
	}
	svc := &gameService{maps: maps, sessions: sessions, bc: bc, opts: opts}
	if opts.SessionTTL > 0 {
		svc.sweepExpired(time.Now().Add(-opts.SessionTTL))
	}
	return svc
}

// sweepExpired deletes sessions idle since before cutoff.
func (svc *gameService) sweepExpired(cutoff time.Time) {
	for _, s := range svc.sessions.List() {
		s.Lock()
		expired := s.LastActionAt.Before(cutoff)
		id := s.ID
		s.Unlock()
		if !expired {
			continue
		}
		if err := svc.DeleteSession(id); err != nil {
			log.Printf("service: sweep expired session %s: %v", id, err)
		}
	}
}

// ---- helpers ---------------------------------------------------------------

func notFound(id string) *Error { return Errorf(CodeNotFound, "session %q not found", id) }

func (svc *gameService) get(id string) (*Session, error) {
	s, ok := svc.sessions.Get(id)
	if !ok {
		return nil, notFound(id)
	}
	return s, nil
}

// persist writes s durably; failures are logged, the in-memory state stays
// authoritative. s must not be locked by the caller.
func (svc *gameService) persist(s *Session) {
	if err := svc.sessions.Persist(s); err != nil {
		log.Printf("service: persist session %s: %v", s.ID, err)
	}
}

func (svc *gameService) broadcast(snap *Session) {
	if svc.bc != nil {
		svc.bc.Broadcast(snap)
	}
}

// touch records a state change: Seq++ and LastActionAt. Lock must be held.
func touch(s *Session) {
	s.Seq++
	s.LastActionAt = time.Now()
}

// recordOutcome counts a finished game. Lock must be held and the state
// terminal.
func recordOutcome(s *Session) {
	s.Attempts++
	if s.State.Status == engine.StatusWon && (s.BestMoves == nil || s.State.Moves < *s.BestMoves) {
		b := s.State.Moves
		s.BestMoves = &b
	}
}

// applyMove plays one move on s. A blocked attempt leaves the game state
// untouched but is still recorded in LastEvent. It reports the event and
// whether the game just ended. Lock must be held.
func applyMove(s *Session, d engine.Direction) (ev engine.MoveEvent, ended bool, err error) {
	ev, err = s.State.Move(s.Map, d)
	if err != nil {
		return ev, false, Errorf(CodeSessionTerminal, "game is already %s; reset the session first", s.State.Status)
	}
	s.LastEvent = &ev
	if s.State.Status.Terminal() {
		recordOutcome(s)
		return ev, true, nil
	}
	return ev, false, nil
}

func (svc *gameService) cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n > svc.opts.MaxDisplayName {
		return "", Errorf(CodeInvalidArgument, "display name too long (%d characters, max %d)", n, svc.opts.MaxDisplayName)
	}
	return name, nil
}

func newSessionID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate session id: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// ---- sessions --------------------------------------------------------------

// CreateSession starts a session on a private snapshot of map mapID. The
// returned owner token is the only copy of the secret: only its hash is kept.
func (svc *gameService) CreateSession(mapID, displayName, accountID string) (*Session, string, error) {
	name, err := svc.cleanName(displayName)
	if err != nil {
		return nil, "", err
	}
	m, err := svc.maps.Get(mapID)
	if err != nil {
		return nil, "", err
	}
	// A draft is playable only by its owner; everyone else gets the same answer
	// as a missing map, so sessions cannot probe for others' work in progress.
	if entry, entryErr := svc.maps.GetEntry(mapID); entryErr == nil {
		if entry.Status == MapStatusDraft && (entry.OwnerID == "" || entry.OwnerID != accountID) {
			return nil, "", Errorf(CodeNotFound, "map %q not found", mapID)
		}
	}
	id, err := newSessionID()
	if err != nil {
		return nil, "", err
	}
	token, hash, err := NewOwnerToken()
	if err != nil {
		return nil, "", err
	}
	snapMap := m.Clone()
	now := time.Now()
	s := &Session{
		ID: id, DisplayName: name, MapID: snapMap.ID, Map: snapMap,
		State: engine.NewState(snapMap),
		Seq:   1, CreatedAt: now, LastActionAt: now,
		OwnerAccountID: accountID, OwnerTokenHash: hash,
	}
	if err := svc.sessions.Put(s); err != nil {
		return nil, "", err
	}
	svc.persist(s)
	s.Lock()
	snap := s.Clone()
	s.Unlock()
	svc.broadcast(snap)
	return snap, token, nil
}

// GetSession returns a snapshot of the session.
func (svc *gameService) GetSession(id string) (*Session, error) {
	s, err := svc.get(id)
	if err != nil {
		return nil, err
	}
	s.Lock()
	defer s.Unlock()
	return s.Clone(), nil
}

// ListSessions returns snapshots of the sessions matching f.
func (svc *gameService) ListSessions(f SessionFilter) ([]*Session, error) {
	limit := f.Limit
	switch {
	case limit < 0:
		return nil, Errorf(CodeInvalidArgument, "limit must be >= 0")
	case limit == 0:
		limit = DefaultListLimit
	case limit > MaxListLimit:
		limit = MaxListLimit
	}
	byCreated := false
	switch strings.ToLower(f.Sort) {
	case "", "recent":
	case "created":
		byCreated = true
	default:
		return nil, Errorf(CodeInvalidArgument, "unknown sort %q (want recent or created)", f.Sort)
	}

	type entry struct {
		s   *Session
		id  string
		key time.Time
	}
	var entries []entry
	for _, s := range svc.sessions.List() {
		s.Lock()
		if f.MapID == "" || s.MapID == f.MapID {
			key := s.LastActionAt
			if byCreated {
				key = s.CreatedAt
			}
			entries = append(entries, entry{s: s, id: s.ID, key: key})
		}
		s.Unlock()
	}
	sort.Slice(entries, func(i, j int) bool {
		if !entries[i].key.Equal(entries[j].key) {
			return entries[i].key.After(entries[j].key)
		}
		return entries[i].id < entries[j].id
	})
	if len(entries) > limit {
		entries = entries[:limit]
	}
	out := make([]*Session, len(entries))
	for i, e := range entries {
		e.s.Lock()
		out[i] = e.s.Clone()
		e.s.Unlock()
	}
	return out, nil
}

// DeleteSession removes the session from memory and storage.
func (svc *gameService) DeleteSession(id string) error {
	return svc.sessions.Delete(id)
}

// RenameSession sets the display name.
func (svc *gameService) RenameSession(id, name string) (*Session, error) {
	name, err := svc.cleanName(name)
	if err != nil {
		return nil, err
	}
	s, err := svc.get(id)
	if err != nil {
		return nil, err
	}
	s.Lock()
	s.DisplayName = name
	touch(s)
	snap := s.Clone()
	s.Unlock()
	svc.persist(s)
	svc.broadcast(snap)
	return snap, nil
}

// Move plays one move. A blocked attempt (void or edge) is not an error and
// is not counted, but it still bumps Seq, sets LastEvent (Blocked) and is
// broadcast, so subscribers can show a bump animation: the game state is
// unchanged, the event is visible. Only state-changing moves are persisted.
func (svc *gameService) Move(id string, d engine.Direction) (*Session, error) {
	if !validDirection(d) {
		return nil, Errorf(CodeInvalidArgument, "invalid direction %d", int(d))
	}
	s, err := svc.get(id)
	if err != nil {
		return nil, err
	}
	s.Lock()
	ev, _, err := applyMove(s, d)
	if err != nil {
		s.Unlock()
		return nil, err
	}
	touch(s)
	snap := s.Clone()
	s.Unlock()
	if !ev.Blocked {
		svc.persist(s)
	}
	svc.broadcast(snap)
	return snap, nil
}

// BulkMove plays dirs in order under one lock and one broadcast. It stops as
// soon as the game ends and, when stopOnBlocked is set, at the first blocked
// attempt (a wrong plan then cannot run on from the wrong tile); otherwise
// blocked attempts are processed and ignored. LastEvent is the last attempt
// made. An empty list changes nothing.
func (svc *gameService) BulkMove(id string, dirs []engine.Direction, stopOnBlocked bool) (*Session, error) {
	if len(dirs) > MaxDirections {
		return nil, Errorf(CodeInvalidArgument, "too many directions (%d, max %d)", len(dirs), MaxDirections)
	}
	for _, d := range dirs {
		if !validDirection(d) {
			return nil, Errorf(CodeInvalidArgument, "invalid direction %d", int(d))
		}
	}
	s, err := svc.get(id)
	if err != nil {
		return nil, err
	}
	s.Lock()
	if s.State.Status.Terminal() {
		status := s.State.Status
		s.Unlock()
		return nil, Errorf(CodeSessionTerminal, "game is already %s; reset the session first", status)
	}
	if len(dirs) == 0 {
		snap := s.Clone()
		s.Unlock()
		return snap, nil
	}
	moved := false
	for _, d := range dirs {
		ev, ended, err := applyMove(s, d)
		if err != nil { // unreachable: terminal was checked and we stop at the end
			s.Unlock()
			return nil, err
		}
		moved = moved || !ev.Blocked
		if ended || (ev.Blocked && stopOnBlocked) {
			break
		}
	}
	touch(s)
	snap := s.Clone()
	s.Unlock()
	if moved {
		svc.persist(s)
	}
	svc.broadcast(snap)
	return snap, nil
}

// Navigate walks to (x, y) on the level the player is standing on. Portals and
// stairs are walls, so the route never changes level: a target reachable only
// through one is NO_PATH. The route is checked against the remaining move
// budget first; a route that cannot be afforded is refused instead of played
// into a guaranteed loss. One lock, one broadcast and one persist cover the
// whole route.
func (svc *gameService) Navigate(id string, x, y int) (*Session, error) {
	s, err := svc.get(id)
	if err != nil {
		return nil, err
	}
	s.Lock()
	if s.State.Status.Terminal() {
		status := s.State.Status
		s.Unlock()
		return nil, Errorf(CodeSessionTerminal, "game is already %s; reset the session first", status)
	}
	level := s.State.Pos.Level
	dest := engine.Position{Level: level, X: x, Y: y}
	if !s.Map.InBounds(dest) {
		s.Unlock()
		return nil, Errorf(CodeInvalidArgument, "destination (%d,%d) is outside level %d (%dx%d)",
			x, y, level, s.Map.Width, s.Map.Height)
	}
	path, ok := s.Map.PathWithinLevel(s.State.KeysHeld, s.State.Pos, dest)
	if !ok {
		t := s.Map.TileAt(dest)
		// The plain search failed; one with every key held tells whether a lock
		// is the reason, and names the first door it would have to open.
		var locked error
		if allPath, okAll := s.Map.PathWithinLevel(s.Map.KeyLetters, s.State.Pos, dest); okAll {
			if door, at, closed := firstClosedDoor(s.Map, s.State.KeysHeld, s.State.Pos, allPath); closed {
				locked = Errorf(CodeNoPath, "no path to (%d,%d): door %q at (%d,%d) is locked; find key %q",
					x, y, string(rune(door)), at.X, at.Y, strings.ToLower(string(rune(door))))
			}
		}
		s.Unlock()
		if locked != nil {
			return nil, locked
		}
		switch {
		case t.IsPortal():
			return nil, Errorf(CodeInvalidArgument, "destination (%d,%d) is a portal hole; navigate only ends on plain floor", x, y)
		case t == engine.TileUp || t == engine.TileDown:
			return nil, Errorf(CodeInvalidArgument, "destination (%d,%d) is a stair; navigate only ends on plain floor", x, y)
		case t.IsDoor():
			return nil, Errorf(CodeInvalidArgument, "destination (%d,%d) is a door; navigate only ends on plain floor", x, y)
		case !t.Walkable():
			return nil, Errorf(CodeInvalidArgument, "destination (%d,%d) is not walkable (void)", x, y)
		}
		return nil, Errorf(CodeNoPath, "no path to (%d,%d) on level %d without portals or stairs", x, y, level)
	}
	if len(path) == 0 {
		snap := s.Clone()
		s.Unlock()
		return snap, nil
	}
	if remaining := s.Map.MaxMoves - s.State.Moves; len(path) > remaining {
		s.Unlock()
		return nil, Errorf(CodeLimit, "navigate to (%d,%d) needs %d moves, %d remain (max %d)",
			x, y, len(path), remaining, s.Map.MaxMoves)
	}
	for _, d := range path {
		_, ended, err := applyMove(s, d)
		if err != nil { // unreachable: terminal was checked above
			s.Unlock()
			return nil, err
		}
		if ended {
			break
		}
	}
	touch(s)
	snap := s.Clone()
	s.Unlock()
	svc.persist(s)
	svc.broadcast(snap)
	return snap, nil
}

func validDirection(d engine.Direction) bool { return d >= engine.DirUp && d <= engine.DirLeft }

// Reset puts the game back at the start, keeping Attempts and BestMoves.
func (svc *gameService) Reset(id string) (*Session, error) {
	s, err := svc.get(id)
	if err != nil {
		return nil, err
	}
	s.Lock()
	s.State = engine.NewState(s.Map)
	s.LastEvent = nil
	touch(s)
	snap := s.Clone()
	s.Unlock()
	svc.persist(s)
	svc.broadcast(snap)
	return snap, nil
}

// ---- maps ------------------------------------------------------------------

// ListMaps lists all maps.
func (svc *gameService) ListMaps() []*engine.Map { return svc.maps.List() }

// ListMapsFor lists published maps plus the viewer's own drafts.
func (svc *gameService) ListMapsFor(viewerID string) []*engine.Map {
	entries, err := svc.maps.ListEntries(viewerID)
	if err != nil {
		return nil
	}
	out := make([]*engine.Map, 0, len(entries))
	for _, entry := range entries {
		m, err := engine.NewMap(entry.Config)
		if err != nil {
			continue
		}
		out = append(out, m.Clone())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// GetMap returns one map.
func (svc *gameService) GetMap(id string) (*engine.Map, error) { return svc.maps.Get(id) }

// GetMapFor returns a map only when the viewer may see it.
func (svc *gameService) GetMapFor(id, viewerID string) (*engine.Map, error) {
	entry, err := svc.maps.GetEntry(id)
	if err != nil {
		return nil, err
	}
	if entry.Status == MapStatusDraft && (entry.OwnerID == "" || entry.OwnerID != viewerID) {
		return nil, Errorf(CodeNotFound, "map %q not found", id)
	}
	m, err := engine.NewMap(entry.Config)
	if err != nil {
		return nil, Errorf(CodeInvalidArgument, "invalid map: %v", err)
	}
	return m.Clone(), nil
}

// ListMapEntries returns the catalogue for viewerID.
func (svc *gameService) ListMapEntries(viewerID string) ([]*MapEntry, error) {
	return svc.maps.ListEntries(viewerID)
}

// GetMapEntry returns any catalogue entry, drafts included.
func (svc *gameService) GetMapEntry(id string) (*MapEntry, error) { return svc.maps.GetEntry(id) }

// CreateMapDraft stores a DRAFT owned by ownerID. It may be invalid until the
// owner fixes it; publication runs the full check.
func (svc *gameService) CreateMapDraft(cfg engine.MapConfig, ownerID string) (*MapEntry, error) {
	if _, err := svc.maps.CreateDraft(cfg, ownerID); err != nil {
		return nil, err
	}
	return svc.maps.GetEntry(cfg.ID)
}

// UpdateMapOwned overwrites the actor's map and resets it to DRAFT.
func (svc *gameService) UpdateMapOwned(cfg engine.MapConfig, actor MapActor) (*MapEntry, error) {
	return svc.maps.SaveOwned(cfg, actor)
}

// PublishMap promotes the actor's draft once the finish is reachable.
func (svc *gameService) PublishMap(id string, actor MapActor) (*MapEntry, error) {
	return svc.maps.Publish(id, actor)
}

// DeleteMapOwned removes a map on behalf of actor.
func (svc *gameService) DeleteMapOwned(id string, actor MapActor) error {
	return svc.maps.DeleteOwned(id, actor)
}

// SaveMap validates and stores a map. Existing sessions keep their snapshot.
func (svc *gameService) SaveMap(cfg engine.MapConfig) (*engine.Map, error) {
	return svc.maps.Save(cfg)
}

// CreateMap validates and stores a new map; it fails if the id already exists.
func (svc *gameService) CreateMap(cfg engine.MapConfig) (*engine.Map, error) {
	return svc.maps.Create(cfg)
}

// DeleteMap removes a map. Existing sessions keep their snapshot.
func (svc *gameService) DeleteMap(id string) error { return svc.maps.Delete(id) }

// ---- shutdown --------------------------------------------------------------

// Shutdown persists every session. It is idempotent.
func (svc *gameService) Shutdown() {
	for _, s := range svc.sessions.List() {
		svc.persist(s)
	}
}

// firstClosedDoor walks dirs from from and returns the first door it enters
// that held does not open. PathWithinLevel never crosses a stair or portal, so
// the positions track exactly.
func firstClosedDoor(m *engine.Map, held []string, from engine.Position, dirs []engine.Direction) (engine.Tile, engine.Position, bool) {
	p := from
	for _, d := range dirs {
		switch d {
		case engine.DirUp:
			p.Y--
		case engine.DirRight:
			p.X++
		case engine.DirDown:
			p.Y++
		case engine.DirLeft:
			p.X--
		}
		if t := m.TileAt(p); t.IsDoor() && m.ClosedDoor(held, p) {
			return t, p, true
		}
	}
	return 0, engine.Position{}, false
}
