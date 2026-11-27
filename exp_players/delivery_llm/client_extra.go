package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

func (c *Client) Build(ctx context.Context, kind string, x, y int) error {
	return c.mutate(ctx,
		`mutation($id: ID!, $kind: Delivery_BuildKind!, $x: Int!, $y: Int!, $t: String) { deliveryBuild(id: $id, kind: $kind, x: $x, y: $y, ownerToken: $t) { tick } }`,
		map[string]any{"id": c.ID, "kind": kind, "x": x, "y": y, "t": c.Token})
}

type BuildQuote struct {
	Price  int    `json:"price"`
	Valid  bool   `json:"valid"`
	Reason string `json:"reason"`
}

func (c *Client) QuoteBuild(ctx context.Context, kind string, x, y int) (BuildQuote, error) {
	raw, err := c.post(ctx, `query($id: ID!, $kind: Delivery_BuildKind!, $x: Int!, $y: Int!) { delivery { buildQuote(id: $id, kind: $kind, x: $x, y: $y) { price valid reason } } }`, map[string]any{"id": c.ID, "kind": kind, "x": x, "y": y})
	if err != nil {
		return BuildQuote{}, err
	}
	var wrap struct {
		Delivery struct {
			BuildQuote BuildQuote `json:"buildQuote"`
		} `json:"delivery"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return BuildQuote{}, fmt.Errorf("decoding build quote: %w", err)
	}
	return wrap.Delivery.BuildQuote, nil
}

// BuyTier buys the next tier's licence. The engine refuses it unless the tier
// is eligible and affordable.
func (c *Client) BuyTier(ctx context.Context) error {
	return c.mutate(ctx,
		`mutation($id: ID!, $t: String) { deliveryBuyTier(id: $id, ownerToken: $t) { tick tier } }`,
		map[string]any{"id": c.ID, "t": c.Token})
}

// DeclineOrder settles a PENDING or ASSIGNED order. A batch member declines
// its whole uncollected group in the engine.
func (c *Client) DeclineOrder(ctx context.Context, orderID string) error {
	return c.mutate(ctx,
		`mutation($id: ID!, $order: ID!, $t: String) { deliveryDeclineOrder(id: $id, orderId: $order, ownerToken: $t) { tick } }`,
		map[string]any{"id": c.ID, "order": orderID, "t": c.Token})
}

// WinBackCustomer pays the configured price to recover one churned customer.
func (c *Client) WinBackCustomer(ctx context.Context, customerID string) error {
	return c.mutate(ctx,
		`mutation($id: ID!, $customer: ID!, $t: String) { deliveryWinBackCustomer(id: $id, customerId: $customer, ownerToken: $t) { tick } }`,
		map[string]any{"id": c.ID, "customer": customerID, "t": c.Token})
}

// AcceptContract takes one monthly contract offer.
func (c *Client) AcceptContract(ctx context.Context, offerID string) error {
	return c.mutate(ctx,
		`mutation($id: ID!, $offer: ID!, $t: String) { deliveryAcceptContract(id: $id, offerID: $offer, ownerToken: $t) { tick } }`,
		map[string]any{"id": c.ID, "offer": offerID, "t": c.Token})
}

// Retire ends the run and banks the final score. Every mutation after it fails
// with GAME_OVER, reads keep working.
func (c *Client) Retire(ctx context.Context) error {
	return c.mutate(ctx,
		`mutation($id: ID!, $t: String) { deliveryRetire(id: $id, ownerToken: $t) { tick runOver endReason finalScore } }`,
		map[string]any{"id": c.ID, "t": c.Token})
}

// Event is one row of the session's activity feed.
type Event struct {
	Tick    int     `json:"tick"`
	Type    string  `json:"type"`
	Message string  `json:"message"`
	CarID   *string `json:"carId"`
}

// Events reads the feed from sinceTick on, oldest first. The feed is a ring:
// truncated reports that rows before the oldest retained one are gone.
func (c *Client) Events(ctx context.Context, sinceTick int) ([]Event, bool, error) {
	raw, err := c.post(ctx,
		`query($id: ID!, $since: Int!) { delivery { events(id: $id, sinceTick: $since, limit: 500) { truncated events { tick type message carId } } } }`,
		map[string]any{"id": c.ID, "since": sinceTick})
	if err != nil {
		return nil, false, err
	}
	var wrap struct {
		Delivery struct {
			Events struct {
				Truncated bool    `json:"truncated"`
				Events    []Event `json:"events"`
			} `json:"events"`
		} `json:"delivery"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return nil, false, fmt.Errorf("decoding events: %w", err)
	}
	return wrap.Delivery.Events.Events, wrap.Delivery.Events.Truncated, nil
}

