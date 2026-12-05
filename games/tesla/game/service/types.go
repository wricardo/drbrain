package service

import (
	"errors"
	"time"

	"github.com/wricardo/drbrain/games/tesla/game/engine"
)

// SessionInfo provides information about a game session
type SessionInfo struct {
	ID           string    `json:"id"`
	DisplayName  string    `json:"display_name,omitempty"`
	MapName      string    `json:"map_name"`
	CreatedAt    time.Time `json:"created_at"`
	LastActionAt time.Time `json:"last_action_at"`
	FogEnabled   bool      `json:"fog_enabled,omitempty"` // lets transports redact GameMap.Layout even when GameState is omitted
	// OwnerAccountID is the account that created the session ("" = guest).
	OwnerAccountID string             `json:"owner_account_id,omitempty"`
	GameState      *engine.GameState  `json:"game_state,omitempty"` // Omitted by default (use ResponseOptions.IncludeGameState)
	GameMap        *engine.GameConfig `json:"game_map,omitempty"`   // Included by default on get_session, omitted on list_sessions
	// GeneratedGridPassword is set only on the CreateSession result, when fog is enabled and
	// the caller supplied no password. It is not returned by GetSession/ListSessions, so
	// callers must keep it.
	GeneratedGridPassword string `json:"generated_grid_password,omitempty"`
	// OwnerToken is set only on the CreateSession result. It proves the caller
	// created the session and must accompany every write; only its hash is
	// stored, so it is never returned again.
	OwnerToken string `json:"owner_token,omitempty"`
}

// SessionActor is who asks to change a session: the signed-in account of the
// request ("" = none) and/or the owner token CreateSession returned.
type SessionActor struct {
	AccountID  string
	OwnerToken string
}

// MoveResult contains the result of a move operation
type MoveResult struct {
	Success     bool              `json:"success"`
	GameState   *engine.GameState `json:"game_state"`
	Message     string            `json:"message"`
	Events      []GameEvent       `json:"events,omitempty"`
	Step        *StepInfo         `json:"step,omitempty"`
	AttemptedTo *AttemptInfo      `json:"attempted_to,omitempty"`
}

// BulkMoveResult contains the result of multiple moves
type BulkMoveResult struct {
	// Summary
	MovesExecuted  int               `json:"moves_executed"`
	TotalMoves     int               `json:"total_moves"`     // Deprecated: kept for backward compatibility (same as requested_moves)
	RequestedMoves int               `json:"requested_moves"` // The number of moves requested in this call
	Success        bool              `json:"success"`
	GameState      *engine.GameState `json:"game_state"`
	Events         []GameEvent       `json:"events"`
	StoppedReason  string            `json:"stopped_reason,omitempty"`   // Human-readable reason
	StopReasonCode string            `json:"stop_reason_code,omitempty"` // Machine-friendly code: blocked_boundary|blocked_building|blocked_water|blocked_direction|out_of_battery|stranded|game_over|max_moves|victory
	StoppedOnMove  int               `json:"stopped_on_move,omitempty"`  // 1-based index of the move that caused stop
	Truncated      bool              `json:"truncated,omitempty"`
	Limit          int               `json:"limit,omitempty"`

	// Start/end snapshot
	StartPos     engine.Position `json:"start_pos"`
	EndPos       engine.Position `json:"end_pos"`
	StartBattery int             `json:"start_battery"`
	EndBattery   int             `json:"end_battery"`
	ScoreDelta   int             `json:"score_delta"`

	// Per-step compact trace (only for this call)
	Steps []StepInfo `json:"steps,omitempty"`

	// Failure diagnostics
	AttemptedTo *AttemptInfo `json:"attempted_to,omitempty"`

	// Final status aids
	GameOver      bool     `json:"game_over"`
	GameOverCode  string   `json:"game_over_code,omitempty"`
	Message       string   `json:"message,omitempty"`
	PossibleMoves []string `json:"possible_moves,omitempty"`
	LocalView3x3  []string `json:"local_view_3x3,omitempty"`
	BatteryRisk   string   `json:"battery_risk,omitempty"`
}

// StepInfo is a compact record for each executed move in the bulk call
type StepInfo struct {
	Idx           int             `json:"idx"`
	Dir           string          `json:"dir"`
	From          engine.Position `json:"from"`
	To            engine.Position `json:"to"`
	TileChar      string          `json:"tile_char"`
	TileType      string          `json:"tile_type"`
	BatteryBefore int             `json:"battery_before"`
	BatteryAfter  int             `json:"battery_after"`
	Success       bool            `json:"success"`
	Charged       bool            `json:"charged,omitempty"`
	Park          bool            `json:"park,omitempty"`
	Victory       bool            `json:"victory,omitempty"`
}

