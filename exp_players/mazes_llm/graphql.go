package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// sessionFields is the GraphQL selection this player decodes. It is the whole
// public session: the fogged level view, the run state with the path, and the
// map catalog metadata. Field names match model.go.
const sessionFields = `
    id attempts bestMoves
    map { name levelCount maxMoves parMoves forcedDescents keys doors }
    state { pos { level x y } moves status path { level x y } keysHeld }
    view { level levelCount rows portals { glyph a { level x y } b { level x y } } }
    lastEvent { move blocked via collectedKey }
`

// Client is a minimal mazes GraphQL client over the unified /graphql endpoint.
// One session per client; every write returns the full snapshot.
type Client struct {
	URL   string
	ID    string
	Token string
	HTTP  *http.Client
}

// NewClient points a client at the unified GraphQL endpoint.
func NewClient(url, id, token string) *Client {
	return &Client{URL: url, ID: id, Token: token, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

type gqlError struct {
	Message string `json:"message"`
}

func (c *Client) post(ctx context.Context, query string, vars map[string]any) (json.RawMessage, error) {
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
		msgs := make([]string, 0, len(wire.Errors))
		for _, e := range wire.Errors {
			msgs = append(msgs, e.Message)
		}
		return nil, fmt.Errorf("graphql: %s", strings.Join(msgs, "; "))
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

func (c *Client) decode(raw json.RawMessage, field string) (*Session, error) {
	var wrap struct {
		Mazes json.RawMessage `json:"mazes"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return nil, fmt.Errorf("decoding %s: %w", field, err)
	}
	var inner struct {
		Session *Session `json:"session"`
		Move    *Session `json:"move"`
		Reset   *Session `json:"reset"`
	}
	if err := json.Unmarshal(wrap.Mazes, &inner); err != nil {
		return nil, fmt.Errorf("decoding %s: %w", field, err)
	}
	out := inner.Session
	switch field {
	case "move":
		out = inner.Move
	case "reset":
		out = inner.Reset
	}
	if out == nil {
		return nil, fmt.Errorf("session %s: empty %s response", c.ID, field)
	}
	return out, nil
}

// Session reads the session's current snapshot.
func (c *Client) Session(ctx context.Context) (*Session, error) {
	raw, err := c.post(ctx,
		`query($id: ID!) { mazes { session(id: $id) {`+sessionFields+`} } }`,
		map[string]any{"id": c.ID})
	if err != nil {
		return nil, err
	}
	return c.decode(raw, "session")
}

// Move attempts one step in dir (UP, RIGHT, DOWN or LEFT) and returns the new
// snapshot. A blocked attempt is a success at the protocol level: check
// LastEvent.Blocked.
func (c *Client) Move(ctx context.Context, dir string) (*Session, error) {
	raw, err := c.post(ctx,
		`mutation($id: ID!, $dir: Mazes_Direction!, $t: String) {
			mazes { move(sessionID: $id, direction: $dir, ownerToken: $t) {`+sessionFields+`} }
		}`,
		map[string]any{"id": c.ID, "dir": strings.ToUpper(dir), "t": c.Token})
	if err != nil {
		return nil, err
	}
	return c.decode(raw, "move")
}

// Reset restarts the same map; attempts and bestMoves are kept.
func (c *Client) Reset(ctx context.Context) (*Session, error) {
	raw, err := c.post(ctx,
		`mutation($id: ID!, $t: String) { mazes { reset(sessionID: $id, ownerToken: $t) {`+sessionFields+`} } }`,
		map[string]any{"id": c.ID, "t": c.Token})
	if err != nil {
		return nil, err
	}
	return c.decode(raw, "reset")
}

// Rename sets the display name shown in the lobby.
func (c *Client) Rename(ctx context.Context, name string) error {
	_, err := c.post(ctx,
		`mutation($id: ID!, $name: String!, $t: String) { mazes { renameSession(id: $id, displayName: $name, ownerToken: $t) { id } } }`,
		map[string]any{"id": c.ID, "name": name, "t": c.Token})
	return err
}