// CityRules is the part of the city config the snapshot does not carry: the
// economy, the demand of every authored customer and the tier ladder's fee
// rules. It is static for a session, so it belongs in the cached prompt prefix.
type CityRules struct {
	MechanicRules
	Infrastructure *struct {
		Enabled bool           `json:"enabled"`
		Prices  map[string]int `json:"prices"`
		Limits  struct {
			Chargers  int `json:"chargers"`
			HubLevels int `json:"hub_levels"`
		} `json:"limits"`
	} `json:"infrastructure"`
	StartingMoney int `json:"starting_money"`
	TicksPerMonth int `json:"ticks_per_month"`
	Charging      struct {
		DepotRate           int `json:"depot_rate"`
		ChargerRate         int `json:"charger_rate"`
		ChargerPricePerTick int `json:"charger_price_per_tick"`
	} `json:"charging"`
	Fleet struct {
		TowFeePerTile int `json:"tow_fee_per_tile"`
		TowFeeMin     int `json:"tow_fee_min"`
	} `json:"fleet"`
	CarClasses map[string]struct {
		Capacity          int `json:"capacity"`
		WagePerDay        int `json:"wage_per_day"`
		MaintenancePerDay int `json:"maintenance_per_day"`
		AgingSteps        int `json:"aging_steps"`
	} `json:"car_classes"`
	Economy *struct {
		ParkedWageShare     float64 `json:"parked_wage_share"`
		DepotRentPerMonth   int     `json:"depot_rent_per_month"`
		ChargerRentPerMonth int     `json:"charger_rent_per_month"`
		ResaleShare         float64 `json:"resale_share"`
		ResaleFloor         float64 `json:"resale_floor"`
		ResaleLifeFactor    float64 `json:"resale_life_factor"`
		BillingDayTicks     int     `json:"billing_day_ticks"`
	} `json:"economy"`
	Satisfaction *struct {
		ChurnBelow      float64 `json:"churn_below"`
		ChurnTicks      int     `json:"churn_ticks"`
		ReturnSatisfy   int     `json:"return_satisfaction"`
		WinBackPrice    int     `json:"win_back_price"`
		TipMax          float64 `json:"tip_max"`
		FrequencyAtZero float64 `json:"frequency_at_zero"`
		FrequencyAt100  float64 `json:"frequency_at_100"`
	} `json:"satisfaction"`
	Items  map[string]string `json:"items"`
	Orders struct {
		RewardBase           map[string]int `json:"reward_base"`
		DistanceBonusPerTile int            `json:"distance_bonus_per_tile"`
		LatePayMultiplier    float64        `json:"late_pay_multiplier"`
		ExpireFineDivisor    int            `json:"expire_fine_divisor"`
		RewardBulkBase       float64        `json:"reward_bulk_base"`
		RewardBulkPerBox     float64        `json:"reward_bulk_per_box"`
		MinRouteTicks        int            `json:"min_route_ticks"`
		MinDeadlineTicks     int            `json:"min_deadline_ticks"`
		UnreachableLegTicks  int            `json:"unreachable_leg_ticks"`
	} `json:"orders"`
	Kitchens []struct {
		ID   string   `json:"id"`
		Menu []string `json:"menu"`
	} `json:"kitchens"`
	Customers []AuthoredCustomer `json:"customers"`
	Tiers     []struct {
		ID               string  `json:"id"`
		CouncilGraceTick int     `json:"council_grace_ticks"`
		ForcedFeeShare   float64 `json:"forced_fee_share"`
		Effects          []struct {
			Type     string             `json:"type"`
			Entities []AuthoredCustomer `json:"entities"`
		} `json:"effects"`
	} `json:"tiers"`
}

// AuthoredCustomer is a house that raises orders: what it wants and how often.
// Tier effects add more of them with the same shape.
type AuthoredCustomer struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Demands  []string `json:"demands"`
	Interval int      `json:"order_interval_ticks"`
	Jitter   int      `json:"jitter_ticks"`
	Pos      struct {
		X int `json:"x"`
		Y int `json:"y"`
	} `json:"pos"`
}

