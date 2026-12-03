package session

import (
	"context"
	"fmt"
	"sort"
)

// SeriesPoint is one downsampled value at a tick.
type SeriesPoint struct {
	Tick  int64
	Value float64
}

// SeriesHistory is one session's downsampled series.
type SeriesHistory struct {
	SessionID string
	CityID    string
	Points    []SeriesPoint
}

type seriesSummary struct {
	id         string
	city       string
	tick       int64
	money      int
	reputation float64
}

type seriesWindow struct {
	ordered    []seriesSummary
	sessionIDs []string
	lo         int64
	hi         int64
	width      int64
}

// prepareSeriesWindow loads the selected summaries and resolves the common
// tick window and bucket width. It is the shared front half of every metric
// reader; the metrics differ only in which table supplies the points.
func (m *Manager) prepareSeriesWindow(ctx context.Context, req SeriesRequest) (seriesWindow, error) {
	if m.history == nil {
		return seriesWindow{}, fmt.Errorf("series history: history store is unavailable")
	}
	ids, err := validHistoryIDs(req.IDs)
	if err != nil {
		return seriesWindow{}, err
	}
	maxPoints := req.MaxPoints
	if maxPoints <= 0 {
		maxPoints = 500
	}
	if maxPoints < 10 {
		maxPoints = 10
	}
	if maxPoints > maxHistoryPoints {
		maxPoints = maxHistoryPoints
	}

	var idsArg []string
	if len(ids) > 0 {
		idsArg = ids
	}
	limit := maxHistorySessions
	if req.Visible != nil {
		limit = maxVisibleHistoryScan
	}
	rows, err := m.history.pool.Query(ctx, `
SELECT id, city_id, tick, money, reputation
FROM delivery_sessions
WHERE ($1::text[] IS NULL OR id = ANY($1))
  AND ($2 = '' OR city_id = $2)
ORDER BY created_at DESC
LIMIT $3`, idsArg, req.CityID, limit)
	if err != nil {
		return seriesWindow{}, fmt.Errorf("series history: select sessions: %w", err)
	}
	var summaries []seriesSummary
	for rows.Next() {
		var s seriesSummary
		if err := rows.Scan(&s.id, &s.city, &s.tick, &s.money, &s.reputation); err != nil {
			rows.Close()
			return seriesWindow{}, fmt.Errorf("series history: scan session: %w", err)
		}
		if req.Visible != nil && !req.Visible(s.city) {
			continue
		}
		summaries = append(summaries, s)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return seriesWindow{}, fmt.Errorf("series history: select sessions: %w", err)
	}
	rows.Close()
	if len(summaries) > maxHistorySessions {
		summaries = summaries[:maxHistorySessions]
	}
	if len(summaries) == 0 {
		return seriesWindow{}, nil
	}

	ordered := summaries
	if len(ids) > 0 {
		byID := make(map[string]seriesSummary, len(summaries))
		for _, s := range summaries {
			byID[s.id] = s
		}
		ordered = make([]seriesSummary, 0, len(ids))
		for _, id := range ids {
			if s, ok := byID[id]; ok {
				ordered = append(ordered, s)
			}
		}
	}

	var hi int64
	for _, s := range ordered {
		if s.tick > hi {
			hi = s.tick
		}
	}
	lo := int64(0)
	if req.FromTick != nil {
		lo = *req.FromTick
		if lo < 0 {
			lo = 0
		}
	}
	if req.ToTick != nil && *req.ToTick < hi {
		hi = *req.ToTick
	}
	if hi < lo {
		return seriesWindow{ordered: nil}, nil
	}
	span := hi - lo
	width := int64(1)
	if span > int64(maxPoints) {
		width = (span + int64(maxPoints) - 1) / int64(maxPoints)
	}
	lo = (lo / width) * width

	sessionIDs := make([]string, 0, len(ordered))
	for _, s := range ordered {
		sessionIDs = append(sessionIDs, s.id)
	}
	return seriesWindow{ordered: ordered, sessionIDs: sessionIDs, lo: lo, hi: hi, width: width}, nil
}

