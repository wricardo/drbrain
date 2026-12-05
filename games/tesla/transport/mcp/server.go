package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	goSort "sort"
	"strings"
	"sync"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/toon-format/toon-go"
	"github.com/wricardo/drbrain/games/tesla/appconfig"
	"github.com/wricardo/drbrain/games/tesla/game/engine"
	"github.com/wricardo/drbrain/games/tesla/game/service"
	"github.com/wricardo/drbrain/games/tesla/transport/websocket"
)

// mcpHTTPRequestKey is the context key for the incoming *http.Request.
type mcpHTTPRequestKey struct{}

const maxMCPRequestBodyBytes int64 = 1 << 20 // 1 MiB

type uiAuthConfig struct {
	UIMapPassword string `json:"uiMapPassword"`
}

var (
	uiAuthOnce     sync.Once
	cachedUIMapPwd string
)

// adminAuthorized reports whether the request carries valid admin credentials
// (X-Admin-Key matches ADMIN_API_KEY, or the local-dev bypass).
func (s *Server) adminAuthorized(ctx context.Context) bool {
	req, _ := ctx.Value(mcpHTTPRequestKey{}).(*http.Request)
	return s.admin.Authorized(req)
}

// requireMapAdmin rejects map mutations unless the request carries valid admin
// credentials. Map authoring from players goes through GraphQL, where drafts are
// account-owned; the MCP surface is an operator tool.
func (s *Server) requireMapAdmin(ctx context.Context) error {
	if s.adminAuthorized(ctx) {
		return nil
	}
	return errors.New("forbidden: map mutations require the X-Admin-Key header")
}

func loadUIMapPassword() string {
	uiAuthOnce.Do(func() {
		data, err := os.ReadFile("graph/ui-auth.json")
		if err != nil {
			cachedUIMapPwd = ""
			return
		}
		var cfg uiAuthConfig
		if err := json.Unmarshal(data, &cfg); err != nil {
			cachedUIMapPwd = ""
			return
		}
		cachedUIMapPwd = strings.TrimSpace(cfg.UIMapPassword)
	})
	return cachedUIMapPwd
}

func checkUIMapPassword(password string) error {
	required := loadUIMapPassword()
	if required == "" {
		return nil
	}
	if password != required {
		return errors.New("forbidden: invalid or missing map password")
	}
	return nil
}

// Server is an MCP server backed directly by GameService.
type Server struct {
	svc       service.GameService
	hub       *websocket.Hub
	mcpServer *server.MCPServer
	admin     appconfig.AdminPolicy
}

// Option configures optional MCP server dependencies.
type Option func(*Server)

// WithAdminPolicy sets the map-mutation authorization policy.
func WithAdminPolicy(policy appconfig.AdminPolicy) Option {
	return func(s *Server) { s.admin = policy }
}

// NewServer creates an MCP server that calls GameService directly. Pass a nil
// hub when state broadcasts are not needed.
func NewServer(svc service.GameService, hub *websocket.Hub, opts ...Option) *Server {
	s := &Server{svc: svc, hub: hub}
	for _, opt := range opts {
		opt(s)
	}
	s.mcpServer = server.NewMCPServer(
		"Tesla Road Trip Game",
		"2.0.0",
		server.WithToolCapabilities(true),
		server.WithInstructions(`Tesla Road Trip Game MCP Interface.
Visit all parks (P) to win. Battery depletes 1 per move. H/S restore battery.
Tools: game_state, move, bulk_move, reset_game, move_history, create_session, get_session, update_session, delete_session, list_sessions, unified_sessions, list_maps, get_map, create_map, update_map, validate_map, delete_map. Map mutations (create_map, update_map, delete_map) require the X-Admin-Key header; player map authoring is account-owned in GraphQL.`),
	)
	s.registerTools()
	return s
}

// Handler returns an http.Handler serving MCP over Streamable HTTP transport.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxMCPRequestBodyBytes)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "failed to read body", http.StatusRequestEntityTooLarge)
			return
		}
		defer r.Body.Close()

		ctx := context.WithValue(r.Context(), mcpHTTPRequestKey{}, r)
		result := s.mcpServer.HandleMessage(ctx, body)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(result)
	})
}

