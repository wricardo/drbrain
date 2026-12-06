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
