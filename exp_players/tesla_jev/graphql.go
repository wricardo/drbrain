package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// stateFields is the GraphQL selection this player decodes. It deliberately
// omits grid: fog sessions withhold it, and nearbyGrid is the only map the
// rules allow a player to see. The field names match model.go.
const stateFields = `
    playerPos { x y }
    battery maxBattery score totalParks
    visitedParks { id visited }
    message gameOver victory mapName
    totalMoves resetCount currentMovesCount batteryRisk
    fogEnabled fogRadius moveDelayMs
    nearbyGrid { x y type visited id allowedDirections }
`

// Client is a minimal tesla GraphQL client over the unified /graphql endpoint.
// One session per client; every write returns the full state. RetryDelay
// controls how long a transient failure (a dev-server reload, a connection
// drop, or a session briefly missing from the store) is allowed to recover
// before the operation is retried; zero means the default.
type Client struct {
	URL        string
	ID         string
	Token      string
	HTTP       *http.Client
	RetryDelay time.Duration
}

// NewClient points a client at the unified GraphQL endpoint.
func NewClient(url, id, token string) *Client {
	return &Client{URL: url, ID: id, Token: token, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

type gqlError struct {
	Message string `json:"message"`
}

func (c *Client) post(ctx context.Context, query string, vars map[string]any) (json.RawMessage, error) {
	delay := c.RetryDelay
	if delay <= 0 {
		delay = time.Second
	}
	var lastErr error
	for attempt := 0; attempt < 6; attempt++ {
		raw, err := c.postOnce(ctx, query, vars)
		if err == nil {
			return raw, nil
		}
		lastErr = err
		if !transient(err) || ctx.Err() != nil {
			return nil, err
		}
		time.Sleep(time.Duration(attempt+1) * delay)
	}
	return nil, lastErr
}

// transient reports failures worth retrying: a session that is momentarily
// absent (server reload or persistence race) or a dropped connection.
func transient(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	switch {
	case strings.Contains(s, "session") && strings.Contains(s, "not found"):
		return true
	case strings.Contains(s, "connection refused"),
		strings.Contains(s, "connection reset"),
		strings.Contains(s, "unexpected EOF"),
		strings.Contains(s, "EOF"):
		return true
	}
	return false
}

func (c *Client) postOnce(ctx context.Context, query string, vars map[string]any) (json.RawMessage, error) {
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var wire struct {
		Data   json.RawMessage `json:"data"`
		Errors []gqlError      `json:"errors"`
	}
	if err := json.Unmarshal(payload, &wire); err != nil {
		return nil, fmt.Errorf("%s: %s", res.Status, truncate(payload, 400))
	}
	if len(wire.Errors) > 0 {
		return nil, errors.New(wire.Errors[0].Message)
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", res.Status, truncate(payload, 400))
	}
	return wire.Data, nil
}

func truncate(b []byte, n int) string {
	if len(b) <= n {
		return string(b)
	}
	return string(b[:n]) + "…"
}

// Session reads the session's current state.
func (c *Client) Session(ctx context.Context) (*Session, error) {
	raw, err := c.post(ctx,
		`query($id: ID!) { tesla { session(id: $id) { id displayName mapName gameMap { gridSize } gameState { `+stateFields+` } } } }`,
		map[string]any{"id": c.ID})
	if err != nil {
		return nil, err
	}
	var wrap struct {
		Tesla struct {
			Session *Session `json:"session"`
		} `json:"tesla"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return nil, fmt.Errorf("decoding session: %w", err)
	}
	if wrap.Tesla.Session == nil || wrap.Tesla.Session.GameState == nil {
		return nil, fmt.Errorf("session %s: empty response", c.ID)
	}
	return wrap.Tesla.Session, nil
}

// Move drives one step and returns the resulting state.
func (c *Client) Move(ctx context.Context, dir string) (*MoveResult, error) {
	raw, err := c.post(ctx,
		`mutation($id: ID!, $dir: Tesla_Direction!, $t: String) {
			tesla { move(sessionID: $id, direction: $dir, ownerToken: $t) {
				success message gameState { `+stateFields+` }
			} }
		}`,
		map[string]any{"id": c.ID, "dir": dir, "t": c.Token})
	if err != nil {
		return nil, err
	}
	var wrap struct {
		Tesla struct {
			Move *MoveResult `json:"move"`
		} `json:"tesla"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return nil, fmt.Errorf("decoding move: %w", err)
	}
	if wrap.Tesla.Move == nil || wrap.Tesla.Move.GameState == nil {
		return nil, errors.New("move returned no state")
	}
	return wrap.Tesla.Move, nil
}

// Reset restarts the run and returns the fresh state.
func (c *Client) Reset(ctx context.Context) (*GameState, error) {
	raw, err := c.post(ctx,
		`mutation($id: ID!, $t: String) { tesla { reset(sessionID: $id, ownerToken: $t) { `+stateFields+` } } }`,
		map[string]any{"id": c.ID, "t": c.Token})
	if err != nil {
		return nil, err
	}
	var wrap struct {
		Tesla struct {
			Reset *GameState `json:"reset"`
		} `json:"tesla"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return nil, fmt.Errorf("decoding reset: %w", err)
	}
	if wrap.Tesla.Reset == nil {
		return nil, errors.New("reset returned no state")
	}
	return wrap.Tesla.Reset, nil
}

// Rename sets the display name shown in the game lobby.
func (c *Client) Rename(ctx context.Context, name string) error {
	_, err := c.post(ctx,
		`mutation($id: ID!, $name: String!, $t: String) { tesla { updateSession(id: $id, displayName: $name, ownerToken: $t) { id } } }`,
		map[string]any{"id": c.ID, "name": name, "t": c.Token})
	return err
}