func (s *Server) registerTools() {
	s.mcpServer.AddTool(mcp.Tool{
		Name:        "game_state",
		Description: "Get current game state for a session. Pass grid=true to include the full map grid (grid[y][x]); omitted for fog-mode sessions.",
		InputSchema: mcp.ToolInputSchema{
			Type:     "object",
			Required: []string{"session_id"},
			Properties: map[string]interface{}{
				"session_id": map[string]interface{}{"type": "string", "description": "Session ID"},
				"grid":       map[string]interface{}{"type": "boolean", "description": "Include the full grid (ignored for fog-mode sessions)"},
			},
		},
	}, s.handleGameState)

	s.mcpServer.AddTool(mcp.Tool{
		Name:        "move",
		Description: "Move the Tesla one step. Direction: up/down/left/right.",
		InputSchema: mcp.ToolInputSchema{
			Type:     "object",
			Required: []string{"session_id", "direction", "owner_token"},
			Properties: map[string]interface{}{
				"session_id":  map[string]interface{}{"type": "string"},
				"owner_token": map[string]interface{}{"type": "string", "description": "The owner_token create_session returned; only the creator may drive"},
				"direction":   map[string]interface{}{"type": "string", "enum": []string{"up", "down", "left", "right"}},
				"reset":       map[string]interface{}{"type": "boolean", "description": "Reset before moving"},
				"intent":      map[string]interface{}{"type": "string", "description": "Explain reasoning"},
			},
		},
	}, s.handleMove)

	s.mcpServer.AddTool(mcp.Tool{
		Name:        "bulk_move",
		Description: "Execute multiple moves at once. Each move: up/down/left/right.",
		InputSchema: mcp.ToolInputSchema{
			Type:     "object",
			Required: []string{"session_id", "moves", "owner_token"},
			Properties: map[string]interface{}{
				"session_id":  map[string]interface{}{"type": "string"},
				"owner_token": map[string]interface{}{"type": "string", "description": "The owner_token create_session returned; only the creator may drive"},
				"moves":       map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}},
				"reset":       map[string]interface{}{"type": "boolean"},
				"intent":      map[string]interface{}{"type": "string"},
			},
		},
	}, s.handleBulkMove)

	s.mcpServer.AddTool(mcp.Tool{
		Name:        "reset_game",
		Description: "Reset session to initial state. Requires the owner_token create_session returned.",
		InputSchema: mcp.ToolInputSchema{
			Type:     "object",
			Required: []string{"session_id", "owner_token"},
			Properties: map[string]interface{}{
				"session_id":  map[string]interface{}{"type": "string"},
				"owner_token": map[string]interface{}{"type": "string", "description": "The owner_token create_session returned"},
			},
		},
	}, s.handleReset)

	s.mcpServer.AddTool(mcp.Tool{
		Name:        "move_history",
		Description: "Get move history for a session.",
		InputSchema: mcp.ToolInputSchema{
			Type:     "object",
			Required: []string{"session_id"},
			Properties: map[string]interface{}{
				"session_id": map[string]interface{}{"type": "string"},
				"page":       map[string]interface{}{"type": "integer"},
				"limit":      map[string]interface{}{"type": "integer"},
				"order":      map[string]interface{}{"type": "string", "enum": []string{"ASC", "DESC", "asc", "desc"}},
			},
		},
	}, s.handleMoveHistory)

	s.mcpServer.AddTool(mcp.Tool{
		Name:        "create_session",
		Description: "Create a new game session.",
		InputSchema: mcp.ToolInputSchema{
			Type: "object",
			Properties: map[string]interface{}{
				"map_id":             map[string]interface{}{"type": "string", "description": "Map ID to load (preferred over map_name when both are provided)"},
				"map_name":           map[string]interface{}{"type": "string", "description": "Map/config name"},
				"fog_enabled":        map[string]interface{}{"type": "boolean", "description": "Enable fog of war"},
				"fog_radius":         map[string]interface{}{"type": "integer", "description": "Fog radius when fog is enabled"},
				"grid_password":      map[string]interface{}{"type": "string", "description": "Password required to view full grid when fog is enabled. If omitted, one is generated and returned once as generated_grid_password"},
				"move_delay_ms":      map[string]interface{}{"type": "integer", "description": "Per-session move delay in milliseconds"},
				"bulk_move_delay_ms": map[string]interface{}{"type": "integer", "description": "Deprecated alias for move_delay_ms"},
			},
		},
	}, s.handleCreateSession)

	s.mcpServer.AddTool(mcp.Tool{
		Name:        "get_session",
		Description: "Get session details.",
		InputSchema: mcp.ToolInputSchema{
			Type:     "object",
			Required: []string{"session_id"},
			Properties: map[string]interface{}{
				"session_id": map[string]interface{}{"type": "string"},
			},
		},
	}, s.handleGetSession)

	s.mcpServer.AddTool(mcp.Tool{
		Name:        "update_session",
		Description: "Update session metadata such as display name. Requires the owner_token create_session returned.",
		InputSchema: mcp.ToolInputSchema{
			Type:     "object",
			Required: []string{"id", "display_name", "owner_token"},
			Properties: map[string]interface{}{
				"id":           map[string]interface{}{"type": "string", "description": "Session ID"},
				"display_name": map[string]interface{}{"type": "string", "description": "New display name"},
				"owner_token":  map[string]interface{}{"type": "string", "description": "The owner_token create_session returned"},
			},
		},
	}, s.handleUpdateSession)

	s.mcpServer.AddTool(mcp.Tool{
		Name:        "delete_session",
		Description: "Delete an existing session by ID. Requires the owner_token create_session returned.",
		InputSchema: mcp.ToolInputSchema{
			Type:     "object",
			Required: []string{"id", "owner_token"},
			Properties: map[string]interface{}{
				"id":          map[string]interface{}{"type": "string", "description": "Session ID"},
				"owner_token": map[string]interface{}{"type": "string", "description": "The owner_token create_session returned"},
			},
		},
	}, s.handleDeleteSession)

	s.mcpServer.AddTool(mcp.Tool{
		Name:        "list_sessions",
		Description: "List all active game sessions.",
		InputSchema: mcp.ToolInputSchema{Type: "object", Properties: map[string]interface{}{
			"sort":  map[string]interface{}{"type": "string", "enum": []string{"CREATED", "ACTION", "created", "action"}},
			"order": map[string]interface{}{"type": "string", "enum": []string{"ASC", "DESC", "asc", "desc"}},
			"limit": map[string]interface{}{"type": "integer"},
		}},
	}, s.handleListSessions)

	s.mcpServer.AddTool(mcp.Tool{
		Name:        "unified_sessions",
		Description: "List sessions unified by map, optionally filtered by map name.",
		InputSchema: mcp.ToolInputSchema{Type: "object", Properties: map[string]interface{}{
			"map_name": map[string]interface{}{"type": "string"},
		}},
	}, s.handleUnifiedSessions)

	s.mcpServer.AddTool(mcp.Tool{
		Name:        "list_maps",
		Description: "List available game maps/configs.",
		InputSchema: mcp.ToolInputSchema{Type: "object", Properties: map[string]interface{}{}},
	}, s.handleListMaps)

	s.mcpServer.AddTool(mcp.Tool{
		Name:        "get_map",
		Description: "Get full map details including layout, battery settings, and messages. Published maps are public; a DRAFT map is visible only with the X-Admin-Key header.",
		InputSchema: mcp.ToolInputSchema{
			Type:     "object",
			Required: []string{"name"},
			Properties: map[string]interface{}{
				"name":     map[string]interface{}{"type": "string", "description": "Map name/ID"},
				"password": map[string]interface{}{"type": "string", "description": "UI map password (required when map password policy is enabled)"},
			},
		},
	}, s.handleGetMap)
	s.mcpServer.AddTool(mcp.Tool{
		Name:        "create_map",
		Description: "Admin only (X-Admin-Key): create a published, ownerless map (a legacy import). Player maps are created as drafts through the GraphQL createMap. Returns the legacy edit_key for claimMap compatibility. Fails if the name is already taken (built-in maps cannot be overwritten). Layout rows are strings of R/H/P/S/W/B characters. Requires at least one P (park) and one H (home), and the map must be winnable.",
		InputSchema: mcp.ToolInputSchema{
			Type:     "object",
			Required: []string{"name", "grid_size", "max_battery", "starting_battery", "layout", "legend"},
			Properties: map[string]interface{}{
				"name":             map[string]interface{}{"type": "string", "description": "Unique map ID (lowercase, underscores)"},
				"description":      map[string]interface{}{"type": "string", "description": "Short description"},
				"grid_size":        map[string]interface{}{"type": "integer", "description": "Grid dimension (e.g. 10 for 10x10)"},
				"max_battery":      map[string]interface{}{"type": "integer", "description": "Maximum battery capacity"},
				"starting_battery": map[string]interface{}{"type": "integer", "description": "Battery at game start"},
				"layout":           map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}, "description": "Grid rows, one string of cell chars per row"},
				"legend":           map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "object", "required": []string{"key", "value"}, "properties": map[string]interface{}{"key": map[string]interface{}{"type": "string"}, "value": map[string]interface{}{"type": "string"}}}},
				"cell_configs":     map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "object", "required": []string{"key", "type", "allowed_directions"}, "properties": map[string]interface{}{"key": map[string]interface{}{"type": "string"}, "type": map[string]interface{}{"type": "string"}, "allowed_directions": map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}}}}},
			},
		},
	}, s.handleCreateMap)

	s.mcpServer.AddTool(mcp.Tool{
		Name:        "update_map",
		Description: "Admin only (X-Admin-Key): partially update any map, including community maps and shipped maps. Only provided fields are changed; omitted fields keep their current values. edit_key is accepted for compatibility but ignored.",
		InputSchema: mcp.ToolInputSchema{
			Type:     "object",
			Required: []string{"name"},
			Properties: map[string]interface{}{
				"name":             map[string]interface{}{"type": "string", "description": "Map name/ID to update"},
				"edit_key":         map[string]interface{}{"type": "string", "description": "Legacy edit token; accepted for compatibility and ignored (map mutations need X-Admin-Key)"},
				"description":      map[string]interface{}{"type": "string", "description": "New description"},
				"grid_size":        map[string]interface{}{"type": "integer", "description": "New grid size"},
				"max_battery":      map[string]interface{}{"type": "integer", "description": "New max battery"},
				"starting_battery": map[string]interface{}{"type": "integer", "description": "New starting battery"},
				"layout":           map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}, "description": "New grid layout rows"},
				"legend":           map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "object", "required": []string{"key", "value"}, "properties": map[string]interface{}{"key": map[string]interface{}{"type": "string"}, "value": map[string]interface{}{"type": "string"}}}},
				"cell_configs":     map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "object", "required": []string{"key", "type", "allowed_directions"}, "properties": map[string]interface{}{"key": map[string]interface{}{"type": "string"}, "type": map[string]interface{}{"type": "string"}, "allowed_directions": map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}}}}},
			},
		},
	}, s.handleUpdateMap)

	s.mcpServer.AddTool(mcp.Tool{
		Name:        "validate_map",
		Description: "Validate a map definition without saving it.",
		InputSchema: mcp.ToolInputSchema{
			Type:     "object",
			Required: []string{"map"},
			Properties: map[string]interface{}{
				"map": map[string]interface{}{
					"type":     "object",
					"required": []string{"name", "description", "grid_size", "max_battery", "starting_battery", "layout", "legend"},
					"properties": map[string]interface{}{
						"name":             map[string]interface{}{"type": "string"},
						"description":      map[string]interface{}{"type": "string"},
						"grid_size":        map[string]interface{}{"type": "integer"},
						"max_battery":      map[string]interface{}{"type": "integer"},
						"starting_battery": map[string]interface{}{"type": "integer"},
						"layout":           map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}},
						"legend":           map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "object", "required": []string{"key", "value"}, "properties": map[string]interface{}{"key": map[string]interface{}{"type": "string"}, "value": map[string]interface{}{"type": "string"}}}},
						"cell_configs":     map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "object", "required": []string{"key", "type", "allowed_directions"}, "properties": map[string]interface{}{"key": map[string]interface{}{"type": "string"}, "type": map[string]interface{}{"type": "string"}, "allowed_directions": map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}}}}},
					},
				},
			},
		},
	}, s.handleValidateMap)

	s.mcpServer.AddTool(mcp.Tool{
		Name:        "delete_map",
		Description: "Admin only (X-Admin-Key): permanently delete any map, including community maps and shipped maps. edit_key is accepted for compatibility but ignored.",
		InputSchema: mcp.ToolInputSchema{
			Type:     "object",
			Required: []string{"name"},
			Properties: map[string]interface{}{
				"name":     map[string]interface{}{"type": "string", "description": "Map name/ID to delete"},
				"edit_key": map[string]interface{}{"type": "string", "description": "Legacy edit token; accepted for compatibility and ignored (map mutations need X-Admin-Key)"},
			},
		},
	}, s.handleDeleteMap)
}

