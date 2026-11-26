package engine

import "math"

// CalendarEnabled reports whether this city has unlocked its daily demand curve.
func (w *World) CalendarEnabled() bool {
	return w.calendarCfg != nil && w.Unlocked(MechCalendar)
}

// Day is the zero-based simulation day, or zero before the calendar unlocks.
func (w *World) Day() int {
	if !w.CalendarEnabled() {
		return 0
	}
	return int(w.Tick / w.calendarCfg.DayTicks)
}

// TimeOfDay is the elapsed fraction of the current day in [0, 1).
func (w *World) TimeOfDay() float64 {
	if !w.CalendarEnabled() {
		return 0
	}
	return calendarDayFraction(w.Tick%w.calendarCfg.DayTicks, w.calendarCfg.DayTicks)
}

func calendarDayFraction(tick, dayTicks int64) float64 {
	fraction := float64(tick) / float64(dayTicks)
	if fraction >= 1 {
		return math.Nextafter(1, 0)
	}
	return fraction
}

// CalendarCurve returns the configured curve while unlocked. The returned slice
// belongs to the world and must not be modified.
func (w *World) CalendarCurve() [][2]float64 {
	if !w.CalendarEnabled() {
		return nil
	}
	return w.calendarCfg.DemandCurve
}

// DemandMultiplier linearly interpolates the daily curve; locked calendars do
// not change demand.
func (w *World) DemandMultiplier() float64 {
	if !w.CalendarEnabled() {
		return 1
	}
	return calendarMultiplier(w.calendarCfg, w.Tick%w.calendarCfg.DayTicks)
}

func calendarMultiplier(cfg *CalendarConfig, tick int64) float64 {
	x := calendarDayFraction(tick, cfg.DayTicks)
	for i := 1; i < len(cfg.DemandCurve); i++ {
		if x <= cfg.DemandCurve[i][0] {
			return calendarInterpolate(cfg.DemandCurve[i-1], cfg.DemandCurve[i], x)
		}
	}
	return cfg.DemandCurve[len(cfg.DemandCurve)-1][1]
}

func calendarInterpolate(a, b [2]float64, x float64) float64 {
	if x == a[0] {
		return a[1]
	}
	if x == b[0] {
		return b[1]
	}
	return a[1] + (b[1]-a[1])*(x-a[0])/(b[0]-a[0])
}

func calendarPeakThreshold(cfg *CalendarConfig) float64 {
	if cfg.PeakThreshold == 0 {
		return 2
	}
	return cfg.PeakThreshold
}

// IsPeak classifies the current tick, including a threshold crossing between
// authored curve points.
func (w *World) IsPeak() bool {
	if !w.CalendarEnabled() {
		return false
	}
	return calendarMultiplier(w.calendarCfg, w.Tick%w.calendarCfg.DayTicks) >= calendarPeakThreshold(w.calendarCfg)
}

// NextPeakTick is the next strictly future trough-to-peak entry tick. An
// always-peak day starts its next cycle at the next day boundary; a locked
// calendar or a curve with no discrete peak sample returns -1.
func (w *World) NextPeakTick() int64 {
	if !w.CalendarEnabled() {
		return -1
	}
	cfg := w.calendarCfg
	threshold := calendarPeakThreshold(cfg)
	dayTick := w.Tick % cfg.DayTicks
	best := int64(-1)
	peakTicks := int64(0)
	for i := 1; i < len(cfg.DemandCurve); i++ {
		a, b := cfg.DemandCurve[i-1], cfg.DemandCurve[i]
		lo := calendarFractionTick(cfg.DayTicks, a[0])
		hi := calendarFractionTick(cfg.DayTicks, b[0])
		// Each linear segment has one contiguous interval of peak samples.
		if a[1] <= b[1] {
			left, right := lo, hi
			for left < right {
				mid := left + (right-left)/2
				if calendarInterpolate(a, b, calendarDayFraction(mid, cfg.DayTicks)) >= threshold {
					right = mid
				} else {
					left = mid + 1
				}
			}
			lo = left
		} else {
			left, right := lo, hi
			for left < right {
				mid := left + (right-left)/2
				if calendarInterpolate(a, b, calendarDayFraction(mid, cfg.DayTicks)) < threshold {
					right = mid
				} else {
					left = mid + 1
				}
			}
			hi = left
		}
		if lo == hi {
			continue
		}
		peakTicks += hi - lo
		previous := lo - 1
		if previous < 0 {
			previous = cfg.DayTicks - 1
		}
		if calendarMultiplier(cfg, previous) >= threshold {
			continue
		}
		delta := lo - dayTick
		if delta <= 0 {
			delta += cfg.DayTicks
		}
		if best < 0 || delta < best {
			best = delta
		}
	}
	if peakTicks == cfg.DayTicks {
		best = cfg.DayTicks - dayTick
	}
	const maxTick = int64(1<<63 - 1)
	if best < 0 || w.Tick > maxTick-best {
		return -1
	}
	return w.Tick + best
}

// Search in integer tick space so fractional crossings and very long days do
// not move a peak by a tick through rounded float-to-integer conversion.
func calendarFractionTick(dayTicks int64, fraction float64) int64 {
	lo, hi := int64(0), dayTicks
	for lo < hi {
		mid := lo + (hi-lo)/2
		if calendarDayFraction(mid, dayTicks) >= fraction {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return lo
}