// quote mirrors the engine's first-assignment re-quote: the ticks a car at
// from would get, slack x (from->kitchen + kitchen->customer) in walking
// steps, floored by the city's minimums. steps returns -1 for no route.
func (r *CityRules) quote(pressure float64, kind string, prep int, steps func(a, b Point) int, from, kitchen, customer Point) int {
	if r == nil || r.Pressure == nil || r.Pressure.Curves.DeadlineSlack == nil {
		return 0
	}
	o := r.Orders
	slack := r.Pressure.Curves.DeadlineSlack.at(pressure)
	total := 0
	for _, leg := range [2]int{steps(from, kitchen), steps(kitchen, customer)} {
		if leg >= 0 {
			total += leg
		} else {
			total += o.UnreachableLegTicks
		}
	}
	total = max(total, o.MinRouteTicks)
	est := max(float64(total)*slack, float64(o.MinDeadlineTicks))
	window := int(est+0.5) + max(prep, 0)
	if k, ok := r.OrderKinds[strings.ToLower(kind)]; ok {
		window = max(1, int(float64(window)*k.DeadlineMult+0.5))
	}
	return window
}

// customers returns every authored customer, including the ones a tier adds.
func (r *CityRules) customers() []AuthoredCustomer {
	if r == nil {
		return nil
	}
	out := append([]AuthoredCustomer(nil), r.Customers...)
	for _, t := range r.Tiers {
		for _, e := range t.Effects {
			if e.Type == "add_customer" {
				out = append(out, e.Entities...)
			}
		}
	}
	return out
}