func str(req mcp.CallToolRequest, key string) string {
	v, _ := req.GetArguments()[key].(string)
	return v
}

func strAny(args map[string]interface{}, keys ...string) string {
	for _, key := range keys {
		if raw, ok := args[key]; ok {
			if v, ok := raw.(string); ok {
				trimmed := strings.TrimSpace(v)
				if trimmed != "" {
					return trimmed
				}
			}
		}
	}
	return ""
}

func boolParam(req mcp.CallToolRequest, key string) bool {
	v, _ := req.GetArguments()[key].(bool)
	return v
}

func intParam(req mcp.CallToolRequest, key string) int {
	v, ok := req.GetArguments()[key].(float64)
	if ok {
		return int(v)
	}
	return 0
}

func intPtrAny(args map[string]interface{}, keys ...string) *int {
	for _, key := range keys {
		if raw, ok := args[key]; ok {
			if v, ok := raw.(float64); ok {
				iv := int(v)
				return &iv
			}
		}
	}
	return nil
}

func parseSortOrder(v string) string {
	if strings.EqualFold(v, "asc") {
		return "asc"
	}
	return "desc"
}

func extractResponseOptions(req mcp.CallToolRequest) *service.ResponseOptions {
	args := req.GetArguments()
	opts := &service.ResponseOptions{}

	// IncludeGrid - defaults to false for game_state (user must explicitly request)
	if grid, ok := args["grid"].(bool); ok {
		opts.IncludeGrid = grid
	}

	// Minimal response
	if minimal, ok := args["minimal"].(bool); ok {
		opts.Minimal = minimal
	}

	// Include metadata/map
	if metadata, ok := args["metadata"].(bool); ok {
		opts.IncludeGameMap = metadata
	}

	// Include history
	if history, ok := args["history"].(bool); ok {
		opts.IncludeHistory = history
	}

	// History limit
	if limit, ok := args["history_limit"].(float64); ok {
		opts.HistoryLimit = int(limit)
	} else {
		opts.HistoryLimit = 10 // Default
	}

	return opts
}

