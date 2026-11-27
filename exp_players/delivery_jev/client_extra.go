package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

func (c *Client) Build(ctx context.Context, kind string, x, y int) error {
	switch kind {
	case "CHARGER", "ROAD", "BRIDGE", "DEPOT", "CHARGING_HUB":
	default:
		return fmt.Errorf("unknown build kind %q", kind)
	}
	return c.mutate(ctx,
		`mutation($id: ID!, $kind: Delivery_BuildKind!, $x: Int!, $y: Int!, $t: String) { deliveryBuild(id: $id, kind: $kind, x: $x, y: $y, ownerToken: $t) { tick } }`,
		map[string]any{"id": c.ID, "kind": kind, "x": x, "y": y, "t": c.Token})
}

// BuyTier buys the next tier's licence. The engine refuses it unless the tier
// is eligible and affordable.
func (c *Client) BuyTier(ctx context.Context) error {
	return c.mutate(ctx,
		`mutation($id: ID!, $t: String) { deliveryBuyTier(id: $id, ownerToken: $t) { tick tier } }`,
		map[string]any{"id": c.ID, "t": c.Token})
}

// DeclineOrder settles a PENDING or ASSIGNED order; a batch member declines
// its whole uncollected group.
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

var cityRules *MechanicRules

// winBackPrice is the configured cost of recovering one churned customer; 0
// when the city does not enable satisfaction.
var winBackPrice int

