package main

import (
	"encoding/json"
	"testing"
)

// decode has one shape per operation: a plain session read nests the snapshot
// under `session`, while move and reset return it under their own field. A
// regression here shows up as "empty response" right after a move, so pin it.
func TestDecodeReadsEveryOperationShape(t *testing.T) {
	for _, tc := range []struct {
		field string
		data  string
	}{
		{"session", `{"session":{"id":"a","state":{"pos":{"level":0,"x":1,"y":2}},"view":{"level":0,"rows":["So"]}}}`},
		{"move", `{"move":{"id":"a","state":{"moves":3},"lastEvent":{"via":"WALK","blocked":false}}}`},
		{"reset", `{"reset":{"id":"a","bestMoves":7,"state":{"moves":0}}}`},
	} {
		c := &Client{ID: "s"}
		raw := json.RawMessage(`{"mazes":` + tc.data + `}`)
		s, err := c.decode(raw, tc.field)
		if err != nil {
			t.Fatalf("%s: %v", tc.field, err)
		}
		if s.ID != "a" {
			t.Fatalf("%s: id = %q", tc.field, s.ID)
		}
	}
	c := &Client{ID: "s"}
	if _, err := c.decode(json.RawMessage(`{"mazes":{"move":null}}`), "move"); err == nil {
		t.Fatal("expected an error for an empty move answer")
	}
}

// The lock fields are what make the harness lock-aware; a silent decode miss
// would look like a map without keys.
func TestDecodeReadsLocks(t *testing.T) {
	c := &Client{ID: "s"}
	raw := json.RawMessage(`{"mazes":{"session":{"id":"a","map":{"keys":["a","b"],"doors":["A","B"]},"state":{"keysHeld":["a"]},"lastEvent":{"collectedKey":"a"}}}}`)
	s, err := c.decode(raw, "session")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Map.Keys) != 2 || s.Map.Keys[0] != "a" || len(s.Map.Doors) != 2 || s.Map.Doors[1] != "B" {
		t.Fatalf("map locks = %v / %v", s.Map.Keys, s.Map.Doors)
	}
	if len(s.State.KeysHeld) != 1 || s.State.KeysHeld[0] != "a" {
		t.Fatalf("keysHeld = %v", s.State.KeysHeld)
	}
	if s.LastEvent == nil || s.LastEvent.CollectedKey == nil || *s.LastEvent.CollectedKey != "a" {
		t.Fatalf("collectedKey = %+v", s.LastEvent)
	}
}