func extractSessionListOptions(req mcp.CallToolRequest) *service.SessionListOptions {
	args := req.GetArguments()
	opts := &service.SessionListOptions{}

	if includeMaps, ok := args["include_maps"].(bool); ok {
		opts.IncludeMaps = includeMaps
	}

	return opts
}

type legendEntry struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type cellConfigEntry struct {
	Key               string   `json:"key"`
	Type              string   `json:"type"`
	AllowedDirections []string `json:"allowed_directions"`
}

func decodeLegend(raw interface{}) map[string]string {
	rows, ok := raw.([]interface{})
	if !ok {
		return nil
	}
	legend := make(map[string]string, len(rows))
	for _, row := range rows {
		m, ok := row.(map[string]interface{})
		if !ok {
			continue
		}
		key, _ := m["key"].(string)
		val, _ := m["value"].(string)
		if key != "" {
			legend[key] = val
		}
	}
	return legend
}

func decodeCellConfigs(raw interface{}) map[string]engine.CellConfig {
	rows, ok := raw.([]interface{})
	if !ok {
		return nil
	}
	configs := make(map[string]engine.CellConfig, len(rows))
	for _, row := range rows {
		m, ok := row.(map[string]interface{})
		if !ok {
			continue
		}
		key, _ := m["key"].(string)
		typ, _ := m["type"].(string)
		if key == "" || typ == "" {
			continue
		}
		cfg := engine.CellConfig{Type: typ}
		if dirs, ok := m["allowed_directions"].([]interface{}); ok {
			cfg.AllowedDirections = make([]string, 0, len(dirs))
			for _, dir := range dirs {
				if s, ok := dir.(string); ok {
					cfg.AllowedDirections = append(cfg.AllowedDirections, s)
				}
			}
		}
		configs[key] = cfg
	}
	return configs
}

