package engine

// Outcome is the terminal result reported by an order transition.
type Outcome string

const (
	OutcomeOnTime   Outcome = "on_time"
	OutcomeLate     Outcome = "late"
	OutcomeExpired  Outcome = "expired"
	OutcomeDeclined Outcome = "declined"
	OutcomeSpoiled  Outcome = "spoiled"
)

// recordOutcome is the single accounting point for terminal transitions.
// Callers own order state/payment; hooks own service and contract accounting.
func (w *World) recordOutcome(o *Order, out Outcome) {
	switch out {
	case OutcomeOnTime:
		w.Ledger.Deliveries++
		w.Ledger.OnTimeStreak++
		w.Ledger.DeliveriesByItem[o.Item]++
	case OutcomeLate:
		w.Ledger.LateDeliveries++
		w.Ledger.OnTimeStreak = 0
		w.Ledger.DeliveriesByItem[o.Item]++
	case OutcomeExpired:
		w.Ledger.ExpiredOrders++
		w.Ledger.OnTimeStreak = 0
	case OutcomeDeclined:
		w.Ledger.DeclinedOrders++
	case OutcomeSpoiled:
		w.Ledger.OrdersSpoiled++
		w.Ledger.OnTimeStreak = 0
	}
	w.recordCustomerOutcome(o, out)
	w.recordServiceOutcome(o, out)
	w.recordContractOutcome(o, out)
	if w.outcomeHook != nil {
		w.outcomeHook(out)
	}
}
