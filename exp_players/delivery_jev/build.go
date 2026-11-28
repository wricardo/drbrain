package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type Infrastructure struct {
	Enabled bool `json:"enabled"`
	Prices  struct {
		Charger      int `json:"charger"`
		RoadGround   int `json:"roadGround"`
		RoadDemolish int `json:"roadDemolish"`
		Bridge       int `json:"bridge"`
		Depot        int `json:"depot"`
		ChargingHub  int `json:"chargingHub"`
	} `json:"prices"`
	Limits struct {
		HubLevels int `json:"hubLevels"`
	} `json:"limits"`
	AllowedKinds []string `json:"allowedKinds"`
}

func infrastructureAllows(s *Snapshot, kind string) bool {
	if s.Infrastructure != nil {
		for _, allowed := range s.Infrastructure.AllowedKinds {
			if allowed == kind {
				return true
			}
		}
	}
	return false
}

type buildQuote struct {
	Price  int    `json:"price"`
	Valid  bool   `json:"valid"`
	Reason string `json:"reason"`
}

func (c *Client) quoteBuild(ctx context.Context, kind string, p Point) (buildQuote, error) {
	raw, err := c.post(ctx,
		`query($id: ID!, $kind: Delivery_BuildKind!, $x: Int!, $y: Int!) { delivery { buildQuote(id: $id, kind: $kind, x: $x, y: $y) { price valid reason } } }`,
		map[string]any{"id": c.ID, "kind": kind, "x": p.X, "y": p.Y})
	if err != nil {
		return buildQuote{}, err
	}
	var response struct {
		Delivery struct {
			Quote *buildQuote `json:"buildQuote"`
		} `json:"delivery"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return buildQuote{}, err
	}
	if response.Delivery.Quote == nil {
		return buildQuote{}, fmt.Errorf("build quote unavailable")
	}
	return *response.Delivery.Quote, nil
}

// buildOptions keeps geometry and usefulness in the planner, but leaves every
// placement rule and actual scaled/demolition price to the engine's quote.
// quotesPerRequest keeps one batch of aliased quotes well under the server's
// complexity limit of 1000 (a 100-odd-quote query measured 1017).
const quotesPerRequest = 40

func (c *Client) buildOptions(ctx context.Context, s *Snapshot, an *Analysis) ([]BuildOption, error) {
	if s.Infrastructure == nil {
		return nil, nil
	}
	var candidates []BuildOption
	for _, sp := range an.Spots {
		candidates = append(candidates, BuildOption{Kind: "CHARGER", P: sp.P,
			Benefit: fmt.Sprintf("Beside %s; unlocks %d pending orders and saves %d charging-detour steps.", sp.Near, sp.Unlocks, sp.Steps)})
	}
	var sites []Point
	sites = append(sites, s.City.Kitchens...)
	sites = append(sites, s.City.Customers...)
	for _, kind := range s.Infrastructure.AllowedKinds {
		if kind == "CHARGER" {
			continue
		}
		if kind == "CHARGING_HUB" {
			for _, p := range s.City.Depots {
				candidates = append(candidates, BuildOption{Kind: kind, P: p, Benefit: "Adds charging capacity at an existing depot."})
			}
			continue
		}
		seen := map[string]bool{}
		for _, site := range sites {
			for _, d := range dirs {
				p := Point{X: site.X + d.dx, Y: site.Y + d.dy}
				if p.X < 0 || p.Y < 0 || p.X >= s.City.Width || p.Y >= s.City.Height || seen[key(p.X, p.Y)] {
					continue
				}
				seen[key(p.X, p.Y)] = true
				candidates = append(candidates, BuildOption{Kind: kind, P: p, Benefit: fmt.Sprintf("Infrastructure beside %s; compare connectivity and charging needs before spending.", site.Name)})
			}
		}
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	// The server rejects a query above complexity 1000 and each aliased quote
	// costs part of it, so a city with many sites is quoted in batches.
	quotes := make([]*buildQuote, len(candidates))
	for start := 0; start < len(candidates); start += quotesPerRequest {
		end := min(start+quotesPerRequest, len(candidates))
		var query strings.Builder
		query.WriteString(`query($id: ID!) { delivery {`)
		for i, candidate := range candidates[start:end] {
			fmt.Fprintf(&query, " q%d: buildQuote(id: $id, kind: %s, x: %d, y: %d) { price valid reason }", i, candidate.Kind, candidate.P.X, candidate.P.Y)
		}
		query.WriteString(` } }`)
		raw, err := c.post(ctx, query.String(), map[string]any{"id": c.ID})
		if err != nil {
			return nil, err
		}
		var response struct {
			Delivery map[string]*buildQuote `json:"delivery"`
		}
		if err := json.Unmarshal(raw, &response); err != nil {
			return nil, err
		}
		for i := range candidates[start:end] {
			quotes[start+i] = response.Delivery[fmt.Sprintf("q%d", i)]
		}
	}
	var options []BuildOption
	counts := map[string]int{}
	for i, candidate := range candidates {
		quote := quotes[i]
		if quote == nil || !quote.Valid || float64(quote.Price) > s.Ledger.Money || counts[candidate.Kind] >= 4 {
			continue
		}
		candidate.Price = quote.Price
		options = append(options, candidate)
		counts[candidate.Kind]++
	}
	return options, nil
}