func decodeMapConfig(args map[string]interface{}) *engine.GameConfig {
	cfg := &engine.GameConfig{
		Name:            strAny(args, "name"),
		Description:     strAny(args, "description"),
		GridSize:        intFromArgs(args, "grid_size"),
		MaxBattery:      intFromArgs(args, "max_battery"),
		StartingBattery: intFromArgs(args, "starting_battery"),
	}
	if rows, ok := args["layout"].([]interface{}); ok {
		cfg.Layout = make([]string, len(rows))
		for i, r := range rows {
			cfg.Layout[i], _ = r.(string)
		}
	}
	if legend := decodeLegend(args["legend"]); legend != nil {
		cfg.Legend = legend
	}
	if cellConfigs := decodeCellConfigs(args["cell_configs"]); cellConfigs != nil {
		cfg.CellConfigs = cellConfigs
	}
	if cfg.Legend == nil {
		cfg.Legend = map[string]string{"R": "road", "H": "home", "P": "park", "S": "supercharger", "W": "water", "B": "building"}
	}
	return cfg
}

func intFromArgs(args map[string]interface{}, key string) int {
	if v, ok := args[key].(float64); ok {
		return int(v)
	}
	return 0
}

// filterGameState removes fields based on options
func filterGameState(state *engine.GameState, opts *service.ResponseOptions) *engine.GameState {
	if state == nil {
		return nil
	}
	if opts == nil {
		return state
	}

	stateCopy := *state

	if opts.Minimal || !opts.IncludeGrid {
		stateCopy.Grid = nil
	}

	applyHistoryFilter(&stateCopy, opts)
	return &stateCopy
}

func applyHistoryFilter(state *engine.GameState, opts *service.ResponseOptions) {
	if state == nil {
		return
	}
	if !opts.IncludeHistory {
		state.MoveHistory = nil
		state.CurrentMoves = nil
		state.CurrentMovesCount = 0
		return
	}

	limit := opts.HistoryLimit
	if limit <= 0 {
		limit = 10
	}

	if len(state.MoveHistory) > limit {
		state.MoveHistory = state.MoveHistory[len(state.MoveHistory)-limit:]
	}
	if len(state.CurrentMoves) > limit {
		state.CurrentMoves = state.CurrentMoves[len(state.CurrentMoves)-limit:]
	}
	state.CurrentMovesCount = len(state.CurrentMoves)
}

// filterSessionInfo removes fields based on options
func filterSessionInfo(info *service.SessionInfo, opts *service.ResponseOptions) *service.SessionInfo {
	if opts == nil {
		return info
	}

	infoCopy := *info

	// Don't include GameState by default
	infoCopy.GameState = nil

	// Filter grid if GameState was requested
	if opts.IncludeGameState && infoCopy.GameState != nil {
		if !opts.IncludeGrid {
			stateCopy := *infoCopy.GameState
			stateCopy.Grid = nil
			infoCopy.GameState = &stateCopy
		}
	}

	return &infoCopy
}

// filterMoveResult removes fields based on options
func filterMoveResult(result *service.MoveResult, opts *service.ResponseOptions) *service.MoveResult {
	if opts == nil {
		return result
	}

	resultCopy := *result

	if opts.Minimal {
		// Keep only essential fields
		resultCopy.GameState = nil
	} else if resultCopy.GameState != nil {
		resultCopy.GameState = filterGameState(resultCopy.GameState, opts)
	}

	return &resultCopy
}