// assembleSeries adds the left-edge anchor and the current summary point, then
// sorts and de-duplicates. fallback, when non-nil, is the value before any
// recorded movement (0 for cash and delivered items). Reputation passes nil
// because an old save has no knowable earlier value; its first point is the
// first recorded change.
func assembleSeries(
	ordered []seriesSummary,
	points map[string][]SeriesPoint,
	anchors map[string]float64,
	current map[string]float64,
	req SeriesRequest,
	lo int64,
	fallback *float64,
	optionalCurrent bool,
) []SeriesHistory {
	out := make([]SeriesHistory, 0, len(ordered))
	for _, s := range ordered {
		series := append([]SeriesPoint(nil), points[s.id]...)
		if anchor, ok := anchors[s.id]; ok {
			if len(series) == 0 || series[0].Tick > lo {
				series = append([]SeriesPoint{{Tick: lo, Value: anchor}}, series...)
			}
		} else if fallback != nil {
			if len(series) == 0 || series[0].Tick > lo {
				series = append([]SeriesPoint{{Tick: lo, Value: *fallback}}, series...)
			}
		}
		value, known := current[s.id]
		if optionalCurrent && !known {
			// The table never recorded this session, so there is no current
			// level to draw. Appending 0 would invent a reset that never
			// happened.
		} else if req.ToTick == nil || *req.ToTick >= s.tick {
			if len(series) == 0 || series[len(series)-1].Tick < s.tick {
				series = append(series, SeriesPoint{Tick: s.tick, Value: value})
			}
		}
		sort.SliceStable(series, func(i, j int) bool { return series[i].Tick < series[j].Tick })
		deduped := series[:0]
		for _, p := range series {
			if n := len(deduped); n > 0 && deduped[n-1].Tick == p.Tick {
				deduped[n-1] = p
				continue
			}
			deduped = append(deduped, p)
		}
		out = append(out, SeriesHistory{SessionID: s.id, CityID: s.city, Points: deduped})
	}
	return out
}

// Metric identifies one analytics series. Money, delivered boxes and
// reputation are the original three; the rest are cumulative operational
// counters. Keeping one enum means one request contract for every chart.
type Metric string

const (
	MetricMoney          Metric = "MONEY"
	MetricBoxesDelivered Metric = "BOXES_DELIVERED"
	MetricReputation     Metric = "REPUTATION"

	MetricDeliveries       Metric = "DELIVERIES"
	MetricLateDeliveries   Metric = "LATE_DELIVERIES"
	MetricExpiredOrders    Metric = "EXPIRED_ORDERS"
	MetricOrdersSpoiled    Metric = "ORDERS_SPOILED"
	MetricOrdersCreated    Metric = "ORDERS_CREATED"
	MetricDeliveryIncome   Metric = "DELIVERY_INCOME"
	MetricOrderFines       Metric = "ORDER_FINES"
	MetricOperationsSpend  Metric = "OPERATIONS_SPEND"
	MetricWageSpend        Metric = "WAGE_SPEND"
	MetricMaintenanceSpend Metric = "MAINTENANCE_SPEND"
	MetricRentSpend        Metric = "RENT_SPEND"
	MetricChargingSpend    Metric = "CHARGING_SPEND"
	MetricTowSpend         Metric = "TOW_SPEND"
	MetricTows             Metric = "TOWS"

	// Decision spend: what each trade-off actually cost. Every one is derived
	// from the cash ledger by kind, so a new kind needs no new table.
	MetricVehicleUpgradeSpend Metric = "VEHICLE_UPGRADE_SPEND"
	MetricLeaseSpend          Metric = "LEASE_SPEND"
	MetricGigShareSpend       Metric = "GIG_SHARE_SPEND"
	MetricInsuranceSpend      Metric = "INSURANCE_SPEND"
	MetricInsuranceCovered    Metric = "INSURANCE_COVERED"
	MetricBusinessSpend       Metric = "BUSINESS_SPEND"
	MetricBusinessIncome      Metric = "BUSINESS_INCOME"
	MetricGuaranteeBonus      Metric = "GUARANTEE_BONUS"
	MetricSurgeBonus          Metric = "SURGE_BONUS"

	// Capital and progress levels, captured by the tick hook.
	MetricNetWorth Metric = "NET_WORTH"
	MetricScore    Metric = "SCORE"

	MetricOrdersOpen       Metric = "ORDERS_OPEN"
	MetricOrdersUnassigned Metric = "ORDERS_UNASSIGNED"
	MetricOrdersCarrying   Metric = "ORDERS_CARRYING"
	MetricStreak           Metric = "STREAK"
)

