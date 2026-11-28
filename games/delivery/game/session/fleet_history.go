package session

import (
	"context"
	"fmt"
	"sort"
)

// FleetSeries is one session's fleet census series for one class at the sampled
// ticks. Class is "" for the whole-fleet total.
type FleetSeries struct {
	SessionID string
	CityID    string
	Class     string
	Points    []SeriesPoint
}

// FleetHistory returns the per-tick fleet census for the selected sessions: one
// series for the fleet total (Class "") and one per car class that ever existed
// in those sessions. It shares MetricHistory's window and downsampling contract
// so the fleet charts line up with the rest of the analytics page.
//
// Counts are levels read from delivery_fleet_ticks, which the tick hook writes.
// Classes with no cars at a given tick are absent from the table rather than
// stored as zero; a reader must therefore NOT fill gaps with 0, because a class
// that was never owned would then draw a false line at zero for the whole run.
// Buckets keep the last recorded level, and a class's series simply has no
// point in a bucket where it did not exist.
func (m *Manager) FleetHistory(ctx context.Context, req SeriesRequest) ([]FleetSeries, error) {
	ctx, cancel := context.WithTimeout(ctx, historyTimeout)
	defer cancel()
	w, err := m.prepareSeriesWindow(ctx, req)
	if err != nil || len(w.ordered) == 0 {
		return []FleetSeries{}, err
	}

	// Anchors: the level in force just before the window opens, so a window
	// starting mid-run still draws the fleet the player already owned.
	type seriesKey struct {
		session string
		class   string
	}
	anchors := map[seriesKey]float64{}
	anchorRows, err := m.history.pool.Query(ctx, `
SELECT DISTINCT ON (session_id, car_class) session_id, car_class, cars::double precision
FROM delivery_fleet_ticks
WHERE session_id = ANY($1)
  AND tick <= $2
ORDER BY session_id, car_class, tick DESC, seq DESC`, w.sessionIDs, w.lo)
	if err != nil {
		return nil, fmt.Errorf("fleet history: select anchors: %w", err)
	}
	for anchorRows.Next() {
		var key seriesKey
		var value float64
		if err := anchorRows.Scan(&key.session, &key.class, &value); err != nil {
			anchorRows.Close()
			return nil, fmt.Errorf("fleet history: scan anchor: %w", err)
		}
		anchors[key] = value
	}
	if err := anchorRows.Err(); err != nil {
		anchorRows.Close()
		return nil, fmt.Errorf("fleet history: read anchors: %w", err)
	}
	anchorRows.Close()

	buckets := map[seriesKey]map[int64]float64{}
	order := map[seriesKey][]int64{}
	rows, err := m.history.pool.Query(ctx, `
SELECT session_id, car_class, (tick / $2) * $2 AS tick_bucket,
       (array_agg(cars ORDER BY tick DESC, seq DESC))[1]::double precision
FROM delivery_fleet_ticks
WHERE session_id = ANY($1)
  AND tick >= $3
  AND tick <= $4
GROUP BY session_id, car_class, tick_bucket
ORDER BY session_id, car_class, tick_bucket`, w.sessionIDs, w.width, w.lo, w.hi)
	if err != nil {
		return nil, fmt.Errorf("fleet history: select points: %w", err)
	}
	for rows.Next() {
		var key seriesKey
		var tick int64
		var value float64
		if err := rows.Scan(&key.session, &key.class, &tick, &value); err != nil {
			rows.Close()
			return nil, fmt.Errorf("fleet history: scan point: %w", err)
		}
		if buckets[key] == nil {
			buckets[key] = map[int64]float64{}
		}
		if _, seen := buckets[key][tick]; !seen {
			order[key] = append(order[key], tick)
		}
		buckets[key][tick] = value
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("fleet history: read points: %w", err)
	}
	rows.Close()

	out := make([]FleetSeries, 0, len(w.ordered)*(len(order)+1))
	for _, s := range w.ordered {
		keys := make([]string, 0, len(order))
		for key := range order {
			if key.session == s.id {
				keys = append(keys, key.class)
			}
		}
		// The total first, then classes alphabetically: a stable legend order
		// across sessions and reloads.
		sort.Slice(keys, func(i, j int) bool {
			if (keys[i] == fleetTotalClass) != (keys[j] == fleetTotalClass) {
				return keys[i] == fleetTotalClass
			}
			return keys[i] < keys[j]
		})
		for _, class := range keys {
			key := seriesKey{session: s.id, class: class}
			series := make([]SeriesPoint, 0, len(order[key])+1)
			if anchor, ok := anchors[key]; ok {
				series = append(series, SeriesPoint{Tick: w.lo, Value: anchor})
			}
			for _, tick := range order[key] {
				value := buckets[key][tick]
				if n := len(series); n > 0 && series[n-1].Tick == tick {
					series[n-1].Value = value
					continue
				}
				series = append(series, SeriesPoint{Tick: tick, Value: value})
			}
			out = append(out, FleetSeries{
				SessionID: s.id,
				CityID:    s.city,
				Class:     class,
				Points:    series,
			})
		}
	}
	return out, nil
}