// filterBulkMoveResult removes fields based on options
func filterBulkMoveResult(result *service.BulkMoveResult, opts *service.ResponseOptions) *service.BulkMoveResult {
	if opts == nil {
		return result
	}

	resultCopy := *result

	if opts.Minimal {
		// Keep only essential fields
		resultCopy.GameState = nil
	} else if resultCopy.GameState != nil {
		resultCopy.GameState = filterGameState(resultCopy.GameState, opts)
	}

	return &resultCopy
}

func toTOON(v any) string {
	// Convert to JSON-compatible format first (handles custom types)
	jsonBytes, _ := json.Marshal(v)
	var data any
	json.Unmarshal(jsonBytes, &data)
	service.RedactFogJSON(data)

	// Then marshal to TOON
	s, err := toon.MarshalString(data)
	if err != nil {
		return fmt.Sprintf("error: failed to marshal TOON: %v", err)
	}
	return s
}

func toTOONWithOptions(v any, opts *service.ResponseOptions) string {
	// Convert to JSON-compatible format first (handles custom types)
	jsonBytes, _ := json.Marshal(v)
	var data any
	json.Unmarshal(jsonBytes, &data)
	service.RedactFogJSON(data)

	if opts != nil && !opts.IncludeHistory {
		pruneHistoryFields(data)
	}

	s, err := toon.MarshalString(data)
	if err != nil {
		return fmt.Sprintf("error: failed to marshal TOON: %v", err)
	}
	return s
}

func pruneHistoryFields(v any) {
	switch node := v.(type) {
	case map[string]any:
		delete(node, "move_history")
		delete(node, "current_moves")
		delete(node, "current_moves_count")
		for _, child := range node {
			pruneHistoryFields(child)
		}
	case []any:
		for _, child := range node {
			pruneHistoryFields(child)
		}
	}
}

func errResult(err error) (*mcp.CallToolResult, error) {
	return mcp.NewToolResultText(fmt.Sprintf("error: %v", err)), nil
}

func (s *Server) broadcastToSession(sessionID string, state *engine.GameState) {
	if s.hub == nil {
		return
	}
	s.hub.BroadcastToSession(sessionID, state)
}

func (s *Server) handleGameState(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	state, err := s.svc.GetGameState(ctx, str(req, "session_id"))
	if err != nil {
		return errResult(err)
	}
	opts := extractResponseOptions(req)
	filteredState := filterGameState(state, opts)
	return mcp.NewToolResultText(toTOONWithOptions(filteredState, opts)), nil
}

func (s *Server) handleMove(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	sessionID := str(req, "session_id")
	if err := s.svc.AuthorizeSessionEdit(ctx, sessionID, service.SessionActor{OwnerToken: str(req, "owner_token")}); err != nil {
		return errResult(err)
	}
	result, err := s.svc.Move(ctx, sessionID, str(req, "direction"), boolParam(req, "reset"))
	if err != nil {
		return errResult(err)
	}
	s.broadcastToSession(sessionID, result.GameState)
	opts := extractResponseOptions(req)
	filteredResult := filterMoveResult(result, opts)
	return mcp.NewToolResultText(toTOONWithOptions(filteredResult, opts)), nil
}

func (s *Server) handleBulkMove(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	sessionID := str(req, "session_id")
	if err := s.svc.AuthorizeSessionEdit(ctx, sessionID, service.SessionActor{OwnerToken: str(req, "owner_token")}); err != nil {
		return errResult(err)
	}
	raw, _ := req.GetArguments()["moves"].([]interface{})
	moves := make([]string, 0, len(raw))
	for _, m := range raw {
		if mv, ok := m.(string); ok {
			moves = append(moves, mv)
		}
	}
	result, err := s.svc.BulkMove(ctx, sessionID, moves, boolParam(req, "reset"), service.BulkMoveOptions{})
	if err != nil {
		return errResult(err)
	}
	s.broadcastToSession(sessionID, result.GameState)
	opts := extractResponseOptions(req)
	filteredResult := filterBulkMoveResult(result, opts)
	return mcp.NewToolResultText(toTOONWithOptions(filteredResult, opts)), nil
}

func (s *Server) handleReset(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	sessionID := str(req, "session_id")
	if err := s.svc.AuthorizeSessionEdit(ctx, sessionID, service.SessionActor{OwnerToken: str(req, "owner_token")}); err != nil {
		return errResult(err)
	}
	state, err := s.svc.Reset(ctx, sessionID)
	if err != nil {
		return errResult(err)
	}
	s.broadcastToSession(sessionID, state)
	opts := extractResponseOptions(req)
	filteredState := filterGameState(state, opts)
	return mcp.NewToolResultText(toTOONWithOptions(filteredState, opts)), nil
}

func (s *Server) handleMoveHistory(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	opts := service.HistoryOptions{Page: 1, Limit: 50, Order: "desc"}
	if p, ok := req.GetArguments()["page"].(float64); ok {
		opts.Page = int(p)
	}
	if l, ok := req.GetArguments()["limit"].(float64); ok {
		opts.Limit = int(l)
	}
	if order, ok := req.GetArguments()["order"].(string); ok && strings.EqualFold(order, "asc") {
		opts.Order = "asc"
	}
	history, err := s.svc.GetMoveHistory(ctx, str(req, "session_id"), opts)
	if err != nil {
		return errResult(err)
	}
	return mcp.NewToolResultText(toTOON(history)), nil
}

