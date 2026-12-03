package engine

import (
	"fmt"
	"maps"
)

// Save state.
//
// A save is (city file, SavedState). The city file stays the terrain truth and
// SavedState carries everything the session changed on top of it, so a map
// content fix still applies to an existing save instead of freezing old
// geography into it.
//
// SavedState is exported and imported as one struct rather than through narrow
// setters, because the narrow-setter shape had a real failure mode: a field the
// restore path forgot was silently left at its zero value. Build-added chargers,
// district reveals, unlocked mechanics and the order spawner's memory were all
// lost across a reload while every individual setter looked correct.
//
// City mutations are NOT stored a second time. ImportState replays the saved
// tier log, so there is exactly one description of what a tier does: the city
// config.

// SavedStateVersion is the version exportState writes.
//
// 12 added Car.Mods, the fitted vehicle modifications. 13 added Car.Lease and
// Car.Gig, fleet financing. 14 added Businesses, the kitchens the player owns.
// All are additive and absent in older saves, so those load with none of them.
// 15 added the risk-lever decisions: Insured, the surged districts, and each
// car's OvertimeDay. 16 added Car.WaitingOrders, the orders an arrival covers;
// older saves rebuild it from the assignments they were written with.
const SavedStateVersion = 16

// legacyEventMoved and legacyEventSpawned are event types the feed used to
// store. Neither is emitted any more — movement is visible on the map and the
// order list already carries every spawn — so ImportState drops the rows older
// saves still hold rather than displaying them forever.
const (
	legacyEventMoved   = "car_moved"
	legacyEventSpawned = "order_spawned"
)

// SavedState is the restartable half of a World: everything that is not derived
// from the city file.
type SavedState struct {
	// Version is the save shape: absent (0) means version 1, written before
	// run state existed. Additive fields in older versions retain their zero
	// values; new versions must remain loadable through ImportState.
	Version int `json:"version,omitempty"`

	// Mode, RunOver, EndReason and EndTick are the run state. A save without
	// them is a standard run that is not over. EndReason is one of the End*
	// sentinels (EndBankrupt or EndRetired) and is only meaningful while RunOver
	// is set.
	Mode      Mode   `json:"mode,omitempty"`
	RunOver   bool   `json:"run_over,omitempty"`
	EndReason string `json:"end_reason,omitempty"`
	EndTick   int64  `json:"end_tick,omitempty"`

	// FinalScore is the score recorded by EndRun. It is saved because it reads
	// the fleet at end-of-run and must not move when the valuation rules do.
	// A finished save written before the score existed carries 0 and
	// ImportState recomputes it.
	FinalScore int `json:"final_score,omitempty"`

	// Tick is the number of completed ticks; a restore resumes at this tick.
	Tick int64 `json:"tick"`
	// Seed drives every deterministic decision, so a save without it cannot
	// replay.
	Seed uint64 `json:"seed"`
	// Ledger is the cash, reputation and service-counter state.
	Ledger *Ledger `json:"ledger"`

	// Cars and Orders are deep copies taken by ExportState, so serialising them
	// does not race the ticker.
	Cars   []*Car   `json:"cars"`
	Orders []*Order `json:"orders"`

	// NextCarSeq and OrderSeq keep generated ids unique after a restore.
	NextCarSeq int `json:"next_car_seq"`
	OrderSeq   int `json:"order_seq"`

	// Builds are the player's paid infrastructure decisions, replayed after
	// the tier log on restore so terrain and entities match what was bought.
	Builds []Build `json:"builds,omitempty"`
	// Contracts are accepted monthly commitments. Each row carries the quote it
	// was accepted at, so a reload cannot rewrite terms or rescore a month.
	Contracts []Contract `json:"contracts,omitempty"`
	// Businesses are the kitchens the player owns. Each keeps the price it was
	// bought at, so a sale can report the realised gain against the true cost.
	Businesses map[string]OwnedBusiness `json:"businesses,omitempty"`
	// Insured is the live insurance policy, and Surged the districts under surge
	// pricing. Both are player decisions, so both are saved.
	Insured bool            `json:"insured,omitempty"`
	Surged  map[string]bool `json:"surged,omitempty"`
	// PlacedChargers is the retired pre-Builds representation of paid chargers.
	// Legacy saves decode it once; new exports leave it empty.
	PlacedChargers []ChargerConfig `json:"placed_chargers,omitempty"`

	// TierLog is the applied tiers in order. The city itself is not stored:
	// ImportState replays the log over the fresh city, so there is one
	// description of what a tier does (the city config). A save older than
	// version 3 has no log; ImportState synthesizes it from the saved tick.
	//
	// TierEligibleSince is retained only so a save written before tiers became
	// automatic still parses; nothing reads it any more.
	TierLog           []TierApplied `json:"tier_log,omitempty"`
	TierEligibleSince *int64        `json:"tier_eligible_since,omitempty"`

	// Satisfaction and ChurnedUntil are sparse per-customer relationship state:
	// a customer absent from the map uses the configured start value. Older
	// saves have neither map.
	Satisfaction map[string]float64 `json:"satisfaction,omitempty"`
	ChurnedUntil map[string]int64   `json:"churned_until,omitempty"`
	// GlobalWindow and DistrictWindows are the rolling service-score rings that
	// drive reputation pay. Their sums are re-derived on import.
	GlobalWindow    OutcomeWindow            `json:"global_window,omitempty"`
	DistrictWindows map[string]OutcomeWindow `json:"district_windows,omitempty"`
	// Licenses records one-time automation purchases (route planner). Unknown
	// entries are dropped on import rather than reaching a snapshot enum.
	Licenses map[string]bool `json:"licenses,omitempty"`

	// Order spawner memory. Without it a reload looks like a fresh city and
	// re-raises the forced first order.
	NextEligibleTick map[string]int64 `json:"next_eligible_tick"`
	LastSpawnTick    int64            `json:"last_spawn_tick"`
	HasSpawned       bool             `json:"has_spawned"`

	// Events is the retained feed, newest last.
	Events []Event `json:"events"`
}

