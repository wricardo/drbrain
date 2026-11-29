package engine

import (
	"encoding/json"
	"sort"
)

// The game has no wall clock calendar: a month is a fixed slice of simulation
// ticks so monthly totals replay exactly from (seed, commands). The slice
// length is the map's ticks_per_month; the shipped map uses 600, which gives
// the 3000-tick canary run five months at roughly 48 deliveries per month.

// Ledger is the playthrough's running score: money, reputation and the
// counters read by the score (score.go), the tier requirements (TierRequires)
// and the HUD/snapshot views. It is deliberately a plain struct of
// monotonic-ish totals, so requirement checks never have to interpret the
// world.
//
// Distinction worth keeping straight:
//
//	Money       current balance (spendable, can go down)
//	MoneyEarned lifetime earnings (never decreases; the score and the HUD
//	            read this)
type Ledger struct {
	// Money is the current spendable balance; purchases, fines, charging,
	// tows and upkeep reduce it.
	Money int
	// MoneyEarned is lifetime income and never decreases, so the score and the
	// HUD read it instead of Money.
	MoneyEarned int
	// Reputation is the standing score, clamped to [0, max_reputation].
	Reputation float64

	// Deliveries counts on-time deliveries only; a late dropoff increments
	// LateDeliveries, and an order that never arrives increments ExpiredOrders.
	Deliveries     int
	LateDeliveries int
	ExpiredOrders  int
	// DeclinedOrders counts work refused before pickup.
	DeclinedOrders int `json:"declined_orders,omitempty"`
	// OrdersSpoiled counts cold cargo lost after its safe delivery tick.
	OrdersSpoiled int `json:"orders_spoiled,omitempty"`
	// OrdersSpawned counts every order raised this session.
	OrdersSpawned int
	// OnTimeStreak is the run of consecutive on-time deliveries; a late
	// delivery or an expiry resets it.
	OnTimeStreak int
	// Tows counts paid recalls to a depot.
	Tows int
	// DeliveriesByItem counts completed deliveries by item id: late deliveries
	// are included, and the unit is orders, not boxes.
	DeliveriesByItem map[string]int

	// Expiry diagnostics: why orders failed, not just that they did.
	ExpiredUnclaimed int // never assigned to any car
	ExpiredAssigned  int // claimed but never picked up in time
	ExpiredInTransit int // picked up but not delivered in time

	// OperationsPaid is lifetime wages, maintenance and rent recognized in the
	// cash ledger. Neither it nor TowFees reduces lifetime delivery income.
	OperationsPaid int
	TowFees        int

	// Cash is the checking-account ledger: one entry per movement of Money,
	// oldest first, each carrying the running balance after the movement and
	// the car it belongs to when one does. It is the detailed record the totals
	// above summarise; the totals stay because the score and the HUD read them
	// without scanning history.
	Cash []CashEntry

	// Months is the month-by-month income/expense summary derived from Cash.
	// It is not serialised: ImportState rebuilds it from the statement, which
	// keeps old saves compatible and prevents two sources of truth. The
	// in-memory value is maintained incrementally by recordCash so snapshots do
	// not rescan the whole history on every tick.
	Months []MonthSummary `json:"-"`

	// NextCashSeq is the id handed to the next entry. Persisted so two entries
	// can never share a seq across a save/restore.
	NextCashSeq int

	// ReputationEntries is the append-only standing history: one row per
	// reputation change, oldest first, with the running balance after it.
	// New saves also carry an opening row from newStartLedger.
	ReputationEntries []ReputationEntry `json:"reputation_entries,omitempty"`
	// NextReputationSeq is the id handed to the next reputation entry.
	NextReputationSeq int `json:"next_reputation_seq,omitempty"`
}

// TerminalOutcomes is the score's reliability denominator. Open orders cannot
// dilute it; declining work counts as an outcome, not an on-time delivery.
func (l *Ledger) TerminalOutcomes() int {
	return l.Deliveries + l.LateDeliveries + l.ExpiredOrders + l.DeclinedOrders + l.OrdersSpoiled
}

// ReputationReason categorises one change to the standing score.
type ReputationReason string