func (s *Server) handleCreateSession(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := req.GetArguments()
	mapName := strAny(args, "map_id", "map_name")

	opts := service.CreateSessionOptions{}
	if fogEnabled, ok := args["fog_enabled"].(bool); ok {
		opts.FogEnabled = fogEnabled
	}
	if fogRadius, ok := args["fog_radius"].(float64); ok {
		opts.FogRadius = int(fogRadius)
	}
	if gridPassword, ok := args["grid_password"].(string); ok {
		opts.GridPassword = gridPassword
	}
	if moveDelay := intPtrAny(args, "move_delay_ms", "bulk_move_delay_ms"); moveDelay != nil {
		opts.MoveDelayMs = moveDelay
	}

	session, err := s.svc.CreateSession(ctx, mapName, opts)
	if err != nil {
		return errResult(err)
	}
	return mcp.NewToolResultText(toTOON(session)), nil
}

func (s *Server) handleGetSession(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	session, err := s.svc.GetSession(ctx, str(req, "session_id"))
	if err != nil {
		return errResult(err)
	}
	opts := extractResponseOptions(req)
	filteredSession := filterSessionInfo(session, opts)
	return mcp.NewToolResultText(toTOONWithOptions(filteredSession, opts)), nil
}

func (s *Server) handleUpdateSession(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	id := strAny(req.GetArguments(), "id", "session_id")
	if id == "" {
		return errResult(fmt.Errorf("id is required"))
	}
	displayName := str(req, "display_name")
	if displayName == "" {
		return errResult(fmt.Errorf("display_name is required"))
	}
	if err := s.svc.AuthorizeSessionChange(ctx, id, service.SessionActor{OwnerToken: str(req, "owner_token")}); err != nil {
		return errResult(err)
	}
	session, err := s.svc.UpdateSessionDisplayName(ctx, id, displayName)
	if err != nil {
		return errResult(err)
	}
	return mcp.NewToolResultText(toTOON(session)), nil
}

func (s *Server) handleDeleteSession(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	id := strAny(req.GetArguments(), "id", "session_id")
	if id == "" {
		return errResult(fmt.Errorf("id is required"))
	}
	if err := s.svc.AuthorizeSessionChange(ctx, id, service.SessionActor{OwnerToken: str(req, "owner_token")}); err != nil {
		return errResult(err)
	}
	if err := s.svc.DeleteSession(ctx, id); err != nil {
		return errResult(err)
	}
	return mcp.NewToolResultText(toTOON(map[string]string{"message": fmt.Sprintf("Session %s deleted", id)})), nil
}

func (s *Server) handleListSessions(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	sessions, err := s.svc.ListSessions(ctx)
	if err != nil {
		return errResult(err)
	}
	sortField := strings.ToLower(str(req, "sort"))
	if sortField != "created" {
		sortField = "action"
	}
	order := parseSortOrder(str(req, "order"))

	goSort.Slice(sessions, func(i, j int) bool {
		ti, tj := sessions[i].LastActionAt, sessions[j].LastActionAt
		if sortField == "created" {
			ti, tj = sessions[i].CreatedAt, sessions[j].CreatedAt
		}
		if order == "asc" {
			return ti.Before(tj)
		}
		return ti.After(tj)
	})

	total := len(sessions)
	if limit := intParam(req, "limit"); limit > 0 && limit < len(sessions) {
		sessions = sessions[:limit]
	}

	filtered := make([]*service.SessionInfo, 0, len(sessions))
	for _, sess := range sessions {
		sessCopy := *sess
		sessCopy.GameState = nil
		filtered = append(filtered, &sessCopy)
	}

	payload := map[string]interface{}{
		"count":    len(filtered),
		"total":    total,
		"sessions": filtered,
		"sort":     sortField,
		"order":    order,
	}
	return mcp.NewToolResultText(toTOON(payload)), nil
}

func (s *Server) handleUnifiedSessions(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	sessions, err := s.svc.ListSessions(ctx)
	if err != nil {
		return errResult(err)
	}
	mapNameFilter := str(req, "map_name")
	if mapNameFilter != "" {
		filtered := make([]*service.SessionInfo, 0, len(sessions))
		for _, sess := range sessions {
			if sess.MapName == mapNameFilter {
				filtered = append(filtered, sess)
			}
		}
		sessions = filtered
	}

	mapName := ""
	if len(sessions) > 0 {
		mapName = sessions[0].MapName
	} else if mapNameFilter != "" {
		mapName = mapNameFilter
	}

	unified := make([]map[string]interface{}, 0, len(sessions))
	for _, sess := range sessions {
		unified = append(unified, map[string]interface{}{
			"session_id":     sess.ID,
			"created_at":     sess.CreatedAt,
			"last_action_at": sess.LastActionAt,
			"game_state":     sess.GameState,
			"game_map":       sess.GameMap,
		})
	}

	return mcp.NewToolResultText(toTOON(map[string]interface{}{
		"map_name": mapName,
		"count":    len(unified),
		"sessions": unified,
	})), nil
}