// ExportState returns a deep copy of the restartable world state, so a caller
// can serialise it without holding a lock and without the tick loop mutating
// what is being written.
func (w *World) ExportState() SavedState { return w.exportState(true) }

// ExportFrame returns the per-tick snapshot shape: the restartable state with
// the parts that already have their own per-event storage removed.
//
// The cash and reputation ledgers are append-only and projected per movement
// (delivery_cash_entries, delivery_reputation_entries), so copying their whole
// history into every tick would make storage quadratic in session length. The
// retained event feed is a rolling log rather than state for the same reason,
// and terminal orders have their final rows in
// delivery_order_history: repeating it in every later frame would make the
// frame log grow with session age. What remains is everything that cannot be
// derived: cars, live orders, balances, counters and the order-spawner memory.
func (w *World) ExportFrame() SavedState { return w.exportState(false) }

func (w *World) exportState(full bool) SavedState {
	ledger := w.Ledger.clone(full)
	s := SavedState{
		Version:          SavedStateVersion,
		Mode:             w.Mode,
		RunOver:          w.RunOver,
		EndReason:        w.EndReason,
		EndTick:          w.EndTick,
		FinalScore:       w.FinalScore,
		Tick:             w.Tick,
		Seed:             w.Seed,
		Ledger:           &ledger,
		Cars:             make([]*Car, len(w.Cars)),
		Orders:           make([]*Order, 0, len(w.Orders)),
		NextCarSeq:       w.NextCarSeq,
		OrderSeq:         w.orderSeq,
		Builds:           cloneBuilds(w.Builds),
		Contracts:        append([]Contract(nil), w.Contracts...),
		Businesses:       cloneBusinesses(w.Businesses),
		Insured:          w.Insured,
		Surged:           cloneSurged(w.surged),
		TierLog:          append([]TierApplied(nil), w.TierLog...),
		Satisfaction:     maps.Clone(w.satisfaction),
		ChurnedUntil:     maps.Clone(w.churnedUntil),
		GlobalWindow:     w.globalWindow.clone(),
		DistrictWindows:  cloneDistrictWindows(w.districtWindows),
		Licenses:         maps.Clone(w.Licenses),
		NextEligibleTick: make(map[string]int64, len(w.spawn.NextEligibleTick)),
		LastSpawnTick:    w.spawn.LastSpawnTick,
		HasSpawned:       w.spawn.HasSpawned,
		Events:           append([]Event(nil), w.Events...),
	}
	if !full {
		s.Events = nil
	}
	for i, c := range w.Cars {
		s.Cars[i] = c.Clone()
	}
	for _, o := range w.Orders {
		if !full && o.State.Terminal() {
			continue
		}
		cp := *o
		cp.Kind = o.EffectiveKind()
		s.Orders = append(s.Orders, &cp)
	}
	for k, v := range w.spawn.NextEligibleTick {
		s.NextEligibleTick[k] = v
	}
	return s
}

