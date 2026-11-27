package engine

import (
	"slices"
	"sort"
)

// OutcomeWindow is a bounded ring of terminal service scores. Next is the
// write cursor into Scores and is persisted, so a restored window keeps
// overwriting the right slot; sum is NOT persisted and is re-derived on
// import by rebuild, which is what keeps each update constant-time without
// storing a second source of truth.
type OutcomeWindow struct {
	// Scores is the ring contents in write order, oldest first once full. Its
	// length is the window size, not the configured limit: entries are only
	// trimmed when add is called with a smaller limit.
	Scores []float64 `json:"scores,omitempty"`
	// Next is the write cursor and IS persisted, so a restored window keeps
	// overwriting the correct slot instead of replaying from the start.
	Next int `json:"next,omitempty"`
	sum  float64
}

func (r *OutcomeWindow) add(score float64, limit int) {
	if len(r.Scores) > limit {
		ordered := make([]float64, limit)
		for i := range limit {
			ordered[i] = r.Scores[(r.Next+len(r.Scores)-limit+i)%len(r.Scores)]
		}
		r.Scores, r.Next = ordered, 0
		r.rebuild()
	}
	if len(r.Scores) < limit {
		if cap(r.Scores) < limit || r.Next != 0 {
			ordered := make([]float64, len(r.Scores), limit)
			n := copy(ordered, r.Scores[r.Next:])
			copy(ordered[n:], r.Scores[:r.Next])
			r.Scores, r.Next = ordered, 0
		}
		r.Scores = append(r.Scores, score)
		r.sum += score
		return
	}
	r.sum += score - r.Scores[r.Next]
	r.Scores[r.Next] = score
	r.Next = (r.Next + 1) % limit
}

func (r *OutcomeWindow) rebuild() {
	r.sum = 0
	for _, score := range r.Scores {
		r.sum += score
	}
}

func (r OutcomeWindow) rate(initial float64) float64 {
	if len(r.Scores) == 0 {
		return initial
	}
	return r.sum / float64(len(r.Scores))
}

func (r OutcomeWindow) clone() OutcomeWindow {
	r.Scores = slices.Clone(r.Scores)
	return r
}

func cloneDistrictWindows(in map[string]OutcomeWindow) map[string]OutcomeWindow {
	if in == nil {
		return nil
	}
	out := make(map[string]OutcomeWindow, len(in))
	for name, window := range in {
		out[name] = window.clone()
	}
	return out
}

func (w *World) districtReputationEnabled() bool {
	return w.reputationCfg != nil && w.Unlocked(MechDistrictRep)
}

func (w *World) reputationSettings() ReputationConfig {
	if w.districtReputationEnabled() {
		return *w.reputationCfg
	}
	return ReputationConfig{
		Window: 50, GlobalWindow: 100, InitialRate: 0.9, PayFloor: 1,
		Scores: ReputationScores{OnTime: 1, Late: 0.5, Declined: 0.5},
	}
}

func (w *World) rebuildCustomerDistricts() {
	names := make([]string, 0, len(w.City.Districts))
	for name := range w.City.Districts {
		names = append(names, name)
	}
	sort.Strings(names)
	w.customerDistricts = make(map[string]string, len(w.City.Customers))
	w.districtCustomers = make(map[string][]string, len(names)+1)
	w.districtNames = append([]string(nil), names...)
	if _, exists := w.City.Districts["core"]; !exists {
		w.districtNames = append(w.districtNames, "core")
		sort.Strings(w.districtNames)
	}
	for _, cu := range w.City.Customers {
		district := "core"
	search:
		for _, name := range names {
			for _, rect := range w.City.Districts[name].Rects {
				if cu.Pos.X >= rect[0] && cu.Pos.Y >= rect[1] && cu.Pos.X <= rect[2] && cu.Pos.Y <= rect[3] {
					district = name
					break search
				}
			}
		}
		w.customerDistricts[cu.ID] = district
		w.districtCustomers[district] = append(w.districtCustomers[district], cu.ID)
	}
}

// CustomerDistrict is cached by customer id, independent of whether its
// district is revealed or has an active order.
func (w *World) CustomerDistrict(id string) string {
	if name, ok := w.customerDistricts[id]; ok {
		return name
	}
	return "core"
}

// DistrictPayMultiplier is the customer's district service factor before the
// order settles. The optional mechanic affects pay only while unlocked.
func (w *World) DistrictPayMultiplier(customerID string) float64 {
	if !w.districtReputationEnabled() {
		return 1
	}
	cfg := w.reputationCfg
	rate := w.districtWindows[w.CustomerDistrict(customerID)].rate(cfg.InitialRate)
	return cfg.PayFloor + (1-cfg.PayFloor)*rate
}