func (s *Server) handleListMaps(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	maps, err := s.svc.ListMaps(ctx)
	if err != nil {
		return errResult(err)
	}
	var sb strings.Builder
	for _, m := range maps {
		sb.WriteString(fmt.Sprintf("- %s\n", m.MapID))
	}
	return mcp.NewToolResultText(sb.String() + "\n" + toTOON(maps)), nil
}

func (s *Server) handleGetMap(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	name := str(req, "name")
	if name == "" {
		return errResult(fmt.Errorf("name is required"))
	}
	if err := checkUIMapPassword(str(req, "password")); err != nil {
		return errResult(err)
	}
	entry, err := s.svc.GetMapEntry(ctx, name)
	if err != nil {
		return errResult(err)
	}
	if entry.Status == service.MapStatusDraft && !s.adminAuthorized(ctx) {
		return errResult(fmt.Errorf("map %q not found", name))
	}
	return mcp.NewToolResultText(toTOON(entry.Config)), nil
}

func (s *Server) handleCreateMap(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.requireMapAdmin(ctx); err != nil {
		return errResult(err)
	}
	args := req.GetArguments()
	name := str(req, "name")
	if name == "" {
		return errResult(fmt.Errorf("name is required"))
	}
	cfg := decodeMapConfig(args)
	if cfg.Name == "" {
		cfg.Name = name
	}
	res, err := s.svc.CreateMap(ctx, name, cfg)
	if err != nil {
		return errResult(err)
	}
	return mcp.NewToolResultText(toTOON(map[string]interface{}{
		"message":  fmt.Sprintf("map %q created", name),
		"map_id":   name,
		"edit_key": res.EditKey,
		"note":     "store edit_key; it is required by update_map and delete_map and will not be shown again",
	})), nil
}

func (s *Server) handleUpdateMap(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.requireMapAdmin(ctx); err != nil {
		return errResult(err)
	}
	args := req.GetArguments()
	name := str(req, "name")
	if name == "" {
		return errResult(fmt.Errorf("name is required"))
	}
	entry, err := s.svc.GetMapEntry(ctx, name)
	if err != nil {
		return errResult(err)
	}
	cfg := entry.Config
	if v, ok := args["name"].(string); ok && strings.TrimSpace(v) != "" {
		cfg.Name = v
	}
	if v, ok := args["description"].(string); ok {
		cfg.Description = v
	}
	if v, ok := args["grid_size"].(float64); ok {
		cfg.GridSize = int(v)
	}
	if v, ok := args["max_battery"].(float64); ok {
		cfg.MaxBattery = int(v)
	}
	if v, ok := args["starting_battery"].(float64); ok {
		cfg.StartingBattery = int(v)
	}
	if rows, ok := args["layout"].([]interface{}); ok {
		cfg.Layout = make([]string, len(rows))
		for i, r := range rows {
			cfg.Layout[i], _ = r.(string)
		}
	}
	if legend := decodeLegend(args["legend"]); legend != nil {
		cfg.Legend = legend
	}
	if cellConfigs := decodeCellConfigs(args["cell_configs"]); cellConfigs != nil {
		cfg.CellConfigs = cellConfigs
	}
	if _, err := s.svc.UpdateMapOwned(ctx, name, cfg, service.MapActor{Admin: true}); err != nil {
		return errResult(err)
	}
	return mcp.NewToolResultText(fmt.Sprintf("map %q updated", name)), nil
}

func (s *Server) handleValidateMap(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	rawMap, ok := req.GetArguments()["map"].(map[string]interface{})
	if !ok {
		return errResult(fmt.Errorf("map is required"))
	}
	cfg := decodeMapConfig(rawMap)
	if cfg.Name == "" {
		cfg.Name = strAny(rawMap, "name")
	}
	if err := engine.ValidateGameConfig(cfg); err != nil {
		errMsg := err.Error()
		return mcp.NewToolResultText(toTOON(map[string]interface{}{
			"valid":    false,
			"winnable": false,
			"message":  errMsg,
			"error":    errMsg,
		})), nil
	}
	return mcp.NewToolResultText(toTOON(map[string]interface{}{
		"valid":    true,
		"winnable": true,
		"message":  fmt.Sprintf("Map %q is solvable.", cfg.Name),
	})), nil
}

func (s *Server) handleDeleteMap(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := s.requireMapAdmin(ctx); err != nil {
		return errResult(err)
	}
	name := str(req, "name")
	if name == "" {
		return errResult(fmt.Errorf("name is required"))
	}
	if err := s.svc.DeleteMapOwned(ctx, name, service.MapActor{Admin: true}); err != nil {
		return errResult(err)
	}
	return mcp.NewToolResultText(fmt.Sprintf("map %q deleted", name)), nil
}
