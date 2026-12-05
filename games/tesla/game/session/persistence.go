package session

import (
	"time"

	"github.com/wricardo/drbrain/games/tesla/game/service"
)

// SessionPersistence defines the interface for persisting sessions
type SessionPersistence interface {
	// Save persists a session to storage
	Save(session *service.Session) error

	// Load retrieves a session from storage by ID
	Load(id string) (*service.Session, error)

	// Delete removes a session from storage
	Delete(id string) error

	// ListAll returns all persisted session IDs
	ListAll() ([]string, error)

	// Exists checks if a session exists in storage
	Exists(id string) bool
}

// PersistedSessionData represents the JSON structure for persisted sessions
type PersistedSessionData struct {
	ID                   string    `json:"id"`
	DisplayName          string    `json:"display_name,omitempty"`
	MapName              string    `json:"map_name"`
	CreatedAt            time.Time `json:"created_at"`
	LastActionAt         time.Time `json:"last_action_at"`
	LastAccessedAtLegacy time.Time `json:"last_accessed_at,omitempty"` // backward compatibility
	OwnerAccountID       string    `json:"owner_account_id,omitempty"`
	OwnerHash            string    `json:"owner_hash,omitempty"`
	FogEnabled           bool      `json:"fog_enabled,omitempty"`
	FogRadius            int       `json:"fog_radius,omitempty"`
	GridPassword         string    `json:"grid_password,omitempty"`
	MoveDelayMs          *int      `json:"move_delay_ms,omitempty"`
	BulkMoveDelayMs      *int      `json:"bulk_move_delay_ms,omitempty"` // legacy key (backward compatibility)
	GameState            any       `json:"game_state"`                   // Will be *engine.GameState when loaded
}