// LoadCityRules reads the city's config document. The charging numbers also
// feed the router (`rates`) and the tier fee shares feed the tier line.
func (c *Client) LoadCityRules(ctx context.Context, cityID string) (*CityRules, error) {
	raw, err := c.post(ctx,
		`query($id: ID!) { delivery { cityConfig(id: $id) } }`,
		map[string]any{"id": cityID})
	if err != nil {
		return nil, err
	}
	var wrap struct {
		Delivery struct {
			CityConfig *string `json:"cityConfig"`
		} `json:"delivery"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return nil, fmt.Errorf("decoding cityConfig: %w", err)
	}
	if wrap.Delivery.CityConfig == nil {
		return nil, fmt.Errorf("city %q has no readable config", cityID)
	}
	var cfg CityRules
	if err := json.Unmarshal([]byte(*wrap.Delivery.CityConfig), &cfg); err != nil {
		return nil, fmt.Errorf("parsing city config: %w", err)
	}
	if cfg.Charging.DepotRate > 0 {
		rates.Depot = cfg.Charging.DepotRate
	}
	if cfg.Charging.ChargerRate > 0 {
		rates.Charger = cfg.Charging.ChargerRate
	}
	rates.Price = cfg.Charging.ChargerPricePerTick
	coldCargoTicks = cfg.OrderKinds["cold"].MaxCargoTicks
	tierFeeShare = map[string]float64{}
	for _, t := range cfg.Tiers {
		tierFeeShare[t.ID] = t.ForcedFeeShare
	}
	return &cfg, nil
}

// MechanicRules contains only current public city-config keys. Optional blocks
// stay absent rather than turning unknown fees or limits into zero-dollar offers.
type MechanicRules struct {
	OrderKinds map[string]KindRule `json:"order_kinds"`
	Pressure   *struct {
		Curves struct {
			DeadlineSlack    *Curve `json:"deadline_slack"`
			RewardMultiplier *Curve `json:"reward_multiplier"`
		} `json:"curves"`
	} `json:"pressure"`
	Credit     json.RawMessage `json:"credit"`
	Automation json.RawMessage `json:"automation"`
	Dispatcher json.RawMessage `json:"dispatcher"`
	Procedural json.RawMessage `json:"procedural"`
}

type Curve struct {
	Base float64 `json:"base"`
	PerP float64 `json:"per_p"`
	Min  float64 `json:"min"`
	Max  float64 `json:"max"`
}

func (c Curve) at(p float64) float64 {
	return min(max(c.Base+c.PerP*p, c.Min), c.Max)
}

type KindRule struct {
	Mechanic         string  `json:"mechanic"`
	Weight           Curve   `json:"weight"`
	MinSize          int     `json:"min_size"`
	MaxSize          int     `json:"max_size"`
	SizeByP          *Curve  `json:"size_by_p"`
	DeadlineMult     float64 `json:"deadline_mult"`
	PayMult          float64 `json:"pay_mult"`
	MinDistrictRate  float64 `json:"min_district_rate"`
	MinSatisfaction  float64 `json:"min_satisfaction"`
	LatePenaltyExtra float64 `json:"late_penalty_extra"`
	OnTimeBonus      float64 `json:"on_time_bonus"`
	ExpirePenalty    float64 `json:"expire_penalty"`
	MaxOpen          int     `json:"max_open"`
	MaxCargoTicks    int     `json:"max_cargo_ticks"`
	LeadMin          int     `json:"lead_min"`
	LeadMax          int     `json:"lead_max"`
	WindowTicks      int     `json:"window_ticks"`
	DropsMin         int     `json:"drops_min"`
	DropsMax         int     `json:"drops_max"`
	BonusShare       float64 `json:"bonus_share"`
}

func writeMechanics(b *strings.Builder, s *Snapshot, r *MechanicRules) {
	fmt.Fprintf(b, "Run: mode %s, score %d, pressure %.2f; credit limit $%d, interest due estimate $%d, bankruptcy risk %t. Owned automation licences: %v.\n", s.Mode, s.Score, s.Pressure, s.CreditLimit, s.InterestDueEstimate, s.BankruptcyRisk, s.Licenses)
	if s.FinalScore != nil {
		fmt.Fprintf(b, "Final score: %d.\n", *s.FinalScore)
	}
	b.WriteString("Standard runs can borrow within unlocked credit and end at a month boundary below the credit limit; relaxed runs have no interest or bankruptcy. Cash runway is not a borrowing budget. These players keep manual routing: clearMoves/moveCar overrides auto-run and clears server stops. Licences do not make this player's planner automatic.\n")
	if r == nil {
		b.WriteString("City config unavailable: kind distributions, fees and procedural limits are unknown; use live order quantities, deadlines, rewards and server affordability.\n")
		return
	}
	if r.Pressure != nil {
		if c := r.Pressure.Curves.DeadlineSlack; c != nil {
			fmt.Fprintf(b, "Current pressure deadline slack %.3g.\n", c.at(s.Pressure))
		}
		if c := r.Pressure.Curves.RewardMultiplier; c != nil {
			fmt.Fprintf(b, "Current pressure reward multiplier %.3g (already included in live reward).\n", c.at(s.Pressure))
		}
	}
	kinds := make([]string, 0, len(r.OrderKinds))
	for kind := range r.OrderKinds {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	for _, kind := range kinds {
		k := r.OrderKinds[kind]
		upper := k.MaxSize
		if k.SizeByP != nil {
			upper = max(k.MinSize, min(upper, int(k.SizeByP.at(s.Pressure))))
		}
		fmt.Fprintf(b, "Kind %s: configured weight %.3g among eligible kinds, quantity %d..%d now (configured max %d), deadline x%.3g, pay x%.3g; mechanic %q, minimum district rate %.3g, minimum satisfaction %.3g. Live reward includes the kind pay multiplier; do not multiply twice.\n", kind, k.Weight.at(s.Pressure), k.MinSize, upper, k.MaxSize, k.DeadlineMult, k.PayMult, k.Mechanic, k.MinDistrictRate, k.MinSatisfaction)
		fmt.Fprintf(b, "  Specialized terms: late satisfaction penalty extra %.3g, on-time satisfaction bonus %.3g, expiry satisfaction penalty %.3g, max open %d, cold maximum cargo ticks %d, scheduled lead %d..%d and fixed window %d ticks, batch drops %d..%d and completion bonus share %.3g.\n", k.LatePenaltyExtra, k.OnTimeBonus, k.ExpirePenalty, k.MaxOpen, k.MaxCargoTicks, k.LeadMin, k.LeadMax, k.WindowTicks, k.DropsMin, k.DropsMax, k.BonusShare)
	}
	for _, block := range []struct {
		name, explanation string
		raw               json.RawMessage
	}{
		{"Credit", "tier-scaled credit and monthly interest; only while unlocked", r.Credit},
		{"Automation", "optional route-planner licence and daily fee; only while unlocked and owned", r.Automation},
		{"Dispatcher", "optional dispatcher licence, daily fee and rule limit; only while unlocked and owned", r.Dispatcher},
		{"Procedural", "deterministic generated districts after authored tiers; geometry and entities come from each live snapshot, not this authored catalogue", r.Procedural},
	} {
		if len(block.raw) > 0 && string(block.raw) != "null" {
			fmt.Fprintf(b, "%s config (%s): %s\n", block.name, block.explanation, block.raw)
		}
	}
}