const (
	ReputationOpening      ReputationReason = "opening"
	ReputationDelivery     ReputationReason = "delivery"
	ReputationLateDelivery ReputationReason = "late_delivery"
	ReputationExpired      ReputationReason = "expired"
	ReputationDeclined     ReputationReason = "declined"
	ReputationSpoiled      ReputationReason = "spoiled"
)

// ReputationEntry is one movement of the standing score.
type ReputationEntry struct {
	Seq     int              `json:"seq"`
	Tick    int64            `json:"tick"`
	Delta   float64          `json:"delta"`
	Balance float64          `json:"balance"`
	Reason  ReputationReason `json:"reason"`
	OrderID string           `json:"order_id,omitempty"`
	Memo    string           `json:"memo,omitempty"`
}

// CashEntryKind categorises one movement through the player's balance.
type CashEntryKind string

const (
	CashOpening         CashEntryKind = "opening"
	CashDelivery        CashEntryKind = "delivery"
	CashLateDelivery    CashEntryKind = "late_delivery"
	CashBatchBonus      CashEntryKind = "batch_bonus"
	CashContractBonus   CashEntryKind = "contract_bonus"
	CashContractPenalty CashEntryKind = "contract_penalty"
	CashOrderFine       CashEntryKind = "order_fine"
	CashWage            CashEntryKind = "wage"
	CashMaintenance     CashEntryKind = "maintenance"
	CashRent            CashEntryKind = "rent"
	CashAutomation      CashEntryKind = "automation"
	CashInterest        CashEntryKind = "interest"
	CashCharging        CashEntryKind = "charging"
	CashTow             CashEntryKind = "tow"
	CashCarPurchase     CashEntryKind = "car_purchase"
	CashCarSale         CashEntryKind = "car_sale"
	CashGrant           CashEntryKind = "grant"
	// CashLicense is a tier licence bought by the player or the council's
	// fee for forcing one.
	CashLicense CashEntryKind = "license"

	// CashBuild records player-bought chargers (BuyCharger). City expansion
	// itself is a tier (see CashLicense), not a build purchase; older statements
	// also keep their BUILD rows under this kind.
	CashBuild   CashEntryKind = "build"
	CashTip     CashEntryKind = "tip"
	CashWinBack CashEntryKind = "win_back"
	// CashVehicleMod is a fitted vehicle modification, or its removal. It is a
	// capital purchase like a build, so it reports under BUILDS rather than
	// under operating costs.
	CashVehicleMod CashEntryKind = "vehicle_mod"
	// CashLeaseDeposit is the up-front payment that starts a lease: capital, like
	// buying the car outright, so it reports under BUILDS.
	CashLeaseDeposit CashEntryKind = "lease_deposit"
	// CashLease is the recurring monthly payment: an operating cost, because it
	// buys time in the vehicle rather than the vehicle.
	CashLease     CashEntryKind = "lease"
	CashLeaseExit CashEntryKind = "lease_exit"
	CashGigShare  CashEntryKind = "gig_share"
	// Business ownership: a purchase is capital, a sale is capital returned, and
	// the monthly result is income or an operating loss.
	CashBusinessPurchase CashEntryKind = "business_purchase"
	CashBusinessSale     CashEntryKind = "business_sale"
	CashBusinessIncome   CashEntryKind = "business_income"
	CashBusinessLoss     CashEntryKind = "business_loss"
	CashBusinessCapex    CashEntryKind = "business_capex"
	// Risk levers: the premium is an operating cost, the bonus is delivery
	// income, and a covered charge is a rebate in the same bucket it offsets.
	CashInsurance        CashEntryKind = "insurance"
	CashInsuranceCovered CashEntryKind = "insurance_covered"
	CashGuaranteeBonus   CashEntryKind = "guarantee_bonus"
	CashSurgeBonus       CashEntryKind = "surge_bonus"
)

// CashCategory groups statement kinds into the buckets the monthly report
// shows. Kinds stay the detailed label on each row; categories are what the
// income/expense breakdown totals. Opening capital is deliberately its own
// category and is excluded from monthly income: starting money is not earnings.
type CashCategory string

