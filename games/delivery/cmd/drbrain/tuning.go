package main

// Harness tuning.
//
// These were constants scattered through perfect.go, hand-tuned against measured
// runs and argued about in comments. A constant cannot be searched, so the beam
// driver (drbrain beam) needs them as data: one value per knob, per rollout.
//
// defaultTuning must reproduce the constants EXACTLY. Every pinned number in
// sim_bot_test.go, perfect_test.go and the README tables was measured with those
// values, and there is a test that pins the defaults to them; a "harmless"
// rounding there silently invalidates every published comparison.
//
// The knobs, and what each one trades:
//
//	fleetSlack     cars above the demand target the fleet may grow to. Bigger
//	               means capacity waiting for work (better latency, more upkeep).
//	needSlack      extra cars a specific unservable order may justify.
//	surplusCash    balance above which spare money buys a surplusClass car.
//	chargerEvery   ticks between charger purchase considerations.
//	chargerCash    balance that must remain after buying a charger.
//	chargerMinGain least total route distance cut that justifies one.
//	cashReserve    held back from every car purchase.
//	slackCap       deadline slack past which a tour is not preferred further.
//	legSlack       ticks added to every leg for traffic the estimate cannot see
//	               (the oracle sets 0: it has none).
//	battMargin     battery kept beyond a route's own cost.
//	handBack       whether a car may return an uncollected order that would now
//	               arrive late. Off by default; measurably worse (see README).
type tuning struct {
	fleetSlack     int
	needSlack      int
	surplusCash    int
	surplusClass   string
	chargerEvery   int
	chargerCash    int
	chargerMinGain int
	cashReserve    int
	slackCap       int64
	legSlack       int64
	battMargin     int
	handBack       bool
}

// defaultTuning is exactly the constants this harness shipped with.
func defaultTuning() tuning {
	return tuning{
		fleetSlack:     fleetSlack,
		needSlack:      needSlack,
		surplusCash:    surplusCash,
		surplusClass:   surplusClass,
		chargerEvery:   chargerEvery,
		chargerCash:    chargerCash,
		chargerMinGain: chargerMinGain,
		cashReserve:    cashReserve,
		slackCap:       slackCap,
		legSlack:       legSlack,
		battMargin:     battMargin,
		handBack:       false,
	}
}