// metricMode decides what a tick bucket means: a running total of events, or
// the last recorded value in the bucket (balances).
type metricMode int

const (
	metricCumulative metricMode = iota
	metricLatest
)

// metricSpec is the SQL shape of one series: which projection table, the tick
// an event belongs to, the value it contributes, terminal-state filter, and
// how buckets and anchors are aggregated. All strings are package constants,
// never input.
type metricSpec struct {
	table     string
	tickExpr  string
	valueExpr string
	where     string
	mode      metricMode
	// fallback is the value before the first event. Nil means the metric has
	// no knowable earlier value (a pre-ledger reputation save).
	fallback *float64
	// summaryValue, when set, supplies the current point from the session
	// summary instead of aggregating the projection.
	summaryValue func(seriesSummary) float64
	// currentTable, currentExpr and currentWhere override how the latest value
	// is read. Gauges use them: their series table stores levels, so summing it
	// would add a level per tick. The live count comes from the order history
	// instead. currentExpr is required; empty keeps the cumulative sum.
	currentTable string
	currentExpr  string
	currentWhere string
	// currentOptional marks a metric whose current value is genuinely unknown
	// for some sessions: a table that started recording after they began. A
	// missing current row then means "draw no current point", rather than the
	// zero a cumulative counter would honestly report.
	currentOptional bool
}

var metricZero = 0.0