const (
	CashCategoryOpening        CashCategory = "opening"
	CashCategoryDeliveryIncome CashCategory = "delivery_income"
	CashCategoryRewards        CashCategory = "rewards"
	CashCategoryOrderFines     CashCategory = "order_fines"
	CashCategoryOperations     CashCategory = "operations"
	CashCategoryCharging       CashCategory = "charging"
	CashCategoryTows           CashCategory = "tows"
	CashCategoryCarPurchases   CashCategory = "car_purchases"
	CashCategoryCarSales       CashCategory = "car_sales"
	CashCategoryBuilds         CashCategory = "builds"
	// CashCategoryBusiness is a kitchen's own trading, which is not delivery
	// work: keeping it separate is what lets a panel answer "is the business
	// side paying for itself".
	CashCategoryBusiness CashCategory = "business"
	// CashCategoryCashFromAssets is capital turning back into cash (a business
	// sale). It is deliberately not income: selling a kitchen does not earn
	// money, it releases what was already there.
	CashCategoryCashFromAssets CashCategory = "cash_from_assets"
	CashCategoryOther          CashCategory = "other"
)

// Category maps a statement kind to its monthly bucket. Unknown kinds fall
// into other rather than disappearing from the totals, so a newly added kind
// cannot make the monthly report disagree with the statement.
func (k CashEntryKind) Category() CashCategory {
	switch k {
	case CashOpening:
		return CashCategoryOpening
	case CashDelivery, CashLateDelivery, CashTip, CashBatchBonus:
		return CashCategoryDeliveryIncome
	case CashGrant, CashContractBonus:
		return CashCategoryRewards
	case CashOrderFine, CashContractPenalty:
		return CashCategoryOrderFines
	case CashWage, CashMaintenance, CashRent, CashAutomation, CashInterest, CashLeaseExit, CashGigShare, CashInsurance:
		return CashCategoryOperations
	case CashInsuranceCovered:
		return CashCategoryOperations
	case CashGuaranteeBonus, CashSurgeBonus:
		return CashCategoryDeliveryIncome
	case CashCharging:
		return CashCategoryCharging
	case CashTow:
		return CashCategoryTows
	case CashCarPurchase:
		return CashCategoryCarPurchases
	case CashCarSale:
		return CashCategoryCarSales
	case CashBuild, CashLicense, CashVehicleMod, CashLeaseDeposit, CashBusinessPurchase, CashBusinessCapex:
		return CashCategoryBuilds
	case CashBusinessSale:
		return CashCategoryCashFromAssets
	case CashBusinessIncome:
		return CashCategoryBusiness
	case CashBusinessLoss:
		return CashCategoryBusiness
	case CashWinBack:
		return CashCategoryOther
	}
	return CashCategoryOther
}

// cashCategoryOrder is the deterministic report order. It is a slice rather
// than a map iteration so a monthly breakdown does not reshuffle between
// snapshots.
var cashCategoryOrder = []CashCategory{
	CashCategoryDeliveryIncome,
	CashCategoryRewards,
	CashCategoryOrderFines,
	CashCategoryOperations,
	CashCategoryCharging,
	CashCategoryTows,
	CashCategoryCarPurchases,
	CashCategoryCarSales,
	CashCategoryBuilds,
	CashCategoryBusiness,
	CashCategoryCashFromAssets,
	CashCategoryOther,
	CashCategoryOpening,
}

func cashCategoryRank(c CashCategory) int {
	for i, candidate := range cashCategoryOrder {
		if candidate == c {
			return i
		}
	}
	return len(cashCategoryOrder)
}

// MonthSummary is one accounting month of the checking account.
//
// Income and Expenses are positive magnitudes; Net is derived by the view.
// Opening capital does not appear here, and a month with no real movement is
// represented by a zero summary when the view fills gaps.
type MonthSummary struct {
	// Index is the 1-based accounting month.
	Index int
	// StartTick and EndTick are inclusive tick bounds.
	StartTick int64
	EndTick   int64
	Income    int
	Expenses  int
	// Categories is the per-category breakdown; Other may carry both sides.
	Categories []MonthCategory
}

// MonthCategory is one category's movement within a month. A normal category
// has either Income or Expenses set, but Other can carry both.
type MonthCategory struct {
	Category CashCategory
	Income   int
	Expenses int
}

// monthForTick returns the 1-based accounting month containing tick.
func monthForTick(tick, ticksPerMonth int64) int {
	if tick < 0 {
		return 1
	}
	return int(tick/ticksPerMonth) + 1
}