// DistrictStatus is the snapshot of one district's recent service quality.
type DistrictStatus struct {
	Name          string
	Rate          float64
	Outcomes      int
	PayMultiplier float64
	Customers     []string
}

// Districts returns one status row per configured district, in configuration
// order. Rate is the district's rolling service average (initial_rate until an
// outcome lands) and PayMultiplier is the pay factor it implies, which is 1
// while the district_reputation mechanic is locked. Customers is a copy, so a
// caller cannot mutate the cached membership.
func (w *World) Districts() []DistrictStatus {
	cfg := w.reputationSettings()
	out := make([]DistrictStatus, 0, len(w.districtNames))
	for _, name := range w.districtNames {
		window := w.districtWindows[name]
		rate := window.rate(cfg.InitialRate)
		pay := 1.0
		if w.districtReputationEnabled() {
			pay = cfg.PayFloor + (1-cfg.PayFloor)*rate
		}
		customers := append([]string{}, w.districtCustomers[name]...)
		out = append(out, DistrictStatus{Name: name, Rate: rate, Outcomes: len(window.Scores), PayMultiplier: pay, Customers: customers})
	}
	return out
}

func (w *World) recordServiceOutcome(o *Order, out Outcome) {
	cfg := w.reputationSettings()
	var score float64
	var reason ReputationReason
	switch out {
	case OutcomeOnTime:
		score, reason = cfg.Scores.OnTime, ReputationDelivery
	case OutcomeLate:
		score, reason = cfg.Scores.Late, ReputationLateDelivery
	case OutcomeExpired:
		score, reason = cfg.Scores.Expired, ReputationExpired
	case OutcomeDeclined:
		score, reason = cfg.Scores.Declined, ReputationDeclined
	case OutcomeSpoiled:
		score, reason = cfg.Scores.Spoiled, ReputationSpoiled
	default:
		return
	}
	w.globalWindow.add(score, cfg.GlobalWindow)
	if w.districtReputationEnabled() {
		if w.districtWindows == nil {
			w.districtWindows = make(map[string]OutcomeWindow)
		}
		name := w.CustomerDistrict(o.CustomerID)
		window := w.districtWindows[name]
		window.add(score, cfg.Window)
		w.districtWindows[name] = window
	}
	w.recordReputation(w.maxReputation*w.globalWindow.rate(cfg.InitialRate)-w.Ledger.Reputation, reason, o.ID, "service outcome: "+string(out))
}

func (w *World) restoreReputationWindows(s SavedState) {
	w.globalWindow = s.GlobalWindow.clone()
	w.globalWindow.rebuild()
	w.districtWindows = cloneDistrictWindows(s.DistrictWindows)
	for name, window := range w.districtWindows {
		window.rebuild()
		w.districtWindows[name] = window
	}
	w.rebuildCustomerDistricts()
	if s.Version < 6 {
		// Old saves lack the recent score rings. Their complete terminal order
		// history is available; replay it in terminal-tick order, not creation
		// order, so a late delivery cannot move ahead of an earlier expiry.
		orders := make([]*Order, 0)
		for _, o := range w.Orders {
			if o.State.Terminal() {
				orders = append(orders, o)
			}
		}
		terminalTick := func(o *Order) int64 {
			switch o.State {
			case OrderDone:
				return o.DeliveredTick
			case OrderDeclined:
				return o.DeclinedTick
			default:
				return o.DeadlineTick + 1
			}
		}
		sort.SliceStable(orders, func(i, j int) bool {
			a, b := terminalTick(orders[i]), terminalTick(orders[j])
			if a != b {
				return a < b
			}
			return orders[i].ID < orders[j].ID
		})
		cfg := w.reputationSettings()
		for _, o := range orders {
			score := cfg.Scores.Expired
			if o.State == OrderDone {
				score = cfg.Scores.OnTime
				if o.Late {
					score = cfg.Scores.Late
				}
			} else if o.State == OrderDeclined {
				score = cfg.Scores.Declined
			}
			w.globalWindow.add(score, cfg.GlobalWindow)
			if w.districtReputationEnabled() {
				name := w.CustomerDistrict(o.CustomerID)
				window := w.districtWindows[name]
				window.add(score, cfg.Window)
				if w.districtWindows == nil {
					w.districtWindows = make(map[string]OutcomeWindow)
				}
				w.districtWindows[name] = window
			}
		}
		w.recordReputation(w.maxReputation*w.globalWindow.rate(cfg.InitialRate)-w.Ledger.Reputation, ReputationOpening, "", "restored service aggregate")
	}
}
