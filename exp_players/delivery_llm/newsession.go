package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
)

// newsession.go starts a session when the player is run without PLAY_ID and
// PLAY_TOKEN, so a run needs nothing but a server and an API key.

// CreateSession creates a session on cityID, or on a random published city
// when cityID is empty, with seed (random when 0), names it name when
// non-empty, and points the client at it. It returns the city and seed actually
// used. Naming at creation costs nothing extra; a blank name leaves the save
// unnamed.
func (c *Client) CreateSession(ctx context.Context, cityID string, seed int, name string) (string, int, error) {
	if cityID == "" {
		ids, err := c.PublishedCities(ctx)
		if err != nil {
			return "", 0, err
		}
		if len(ids) == 0 {
			return "", 0, errors.New("no published city to play: pass -city")
		}
		cityID = ids[rand.IntN(len(ids))]
	}
	if seed == 0 {
		// Any positive label; seeds are strings on the wire because a uint64
		// does not survive a JSON number, and a numeric label keeps its numeric
		// meaning, so this replays exactly.
		seed = 1 + rand.IntN(1<<31-1)
	}
	raw, err := c.post(ctx,
		`mutation($seed: String, $city: ID, $name: String) { deliveryCreateSession(seed: $seed, cityId: $city, displayName: $name) { ownerToken session { id } } }`,
		map[string]any{"seed": strconv.Itoa(seed), "city": cityID, "name": name})
	if err != nil {
		return "", 0, fmt.Errorf("createSession on %s: %w", cityID, err)
	}
	var wrap struct {
		DeliveryCreateSession struct {
			OwnerToken string `json:"ownerToken"`
			Session    struct {
				ID string `json:"id"`
			} `json:"session"`
		} `json:"deliveryCreateSession"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return "", 0, fmt.Errorf("decoding createSession: %w", err)
	}
	r := wrap.DeliveryCreateSession
	if r.Session.ID == "" || r.OwnerToken == "" {
		return "", 0, errors.New("createSession returned no id or owner token")
	}
	c.ID, c.Token = r.Session.ID, r.OwnerToken
	return cityID, seed, nil
}

// Rename sets the session's display name, which is how runs are told apart in
// the fleet dashboard.
func (c *Client) Rename(ctx context.Context, name string) error {
	return c.mutate(ctx,
		`mutation($id: ID!, $name: String!, $t: String) { deliveryRenameSession(id: $id, displayName: $name, ownerToken: $t) { id } }`,
		map[string]any{"id": c.ID, "name": name, "t": c.Token})
}

// PublishedCities lists the ids of published cities. The player reads
// unauthenticated, so a draft would answer "session not found" anyway.
func (c *Client) PublishedCities(ctx context.Context) ([]string, error) {
	raw, err := c.post(ctx, `{ delivery { cities { id status } } }`, nil)
	if err != nil {
		return nil, fmt.Errorf("listing cities: %w", err)
	}
	var wrap struct {
		Delivery struct {
			Cities []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"cities"`
		} `json:"delivery"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return nil, fmt.Errorf("decoding cities: %w", err)
	}
	var ids []string
	for _, c := range wrap.Delivery.Cities {
		if c.Status == "PUBLISHED" {
			ids = append(ids, c.ID)
		}
	}
	return ids, nil
}