var metricSpecs = map[Metric]metricSpec{
	MetricMoney: {
		table: "delivery_cash_entries", tickExpr: "tick", valueExpr: "balance",
		where: "TRUE", mode: metricLatest, fallback: &metricZero,
		summaryValue: func(s seriesSummary) float64 { return float64(s.money) },
	},
	MetricBoxesDelivered: {
		table: "delivery_order_history", tickExpr: "delivered_tick",
		valueExpr: "quantity::double precision", where: "state = 'done'",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricReputation: {
		table: "delivery_reputation_entries", tickExpr: "tick", valueExpr: "balance",
		where: "TRUE", mode: metricLatest,
		summaryValue: func(s seriesSummary) float64 { return s.reputation },
	},
	MetricDeliveries: {
		table: "delivery_order_history", tickExpr: "delivered_tick",
		valueExpr: "1::double precision", where: "state = 'done' AND NOT late",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricLateDeliveries: {
		table: "delivery_order_history", tickExpr: "delivered_tick",
		valueExpr: "1::double precision", where: "state = 'done' AND late",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricExpiredOrders: {
		// Expiry lands on the first tick after the deadline.
		table: "delivery_order_history", tickExpr: "deadline_tick + 1",
		valueExpr: "1::double precision", where: "state = 'expired'",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricOrdersSpoiled: {
		table: "delivery_order_history", tickExpr: "spoil_tick + 1",
		valueExpr: "1::double precision", where: "state = 'spoiled'",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricOrdersCreated: {
		table: "delivery_order_history", tickExpr: "created_tick",
		valueExpr: "1::double precision", where: "TRUE",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricDeliveryIncome: {
		table: "delivery_cash_entries", tickExpr: "tick",
		valueExpr: "amount::double precision", where: "kind IN ('delivery', 'late_delivery', 'tip', 'batch_bonus')",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricOrderFines: {
		// The cash ledger is authoritative: a fine is clamped to the balance,
		// so summing nominal penalties would overstate what was charged.
		table: "delivery_cash_entries", tickExpr: "tick",
		valueExpr: "(-amount)::double precision", where: "kind = 'order_fine'",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricVehicleUpgradeSpend: {
		table: "delivery_cash_entries", tickExpr: "tick",
		valueExpr: "(-amount)::double precision", where: "kind = 'vehicle_mod'",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricLeaseSpend: {
		table: "delivery_cash_entries", tickExpr: "tick",
		valueExpr: "(-amount)::double precision", where: "kind IN ('lease', 'lease_deposit', 'lease_exit')",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricGigShareSpend: {
		table: "delivery_cash_entries", tickExpr: "tick",
		valueExpr: "(-amount)::double precision", where: "kind = 'gig_share'",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricInsuranceSpend: {
		table: "delivery_cash_entries", tickExpr: "tick",
		valueExpr: "(-amount)::double precision", where: "kind = 'insurance'",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricInsuranceCovered: {
		table: "delivery_cash_entries", tickExpr: "tick",
		valueExpr: "amount::double precision", where: "kind = 'insurance_covered'",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricBusinessSpend: {
		table: "delivery_cash_entries", tickExpr: "tick",
		valueExpr: "(-amount)::double precision", where: "kind IN ('business_purchase', 'business_capex', 'business_loss')",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricBusinessIncome: {
		table: "delivery_cash_entries", tickExpr: "tick",
		valueExpr: "amount::double precision", where: "kind = 'business_income'",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricGuaranteeBonus: {
		table: "delivery_cash_entries", tickExpr: "tick",
		valueExpr: "amount::double precision", where: "kind = 'guarantee_bonus'",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricSurgeBonus: {
		table: "delivery_cash_entries", tickExpr: "tick",
		valueExpr: "amount::double precision", where: "kind = 'surge_bonus'",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricOperationsSpend: {
		table: "delivery_cash_entries", tickExpr: "tick",
		valueExpr: "(-amount)::double precision", where: "kind IN ('wage', 'maintenance', 'rent', 'automation', 'interest', 'upkeep')",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricWageSpend: {
		table: "delivery_cash_entries", tickExpr: "tick",
		valueExpr: "(-amount)::double precision", where: "kind = 'wage'",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricMaintenanceSpend: {
		table: "delivery_cash_entries", tickExpr: "tick",
		valueExpr: "(-amount)::double precision", where: "kind = 'maintenance'",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricRentSpend: {
		table: "delivery_cash_entries", tickExpr: "tick",
		valueExpr: "(-amount)::double precision", where: "kind = 'rent'",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricChargingSpend: {
		table: "delivery_cash_entries", tickExpr: "tick",
		valueExpr: "(-amount)::double precision", where: "kind = 'charging'",
		mode: metricCumulative, fallback: &metricZero,
	},
	MetricTowSpend: {
		table: "delivery_cash_entries", tickExpr: "tick",
		valueExpr: "(-amount)::double precision", where: "kind = 'tow'",
		mode: metricCumulative, fallback: &metricZero,
	},
	// Tows is a level from the tick hook, not a sum of cash rows: a tow clamped
	// to an empty balance records no cash movement but still happened.
	MetricTows: {
		table: "delivery_order_ticks", tickExpr: "tick",
		valueExpr: "tows::double precision", where: "tows IS NOT NULL",
		mode:            metricLatest,
		currentTable:    "delivery_order_ticks",
		currentExpr:     "(array_agg(tows ORDER BY tick DESC))[1]::double precision",
		currentWhere:    "tows IS NOT NULL",
		currentOptional: true,
	},
	// The three order gauges read per-tick levels from delivery_order_ticks,
	// written by the tick hook. They keep the last row in each bucket and take
	// the live count from delivery_order_history. No fallback: rows start when
	// the feature was deployed, and a synthetic 0 would misreport history.
	MetricOrdersOpen: {
		table: "delivery_order_ticks", tickExpr: "tick",
		valueExpr: "open_orders::double precision", where: "TRUE",
		mode:         metricLatest,
		currentTable: "delivery_order_history",
		currentExpr:  "COUNT(*) FILTER (WHERE state NOT IN ('done', 'expired', 'declined'))::double precision",
		currentWhere: "TRUE",
	},
	MetricOrdersUnassigned: {
		table: "delivery_order_ticks", tickExpr: "tick",
		valueExpr: "unassigned_orders::double precision", where: "TRUE",
		mode:         metricLatest,
		currentTable: "delivery_order_history",
		currentExpr:  "COUNT(*) FILTER (WHERE state = 'pending' AND assigned_car = '')::double precision",
		currentWhere: "TRUE",
	},
	MetricOrdersCarrying: {
		table: "delivery_order_ticks", tickExpr: "tick",
		valueExpr: "carrying_orders::double precision", where: "TRUE",
		mode:         metricLatest,
		currentTable: "delivery_order_history",
		currentExpr:  "COUNT(*) FILTER (WHERE state = 'picked_up')::double precision",
		currentWhere: "TRUE",
	},
	// The streak is a level, not a counter: it climbs on an on-time delivery
	// and resets to 0 on a late delivery or an expiry. The tick hook records it
	// with the order gauges. Rows written before the column existed are NULL,
	// so they are skipped rather than read as a zero that never happened.
	MetricNetWorth: {
		table: "delivery_order_ticks", tickExpr: "tick",
		valueExpr: "net_worth::double precision", where: "net_worth IS NOT NULL",
		mode:            metricLatest,
		currentTable:    "delivery_order_ticks",
		currentExpr:     "(array_agg(net_worth ORDER BY tick DESC))[1]::double precision",
		currentWhere:    "net_worth IS NOT NULL",
		currentOptional: true,
	},
	MetricScore: {
		table: "delivery_order_ticks", tickExpr: "tick",
		valueExpr: "score::double precision", where: "score IS NOT NULL",
		mode:            metricLatest,
		currentTable:    "delivery_order_ticks",
		currentExpr:     "(array_agg(score ORDER BY tick DESC))[1]::double precision",
		currentWhere:    "score IS NOT NULL",
		currentOptional: true,
	},
	MetricStreak: {
		table: "delivery_order_ticks", tickExpr: "tick",
		valueExpr: "on_time_streak::double precision", where: "on_time_streak IS NOT NULL",
		mode:            metricLatest,
		currentTable:    "delivery_order_ticks",
		currentExpr:     "(array_agg(on_time_streak ORDER BY tick DESC))[1]::double precision",
		currentWhere:    "on_time_streak IS NOT NULL",
		currentOptional: true,
	},
}

// MetricHistory is the analytics series selected by metric. Balances
// (MONEY, REPUTATION) keep the last value in each bucket; the rest sum events
// into a running total. Anchors before the window and the current total are
// read alongside the bucketed events, so a window starting mid-save still
// draws the right level.
func (m *Manager) MetricHistory(ctx context.Context, metric Metric, req SeriesRequest) ([]SeriesHistory, error) {
	ctx, cancel := context.WithTimeout(ctx, historyTimeout)
	defer cancel()
	spec, ok := metricSpecs[metric]
	if !ok {
		return nil, fmt.Errorf("metric history: unknown metric %q", metric)
	}
	w, err := m.prepareSeriesWindow(ctx, req)
	if err != nil || len(w.ordered) == 0 {
		return []SeriesHistory{}, err
	}

	points, anchors, current, err := m.metricSeries(ctx, w, spec)
	if err != nil {
		return nil, err
	}
	return assembleSeries(w.ordered, points, anchors, current, req, w.lo, spec.fallback, spec.currentOptional), nil
}

// TickDurations returns each selected session's elapsed wall-clock seconds at
// recorded ticks: the difference between a frame's insert time and the
// session's first frame. It shares MetricHistory's window and downsampling
// contract: each point is reported at the first tick of its bucket, carrying
// the elapsed time of the bucket's last recorded frame, so the timing chart
// lines up with the other analytics charts.
func (m *Manager) TickDurations(ctx context.Context, req SeriesRequest) ([]SeriesHistory, error) {
	ctx, cancel := context.WithTimeout(ctx, historyTimeout)
	defer cancel()
	if m.snapshots == nil {
		return []SeriesHistory{}, nil
	}
	w, err := m.prepareSeriesWindow(ctx, req)
	if err != nil || len(w.ordered) == 0 {
		return []SeriesHistory{}, err
	}

	rows, err := m.snapshots.pool.Query(ctx, `
WITH bounds AS (
	SELECT session_id, min(created_at) AS first_at
	FROM delivery_tick_snapshots
	WHERE session_id = ANY($1)
	GROUP BY session_id
)
SELECT s.session_id, (s.tick / $2) * $2 AS tick_bucket,
       (array_agg(EXTRACT(EPOCH FROM (s.created_at - b.first_at))::double precision
                  ORDER BY s.tick DESC))[1]
FROM delivery_tick_snapshots s
JOIN bounds b USING (session_id)
WHERE s.tick >= $3
  AND s.tick <= $4
GROUP BY s.session_id, tick_bucket
ORDER BY s.session_id, tick_bucket`, w.sessionIDs, w.width, w.lo, w.hi)
	if err != nil {
		return nil, fmt.Errorf("tick durations: select points: %w", err)
	}
	defer rows.Close()

	points := map[string][]SeriesPoint{}
	for rows.Next() {
		var id string
		var tick int64
		var value float64
		if err := rows.Scan(&id, &tick, &value); err != nil {
			return nil, fmt.Errorf("tick durations: scan point: %w", err)
		}
		points[id] = append(points[id], SeriesPoint{Tick: tick, Value: value})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("tick durations: read points: %w", err)
	}

	out := make([]SeriesHistory, 0, len(w.ordered))
	for _, s := range w.ordered {
		series := points[s.id]
		// A run's first frame is tick 1; anchor the line at the origin so the
		// chart starts at zero seconds when the window includes the start.
		if w.lo == 0 && (len(series) == 0 || series[0].Tick > 0) {
			series = append([]SeriesPoint{{Tick: 0, Value: 0}}, series...)
		}
		out = append(out, SeriesHistory{SessionID: s.id, CityID: s.city, Points: series})
	}
	return out, nil
}

// metricSeries reads the three queries every series needs: totals before the
// window, per-bucket aggregates inside it, and the current value.
func (m *Manager) metricSeries(ctx context.Context, w seriesWindow, spec metricSpec) (map[string][]SeriesPoint, map[string]float64, map[string]float64, error) {
	anchors := map[string]float64{}
	anchorSQL := fmt.Sprintf(`
SELECT session_id, COALESCE(SUM(%s), 0)::double precision
FROM %s
WHERE session_id = ANY($1)
  AND (%s)
  AND (%s) < $2
GROUP BY session_id`, spec.valueExpr, spec.table, spec.where, spec.tickExpr)
	if spec.mode == metricLatest {
		anchorSQL = fmt.Sprintf(`
SELECT DISTINCT ON (session_id) session_id, %s::double precision
FROM %s
WHERE session_id = ANY($1)
  AND (%s)
  AND (%s) <= $2
ORDER BY session_id, (%s) DESC, seq DESC`, spec.valueExpr, spec.table, spec.where, spec.tickExpr, spec.tickExpr)
	}
	rows, err := m.history.pool.Query(ctx, anchorSQL, w.sessionIDs, w.lo)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("metric history: select anchors: %w", err)
	}
	for rows.Next() {
		var id string
		var value float64
		if err := rows.Scan(&id, &value); err != nil {
			rows.Close()
			return nil, nil, nil, fmt.Errorf("metric history: scan anchor: %w", err)
		}
		anchors[id] = value
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, nil, fmt.Errorf("metric history: select anchors: %w", err)
	}
	rows.Close()

	buckets := map[string]map[int64]float64{}
	order := map[string][]int64{}
	pointSQL := fmt.Sprintf(`
SELECT session_id, ((%s) / $2) * $2 AS tick_bucket, SUM(%s)::double precision
FROM %s
WHERE session_id = ANY($1)
  AND (%s)
  AND (%s) >= $3
  AND (%s) <= $4
GROUP BY session_id, tick_bucket
ORDER BY session_id, tick_bucket`, spec.tickExpr, spec.valueExpr, spec.table, spec.where, spec.tickExpr, spec.tickExpr)
	if spec.mode == metricLatest {
		pointSQL = fmt.Sprintf(`
SELECT session_id, ((%s) / $2) * $2 AS tick_bucket,
       (array_agg(%s ORDER BY (%s) DESC, seq DESC))[1]::double precision
FROM %s
WHERE session_id = ANY($1)
  AND (%s)
  AND (%s) >= $3
  AND (%s) <= $4
GROUP BY session_id, tick_bucket
ORDER BY session_id, tick_bucket`, spec.tickExpr, spec.valueExpr, spec.tickExpr, spec.table, spec.where, spec.tickExpr, spec.tickExpr)
	}
	rows, err = m.history.pool.Query(ctx, pointSQL, w.sessionIDs, w.width, w.lo, w.hi)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("metric history: select points: %w", err)
	}
	for rows.Next() {
		var id string
		var tick int64
		var value float64
		if err := rows.Scan(&id, &tick, &value); err != nil {
			rows.Close()
			return nil, nil, nil, fmt.Errorf("metric history: scan point: %w", err)
		}
		if buckets[id] == nil {
			buckets[id] = map[int64]float64{}
		}
		if _, seen := buckets[id][tick]; !seen {
			order[id] = append(order[id], tick)
		}
		buckets[id][tick] += value
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, nil, fmt.Errorf("metric history: select points: %w", err)
	}
	rows.Close()

	points := map[string][]SeriesPoint{}
	for id, ticks := range order {
		if spec.mode == metricLatest {
			for _, tick := range ticks {
				points[id] = append(points[id], SeriesPoint{Tick: tick, Value: buckets[id][tick]})
			}
			continue
		}
		running := anchors[id]
		for _, tick := range ticks {
			running += buckets[id][tick]
			points[id] = append(points[id], SeriesPoint{Tick: tick, Value: running})
		}
	}

	current := map[string]float64{}
	if spec.summaryValue != nil {
		for _, s := range w.ordered {
			current[s.id] = spec.summaryValue(s)
		}
		return points, anchors, current, nil
	}

	currentTable, currentExpr, currentWhere := spec.table, "COALESCE(SUM("+spec.valueExpr+"), 0)::double precision", spec.where
	if spec.currentExpr != "" {
		currentTable, currentExpr, currentWhere = spec.currentTable, spec.currentExpr, spec.currentWhere
		if currentWhere == "" {
			currentWhere = "TRUE"
		}
	}
	rows, err = m.history.pool.Query(ctx, fmt.Sprintf(`
SELECT session_id, %s
FROM %s
WHERE session_id = ANY($1)
  AND (%s)
GROUP BY session_id`, currentExpr, currentTable, currentWhere), w.sessionIDs)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("metric history: select current: %w", err)
	}
	for rows.Next() {
		var id string
		var value float64
		if err := rows.Scan(&id, &value); err != nil {
			rows.Close()
			return nil, nil, nil, fmt.Errorf("metric history: scan current: %w", err)
		}
		current[id] = value
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, nil, fmt.Errorf("metric history: select current: %w", err)
	}
	rows.Close()
	return points, anchors, current, nil
}