// ImportState restores the mutable half of a world from a save. The city is
// NOT part of SavedState: the caller must build it from the same city file
// first, because tiers, terrain and fog are reconstructed from that content.
//
// Most restored state is derived rather than trusted: tiers in
// the tier log are replayed, closure windows are re-derived from (Seed, Tick) and the
// current fog, Ledger.Months is rebuilt from Cash, each car's box load is
// recomputed from its cargo, and NextCashSeq is backfilled for saves written
// before the cash ledger existed. It fails on a save newer than this server or with an unknown mode.
func (w *World) ImportState(s SavedState) error {
	if s.Version > SavedStateVersion {
		return fmt.Errorf("save version %d is newer than this server supports (%d)", s.Version, SavedStateVersion)
	}
	w.Mode = s.Mode
	if w.Mode == "" {
		w.Mode = ModeStandard
	}
	if !w.Mode.Valid() {
		return fmt.Errorf("save has unknown mode %q", s.Mode)
	}
	w.RunOver, w.EndReason, w.EndTick = s.RunOver, s.EndReason, s.EndTick
	w.FinalScore = s.FinalScore
	if w.RunOver {
		w.Paused = true
	}
	if s.Ledger != nil {
		ledger := s.Ledger.clone(true)
		w.Ledger = &ledger
	}
	w.Ledger.migrateOperations()
	if w.Ledger.DeliveriesByItem == nil {
		w.Ledger.DeliveriesByItem = map[string]int{}
	}
	// Saves written before the cash ledger existed have no NextCashSeq. Start
	// at 1 and step past any seq already present so a restored session can
	// never hand out a duplicate entry id.
	if w.Ledger.NextCashSeq < 1 {
		w.Ledger.NextCashSeq = 1
	}
	for _, e := range w.Ledger.Cash {
		if e.Seq >= w.Ledger.NextCashSeq {
			w.Ledger.NextCashSeq = e.Seq + 1
		}
	}
	// Saves written before the reputation ledger existed have no
	// NextReputationSeq. Start at 1 and step past any seq already present.
	if w.Ledger.NextReputationSeq < 1 {
		w.Ledger.NextReputationSeq = 1
	}
	for _, e := range w.Ledger.ReputationEntries {
		if e.Seq >= w.Ledger.NextReputationSeq {
			w.Ledger.NextReputationSeq = e.Seq + 1
		}
	}
	// Monthly summaries are derived, not saved. Rebuilding from Cash also
	// backfills sessions written before the report existed.
	w.Ledger.rebuildCashMonths(w.ticksPerMonth)
	if s.Cars != nil {
		w.Cars = make([]*Car, len(s.Cars))
		for i, car := range s.Cars {
			w.Cars[i] = car.Clone()
		}
	}
	if s.Version < 7 {
		for _, car := range w.Cars {
			car.LastDayOdometer = car.StepsTaken
			if class, ok := w.carClasses[car.ClassName]; ok {
				car.Class.WagePerDay = class.WagePerDay
				car.Class.MaintenancePerDay = class.MaintenancePerDay
				car.Class.AgingSteps = class.AgingSteps
			}
		}
	}
	// Fitted mods are saved as ids, and the class above is only their cached
	// effect. Re-deriving here is what keeps the two from disagreeing after a
	// rebalance, and it is why a save written before mods existed loads with
	// its class untouched.
	for _, car := range w.Cars {
		if len(car.Mods) == 0 {
			continue
		}
		car.Class = w.effectiveClass(car.ClassName, car.Mods)
		car.Battery = min(car.Battery, car.Class.MaxBattery)
	}
	if s.Orders != nil {
		w.Orders = make([]*Order, len(s.Orders))
		for i, order := range s.Orders {
			copy := *order
			w.Orders[i] = &copy
		}
	}
	for _, order := range w.Orders {
		// V9 introduced specialized lifecycle timers. Older imported orders
		// retain their quotes without inventing a pickup time or spoil deadline.
		if order.Kind == "" || (s.Version < 9 && order.Kind != KindStandard && order.Kind != KindBulk) {
			order.Kind = KindStandard
		}
	}
	w.Licenses = maps.Clone(s.Licenses)
	if w.Licenses == nil {
		w.Licenses = map[string]bool{}
	}
	// Saved licences are a free-form map, so a save written by an older build
	// can name a capability this build no longer sells. Drop those here rather
	// than letting them reach the snapshot and fail the enum.
	for license := range w.Licenses {
		if !knownLicense(License(license)) {
			delete(w.Licenses, license)
		}
	}
	// Before v11 the route planner licence also sold auto-run. Whoever paid for
	// it keeps the capability they bought, as the autopilot licence.
	if s.Version < 11 && w.Licenses[string(LicenseRoutePlanner)] {
		w.Licenses[string(LicenseAutopilot)] = true
	}
	// The autopilot licence now requires the route planner. A save written while
	// the two were independent can own auto-run alone; grant the prerequisite
	// rather than take back a capability the player paid for.
	if w.Licenses[string(LicenseAutopilot)] {
		w.Licenses[string(LicenseRoutePlanner)] = true
	}
	w.satisfaction = maps.Clone(s.Satisfaction)
	w.churnedUntil = maps.Clone(s.ChurnedUntil)
	w.Seed = s.Seed

	w.Tick = s.Tick
	w.NextCarSeq = s.NextCarSeq
	w.orderSeq = s.OrderSeq

	// The city is rebuilt, not restored: replaying the tier log over the fresh
	// city reproduces the same districts, roads, chargers, licensed classes
	// and unlocked mechanics. A save from before tiers existed has no log, so
	// one is synthesized from the saved tick.
	w.Builds = nil
	log := s.TierLog
	if s.Version < 3 && len(log) == 0 {
		log = w.legacyTierLog(s.Tick)
	}
	if err := w.replayTierLog(log); err != nil {
		return err
	}
	w.restoreReputationWindows(s)

	if err := w.restoreBuilds(s.Builds, s.PlacedChargers); err != nil {
		return err
	}
	w.Contracts = append([]Contract(nil), s.Contracts...)
	w.Businesses = cloneBusinesses(s.Businesses)
	w.Insured = s.Insured
	w.surged = cloneSurged(s.Surged)
	w.contractOffers = nil
	w.contractOfferMonth = -1

	w.spawn.NextEligibleTick = orEmptyInt64(s.NextEligibleTick)
	w.spawn.LastSpawnTick = s.LastSpawnTick
	w.spawn.HasSpawned = s.HasSpawned

	// Rebuild each car's box load from its cargo and the orders' sizes.
	// cargoBoxes is unexported and therefore not serialised; recomputing it
	// here is what keeps it derived state rather than a second source of truth
	// that a reload could silently disagree with.
	for _, c := range w.Cars {
		// A save written before PurchasePrice existed decodes it as 0. The
		// cash ledger still names the car on its purchase entry, so recover
		// the true price there; starter and granted cars have no such entry
		// and stay worth nothing.
		if c.PurchasePrice == 0 {
			for _, e := range w.Ledger.Cash {
				if e.Kind == CashCarPurchase && e.CarID == c.ID && e.Amount < 0 {
					c.PurchasePrice = -e.Amount
					break
				}
			}
		}
		// A queue is a head plus a tail; a save can only be written between
		// ticks, so an empty head with a non-empty tail means the file was
		// hand-edited. Promote rather than run a route with no head.
		if c.QueuedMove == "" && len(c.MoveQueue) > 0 {
			c.QueuedMove = c.MoveQueue[0]
			c.MoveQueue = c.MoveQueue[1:]
		}
		if len(c.MoveQueue) > MaxQueuedMoves-1 {
			c.MoveQueue = c.MoveQueue[:MaxQueuedMoves-1]
		}
		// Before v16 an arrival wait was re-derived from whatever was assigned
		// at the kitchen, so a save taken mid-wait holds no covering set. Rebuild
		// it from the assignments present in the save, which is exactly what the
		// old code would have released.
		if s.Version < 16 && c.WaitingAt != nil {
			if k, ok := w.City.KitchenAt(*c.WaitingAt); ok {
				for _, o := range w.Orders {
					if o.State == OrderAssigned && o.AssignedCar == c.ID && o.KitchenID == k.ID && w.pickupWaitEnabled(o) {
						c.WaitingOrders = append(c.WaitingOrders, o.ID)
					}
				}
			}
			if len(c.WaitingOrders) == 0 {
				c.WaitingAt = nil
			}
		}

		c.cargoBoxes = 0
		for _, id := range c.Cargo {
			if o, ok := w.Order(id); ok {
				c.cargoBoxes += o.Boxes()
			}
		}
	}

	if s.Events != nil {
		// Movement used to enter the feed, one entry per car per tick. It
		// drowned the events a player can act on and is redundant with the car
		// positions, so it is no longer emitted; the same is true of every
		// order spawn, which the order list already carries. Drop the rows
		// older saves still carry rather than displaying them forever.
		kept := make([]Event, 0, len(s.Events))
		for _, e := range s.Events {
			if e.Type == legacyEventMoved || e.Type == legacyEventSpawned {
				continue
			}
			kept = append(kept, e)
		}
		w.Events = kept
	}

	// Derived schedules and routing memo are rebuilt for the restored clock.
	w.rebuildDisruptions()

	// A finished save written before FinalScore existed carries 0. Recompute it
	// here, where the fleet and ledger are fully restored: RunOver refuses every
	// mutation, so the value cannot drift after this point and a later release
	// changing the valuation rules cannot rewrite it either.
	if w.RunOver && w.FinalScore == 0 {
		w.FinalScore = w.liveScore()
	}
	return nil
}