// monthBounds returns the half-open tick range of a 1-based month.
func monthBounds(month int, ticksPerMonth int64) (start, end int64) {
	start = int64(month-1) * ticksPerMonth
	return start, start + ticksPerMonth - 1
}

// addCashToMonth folds one recorded entry into the in-memory monthly summary.
// Opening capital is skipped; every other movement contributes to exactly one
// side of the month and to exactly one category.
func (l *Ledger) addCashToMonth(e CashEntry, ticksPerMonth int64) {
	category := e.Kind.Category()
	if category == CashCategoryOpening {
		return
	}
	month := monthForTick(e.Tick, ticksPerMonth)
	for len(l.Months) < month {
		index := len(l.Months) + 1
		start, end := monthBounds(index, ticksPerMonth)
		l.Months = append(l.Months, MonthSummary{
			Index: index, StartTick: start, EndTick: end,
		})
	}
	m := &l.Months[month-1]
	if e.Amount > 0 {
		m.Income += e.Amount
	} else if e.Amount < 0 {
		m.Expenses += -e.Amount
	}
	for i := range m.Categories {
		if m.Categories[i].Category != category {
			continue
		}
		if e.Amount > 0 {
			m.Categories[i].Income += e.Amount
		} else if e.Amount < 0 {
			m.Categories[i].Expenses += -e.Amount
		}
		return
	}
	c := MonthCategory{Category: category}
	if e.Amount > 0 {
		c.Income = e.Amount
	} else if e.Amount < 0 {
		c.Expenses = -e.Amount
	}
	m.Categories = append(m.Categories, c)
	sort.SliceStable(m.Categories, func(i, j int) bool {
		return cashCategoryRank(m.Categories[i].Category) < cashCategoryRank(m.Categories[j].Category)
	})
}

// rebuildCashMonths re-derives the monthly summaries from the statement.
// ImportState calls it so an old save (or a ledger built by hand in a test)
// gets the same report as a live session.
func (l *Ledger) rebuildCashMonths(ticksPerMonth int64) {
	l.Months = nil
	for _, e := range l.Cash {
		l.addCashToMonth(e, ticksPerMonth)
	}
}

// CashEntry is one line of the checking-account ledger.
//
// Amount is signed: deliveries and grants are positive, every purchase and fee
// is negative. Balance is the running balance AFTER the movement, so a client
// can render an account statement without replaying history. Amount is what
// was actually charged, which is not always what was billed: without credit
// unlocked, fines, upkeep and tows clamp at a zero balance (with credit the
// balance may go negative down to -CreditLimit), and a charge of $0 records no
// entry at all.
//
// CarID/CarName are filled for movements that are about one car: a delivery
// (the car that dropped it off), upkeep (the car that was billed), a charging
// session, a tow, and a car purchase (the car bought). Fleet-wide movements
// (grants, contract settlements) leave both empty. CarName is a snapshot so a
// statement stays readable without joining against the current fleet.
type CashEntry struct {
	Seq     int           `json:"seq"`
	Tick    int64         `json:"tick"`
	Kind    CashEntryKind `json:"kind"`
	Amount  int           `json:"amount"`
	Balance int           `json:"balance"`
	CarID   string        `json:"car_id,omitempty"`
	CarName string        `json:"car_name,omitempty"`
	OrderID string        `json:"order_id,omitempty"`
	Memo    string        `json:"memo,omitempty"`
}

// NewLedger returns a ledger with the given starting balance: Money is set to
// startMoney, a non-zero balance is recorded as the opening cash entry, and
// Lifetime MoneyEarned starts at zero, so starting capital is not counted as
// earnings.
//
// Reputation starts at a neutral 3.0 so the type is usable without a map
// config (tests, fixtures). A real world does not keep that value: newStartLedger
// seeds it at 0.9 × max_reputation and newWorld then overwrites it with
// max_reputation × reputation.initial_rate (the shipped map starts at 0.85 of
// the maximum).
func NewLedger(startMoney int) *Ledger {
	l := &Ledger{
		Money:             startMoney,
		Reputation:        3.0, // neutral default; NewWorld starts at max_reputation
		DeliveriesByItem:  map[string]int{},
		NextCashSeq:       1,
		NextReputationSeq: 1,
	}
	if startMoney != 0 {
		l.Cash = append(l.Cash, CashEntry{
			Seq:     0,
			Kind:    CashOpening,
			Amount:  startMoney,
			Balance: startMoney,
			Memo:    "opening balance",
		})
	}
	return l
}