// AttemptInfo details the first failed target cell attempted
type AttemptInfo struct {
	X        int    `json:"x"`
	Y        int    `json:"y"`
	TileChar string `json:"tile_char"`
	TileType string `json:"tile_type"`
	Passable bool   `json:"passable"`
}

// GameEvent represents an event that occurred during gameplay
type GameEvent struct {
	Type      string          `json:"type"` // "move", "charge", "park_visited", "game_over", "victory", "reset"
	Message   string          `json:"message"`
	Timestamp time.Time       `json:"timestamp"`
	Position  engine.Position `json:"position,omitempty"`
}

// HistoryOptions configures move history retrieval
type HistoryOptions struct {
	Page  int    `json:"page"`
	Limit int    `json:"limit"`
	Order string `json:"order"` // "asc" or "desc"
}

// ResponseOptions controls what's included in responses to save tokens
type ResponseOptions struct {
	IncludeGameState bool // Include game state in session/move responses (default: false for session, true for moves)
	IncludeGameMap   bool // Include map config (default: false for moves, true for session/game_state)
	IncludeGrid      bool // Include grid in game state (default: false - only show grid when explicitly requested)
	IncludeHistory   bool // Include move history (default: false)
	HistoryLimit     int  // Max history items to return (default: 10)
	Minimal          bool // Minimal response: only position, battery, score, events (default: false)
}

// SessionListOptions controls list_sessions response
type SessionListOptions struct {
	IncludeMaps bool // Include full game_map for each session (default: false)
}

// HistoryResponse contains paginated move history
type HistoryResponse struct {
	Moves       []engine.MoveHistoryEntry `json:"moves"`
	TotalMoves  int                       `json:"total_moves"`
	Page        int                       `json:"page"`
	PageSize    int                       `json:"page_size"`
	TotalPages  int                       `json:"total_pages"`
	HasNext     bool                      `json:"has_next"`
	HasPrevious bool                      `json:"has_previous"`
}

// MapInfo provides information about a game map
type MapInfo struct {
	Filename    string `json:"filename"`
	MapID       string `json:"map_id"` // The identifier to use for session creation
	Name        string `json:"name"`   // Display name
	Description string `json:"description"`
	GridSize    int    `json:"grid_size"`
	MaxBattery  int    `json:"max_battery"`
	// Builtin marks maps shipped with the server. They cannot be edited or
	// deleted by API-key-less callers (only an admin key may change them).
	Builtin bool `json:"builtin"`
}

// MapCreateResult is returned by CreateMap: the stored map plus the edit token
// that authorizes later updates and deletes. The token is returned exactly once.
type MapCreateResult struct {
	Map     *engine.GameConfig
	EditKey string
}

// MapStatus is a catalogue entry's lifecycle state.
type MapStatus string

const (
	// MapStatusDraft is visible only to its owner.
	MapStatusDraft MapStatus = "DRAFT"
	// MapStatusPublished is visible to everyone.
	MapStatusPublished MapStatus = "PUBLISHED"
)

// MapEntry is one catalogue entry: a shipped map, a published player map or
// (for its owner) a draft. The transport never sees storage types.
type MapEntry struct {
	Name    string
	Config  *engine.GameConfig
	Builtin bool
	// OwnerID is the account that created a player map; empty for shipped maps
	// and legacy unowned rows.
	OwnerID string
	Status  MapStatus
}

// MapActor is who asks to change a map.
type MapActor struct {
	AccountID string
	Admin     bool
}

// ErrSessionForbidden means the actor may not change the session: its creator's
// owner token or owning account is required.
var ErrSessionForbidden = errors.New("session change forbidden")

// ErrMapNotFound marks a map that does not exist or is not visible to the
// caller. A draft owned by someone else is indistinguishable from a missing
// map.
var ErrMapNotFound = errors.New("map not found")

// ErrMapForbidden means the actor may not change the map.
var ErrMapForbidden = errors.New("map change forbidden")

// ErrMapExists means the name is already taken by a shipped or custom map.
var ErrMapExists = errors.New("map already exists")

// ErrMapInvalid means the map failed validation.
var ErrMapInvalid = errors.New("invalid map")

// ErrMapLimit means the player-map quota is exhausted.
var ErrMapLimit = errors.New("map limit reached")

// ErrMapReadOnly means a shipped map was changed without admin credentials.
var ErrMapReadOnly = errors.New("map is read-only")

// ErrEditTokenRequired means the caller must supply the legacy edit token.
var ErrEditTokenRequired = errors.New("edit token required")

// ErrInvalidEditToken means the supplied legacy edit token is wrong.
var ErrInvalidEditToken = errors.New("invalid edit token")