// GrantClasses licenses car classes without running the tier ladder. It
// exists for tests and tooling that need a progressed world directly; gameplay
// reaches these states through tiers.
func (w *World) GrantClasses(classes []string) {
	for _, class := range classes {
		w.buyableClasses[class] = true
	}
}

// Clone returns a deep copy of the ledger, including its per-item counters,
// cash statement and the monthly summaries derived from it.
func (l *Ledger) Clone() Ledger { return l.clone(true) }

// clone copies the ledger. history=false skips the append-only statement and
// the derived monthly summaries, which is what a per-tick frame needs: those
// rows already have their own storage.
func (l *Ledger) clone(history bool) Ledger {
	out := *l
	out.DeliveriesByItem = make(map[string]int, len(l.DeliveriesByItem))
	for k, v := range l.DeliveriesByItem {
		out.DeliveriesByItem[k] = v
	}
	if !history {
		out.Cash = nil
		out.ReputationEntries = nil
		out.Months = nil
		return out
	}
	out.Cash = append([]CashEntry(nil), l.Cash...)
	out.ReputationEntries = append([]ReputationEntry(nil), l.ReputationEntries...)
	out.Months = make([]MonthSummary, len(l.Months))
	for i := range l.Months {
		out.Months[i] = l.Months[i]
		out.Months[i].Categories = append([]MonthCategory(nil), l.Months[i].Categories...)
	}
	return out
}

func orEmptyInt64(m map[string]int64) map[string]int64 {
	if m == nil {
		return map[string]int64{}
	}
	return m
}