// recordReputation applies one standing change and appends the actual delta to
// the history. The actual delta, not the nominal config amount, is stored so a
// clamp at 0 or max_reputation does not make the series lie. A clamped-to-zero
// change records nothing: the line did not move.
func (w *World) recordReputation(delta float64, reason ReputationReason, orderID, memo string) float64 {
	if delta == 0 {
		return 0
	}
	before := w.Ledger.Reputation
	w.Ledger.Reputation += delta
	w.clampReputation()
	applied := w.Ledger.Reputation - before
	if applied == 0 {
		return 0
	}
	if w.Ledger.NextReputationSeq < 1 {
		w.Ledger.NextReputationSeq = 1
	}
	w.Ledger.ReputationEntries = append(w.Ledger.ReputationEntries, ReputationEntry{
		Seq:     w.Ledger.NextReputationSeq,
		Tick:    w.Tick,
		Delta:   applied,
		Balance: w.Ledger.Reputation,
		Reason:  reason,
		OrderID: orderID,
		Memo:    memo,
	})
	w.Ledger.NextReputationSeq++
	return applied
}

// recordCash applies one movement to the balance and appends it to the ledger.
//
// It returns the signed amount recorded. Recurring operations and energy
// (charging) remain owed when cash runs out, so being broke never makes driving
// free; other expenses clamp to available cash. Zero amounts produce no
// statement row.
//
// Every money mutation in the engine goes through here. If a new one does not,
// the balance still changes but the statement silently loses the line, so add
// the call at the mutation site rather than deriving entries later.
func (w *World) recordCash(kind CashEntryKind, amount int, car *Car, orderID, memo string) int {
	if amount == 0 {
		return 0
	}
	applied := amount
	if applied < 0 && !w.creditEnabled() && kind != CashWage && kind != CashMaintenance && kind != CashRent && kind != CashAutomation && kind != CashCharging {
		// Without credit, incidental expenses use only available cash.
		available := w.Ledger.Money
		if available < 0 {
			available = 0
		}
		if -applied > available {
			applied = -available
		}
	}
	if applied == 0 {
		return 0
	}
	w.Ledger.Money += applied

	entry := CashEntry{
		Seq:     w.Ledger.NextCashSeq,
		Tick:    w.Tick,
		Kind:    kind,
		Amount:  applied,
		Balance: w.Ledger.Money,
		OrderID: orderID,
		Memo:    memo,
	}
	if car != nil {
		entry.CarID = car.ID
		entry.CarName = car.Name
	}
	w.Ledger.NextCashSeq++
	w.Ledger.Cash = append(w.Ledger.Cash, entry)
	w.Ledger.addCashToMonth(entry, w.ticksPerMonth)
	switch kind {
	case CashWage, CashMaintenance, CashRent, CashAutomation, CashInterest:
		w.Ledger.OperationsPaid -= applied
	}
	return applied
}

// UnmarshalJSON migrates historical upkeep counters and statement kinds at the
// saved-data boundary; current engine and API contracts only expose operations.
func (l *Ledger) UnmarshalJSON(data []byte) error {
	type ledgerJSON Ledger
	doc := struct {
		*ledgerJSON
		LegacyUpkeepPaid int `json:"UpkeepPaid"`
	}{ledgerJSON: (*ledgerJSON)(l)}
	if err := json.Unmarshal(data, &doc); err != nil {
		return err
	}
	if l.OperationsPaid == 0 {
		l.OperationsPaid = doc.LegacyUpkeepPaid
	}
	l.migrateOperations()
	return nil
}

func (l *Ledger) migrateOperations() {
	total := 0
	for i := range l.Cash {
		entry := &l.Cash[i]
		if entry.Kind == CashEntryKind("upkeep") {
			entry.Kind = CashMaintenance
		}
		switch entry.Kind {
		case CashWage, CashMaintenance, CashRent, CashAutomation, CashInterest:
			total -= entry.Amount
		}
	}
	if l.OperationsPaid == 0 {
		l.OperationsPaid = total
	}
}