// LoadCityRules reads the numbers the snapshot does not carry from the city's
// config document: charge speeds and each tier's council fee share.
// Infrastructure prices, limits and valid builds come from the public API.
func (c *Client) LoadCityRules(ctx context.Context, cityID string) error {
	raw, err := c.post(ctx,
		`query($id: ID!) { delivery { cityConfig(id: $id) } }`,
		map[string]any{"id": cityID})
	if err != nil {
		return err
	}
	var wrap struct {
		Delivery struct {
			CityConfig *string `json:"cityConfig"`
		} `json:"delivery"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return fmt.Errorf("decoding cityConfig: %w", err)
	}
	if wrap.Delivery.CityConfig == nil {
		return fmt.Errorf("city %q has no readable config", cityID)
	}
	var cfg struct {
		MechanicRules
		Charging struct {
			DepotRate           int `json:"depot_rate"`
			ChargerRate         int `json:"charger_rate"`
			ChargerPricePerTick int `json:"charger_price_per_tick"`
		} `json:"charging"`
		Tiers []struct {
			ID             string  `json:"id"`
			ForcedFeeShare float64 `json:"forced_fee_share"`
		} `json:"tiers"`
		Satisfaction *struct {
			WinBackPrice  int `json:"win_back_price"`
			ReturnSatisfy int `json:"return_satisfaction"`
			ChurnTicks    int `json:"churn_ticks"`
		} `json:"satisfaction"`
	}
	if err := json.Unmarshal([]byte(*wrap.Delivery.CityConfig), &cfg); err != nil {
		return fmt.Errorf("parsing city config: %w", err)
	}
	cityRules = &cfg.MechanicRules
	if cfg.Charging.DepotRate > 0 {
		rates.Depot = cfg.Charging.DepotRate
	}
	if cfg.Charging.ChargerRate > 0 {
		rates.Charger = cfg.Charging.ChargerRate
	}
	rates.Price = cfg.Charging.ChargerPricePerTick
	winBackPrice = 0
	if cfg.Satisfaction != nil {
		winBackPrice = cfg.Satisfaction.WinBackPrice
	}
	tierFeeShare = map[string]float64{}
	for _, t := range cfg.Tiers {
		tierFeeShare[t.ID] = t.ForcedFeeShare
	}
	return nil
}

// MechanicRules contains only current public city-config keys. Optional blocks
// stay absent rather than turning unknown fees or limits into zero-dollar offers.
type MechanicRules struct {
	OrderKinds map[string]KindRule   `json:"order_kinds"`
	Layout     []string              `json:"layout"`
	Legend     map[string]string     `json:"legend"`
	CarClasses map[string]AccessRule `json:"car_classes"`
	Districts  map[string]struct {
		Rects [][4]int `json:"rects"`
	} `json:"districts"`
	Pressure *struct {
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

type AccessRule struct {
	LaneAccess          bool     `json:"lane_access"`
	RestrictedTerrain   []string `json:"restricted_terrain"`
	IgnoresClosures     bool     `json:"ignores_closures"`
	PeakBannedDistricts []string `json:"peak_banned_districts"`
}

func writeMechanics(b *strings.Builder, s *Snapshot, r *MechanicRules) {
	fmt.Fprintf(b, "Run: mode %s, score %d, pressure %.2f; credit limit $%d, interest due estimate $%d, bankruptcy risk %t. Owned automation licences: %v.\n", s.Mode, s.Score, s.Pressure, s.CreditLimit, s.InterestDueEstimate, s.BankruptcyRisk, s.Licenses)
	if s.FinalScore != nil {
		fmt.Fprintf(b, "Final score: %d.\n", *s.FinalScore)
	}
	b.WriteString("Standard runs can borrow within unlocked credit and end at a month boundary below the credit limit; relaxed runs have no interest or bankruptcy. Cash runway is not a borrowing budget. These players keep manual routing: clearMoves/moveCar overrides auto-run and clears server stops. Licences do not make this player's planner automatic.\n")
	b.WriteString("Express loses its premium when late, plus the configured late satisfaction penalty. VIP eligibility uses district rate and customer satisfaction; on-time and expiry have kind-specific effects. Cold cargo must travel alone: do not assign cold to a loaded car or any new work while cold is aboard. Deliver by spoilTick inclusive; SPOILED is terminal. Scheduled pickup cannot happen before readyTick and its deadline is fixed, never extended by assignment. A batch is one atomic assign/unassign/decline reservation for all uncollected members; capacity is their sum and every drop must be on time for its bonus. Vehicle access is entry-only: L is a restricted lane, class terrain/peak bans and closure exceptions apply only while vehicle_access is unlocked. The backend remains authoritative when access config or future peak timing is unknown.\n")
	for _, m := range s.Modifiers {
		fmt.Fprintf(b, "Active modifier %s (%s), stacks %d: %s\n", m.ID, m.Title, m.Stacks, m.Description)
	}
	for _, batch := range s.Batches {
		fmt.Fprintf(b, "Batch %s: members %v, delivered %d, on time %d, bonus $%d.\n", batch.ID, batch.Members, batch.Delivered, batch.OnTime, batch.Bonus)
	}
	if s.Calendar != nil {
		fmt.Fprintf(b, "Calendar: peak %t, next peak entry tick %d. Routes re-evaluate access after each clock chunk.\n", s.Calendar.IsPeak, s.Calendar.NextPeakTick)
	}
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
		switch strings.ToLower(kind) {
		case "express":
			fmt.Fprintf(b, "  Late deliveries lose the express premium; extra late satisfaction penalty %.3g.\n", k.LatePenaltyExtra)
		case "vip":
			fmt.Fprintf(b, "  VIP on-time satisfaction bonus %.3g, expiry penalty %.3g, maximum open %d.\n", k.OnTimeBonus, k.ExpirePenalty, k.MaxOpen)
		case "cold":
			fmt.Fprintf(b, "  Cold cargo lifetime %d ticks after pickup; its final tick is safe.\n", k.MaxCargoTicks)
		case "scheduled":
			fmt.Fprintf(b, "  Scheduled lead %d..%d ticks; fixed delivery window %d ticks after readiness.\n", k.LeadMin, k.LeadMax, k.WindowTicks)
		case "batch":
			fmt.Fprintf(b, "  Batch drops %d..%d; all-on-time completion bonus share %.3g.\n", k.DropsMin, k.DropsMax, k.BonusShare)
		}
	}
	for _, cls := range s.CarClasses {
		if access, ok := r.CarClasses[cls.ClassName]; ok {
			fmt.Fprintf(b, "Class %s access while vehicle_access is unlocked: lanes %t, restricted terrain %v, ignores closures %t, peak-banned districts %v.\n", cls.ClassName, access.LaneAccess, access.RestrictedTerrain, access.IgnoresClosures, access.PeakBannedDistricts)
		}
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
