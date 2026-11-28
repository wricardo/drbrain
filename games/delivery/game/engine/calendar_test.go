package engine

import (
	"math"
	"testing"
)

func calendarTestWorld() *World {
	return &World{
		calendarCfg: &CalendarConfig{
			DayTicks: 100,
			DemandCurve: [][2]float64{
				{0, 0.5}, {0.25, 1}, {0.5, 3}, {0.75, 1}, {1, 0.5},
			},
		},
		unlocked: map[Mechanic]bool{MechCalendar: true},
	}
}

func TestCalendarInterpolationAndDays(t *testing.T) {
	w := calendarTestWorld()
	for _, tt := range []struct {
		tick       int64
		day        int
		time, mult float64
		peak       bool
	}{
		{0, 0, 0, 0.5, false},
		{10, 0, 0.1, 0.7, false},
		{25, 0, 0.25, 1, false},
		{37, 0, 0.37, 1.96, false},
		{38, 0, 0.38, 2.04, true},
		{50, 0, 0.5, 3, true},
		{75, 0, 0.75, 1, false},
		{99, 0, 0.99, 0.52, false},
		{100, 1, 0, 0.5, false},
		{225, 2, 0.25, 1, false},
	} {
		w.Tick = tt.tick
		if w.Day() != tt.day || w.TimeOfDay() != tt.time {
			t.Errorf("tick %d: day/time = %d/%g, want %d/%g", tt.tick, w.Day(), w.TimeOfDay(), tt.day, tt.time)
		}
		if got := w.DemandMultiplier(); math.Abs(got-tt.mult) > 1e-12 {
			t.Errorf("tick %d: multiplier = %g, want %g", tt.tick, got, tt.mult)
		}
		if got := w.IsPeak(); got != tt.peak {
			t.Errorf("tick %d: peak = %t, want %t", tt.tick, got, tt.peak)
		}
	}
	w.calendarCfg.PeakThreshold = 3
	w.Tick = 50
	if !w.IsPeak() {
		t.Fatal("threshold equality must count as peak")
	}
}

func TestCalendarDisabledUntilConfiguredAndUnlocked(t *testing.T) {
	w := calendarTestWorld()
	w.Tick = 138
	w.unlocked = map[Mechanic]bool{}
	assertNeutral := func(configured bool) {
		t.Helper()
		if w.CalendarEnabled() || w.Day() != 0 || w.TimeOfDay() != 0 || w.IsPeak() {
			t.Fatalf("configured=%t: disabled calendar exposed active state", configured)
		}
		if w.DemandMultiplier() != 1 || w.NextPeakTick() != -1 || w.CalendarCurve() != nil {
			t.Fatalf("configured=%t: disabled calendar did not return neutral values", configured)
		}
	}
	assertNeutral(true)
	w.calendarCfg = nil
	grant(w, MechCalendar)
	assertNeutral(false)
	w = calendarTestWorld()
	if !w.CalendarEnabled() || len(w.CalendarCurve()) != 5 {
		t.Fatal("configured, unlocked calendar must expose its curve")
	}
	w.unlocked = map[Mechanic]bool{}
	if w.CalendarEnabled() {
		t.Fatal("configured but locked calendar exposed its curve")
	}
}

func TestCalendarNextPeakFindsInterpolatedCrossingsAndWrap(t *testing.T) {
	w := calendarTestWorld()
	for _, tt := range []struct{ tick, want int64 }{
		{0, 38}, {37, 38}, {38, 138}, {50, 138}, {62, 138}, {99, 138}, {100, 138},
	} {
		w.Tick = tt.tick
		if got := w.NextPeakTick(); got != tt.want {
			t.Errorf("tick %d: next peak = %d, want %d", tt.tick, got, tt.want)
		}
	}
	w.calendarCfg.PeakThreshold = 4
	if got := w.NextPeakTick(); got != -1 {
		t.Errorf("curve below threshold: next peak = %d, want -1", got)
	}
	w.calendarCfg.PeakThreshold = 3
	w.Tick = 49
	if got := w.NextPeakTick(); got != 50 {
		t.Errorf("one-tick peak = %d, want 50", got)
	}
	w.Tick = 50
	if got := w.NextPeakTick(); got != 150 {
		t.Errorf("next one-tick peak = %d, want 150", got)
	}
}

func TestCalendarNextPeakMatchesDiscreteSamples(t *testing.T) {
	curves := [][][2]float64{
		{{0, 0.5}, {0.3, 3}, {0.31, 0.5}, {1, 0.5}},
		{{0, 3}, {0.3, 0.5}, {0.7, 0.5}, {1, 3}},
		{{0, 0.5}, {0.2, 2}, {0.4, 2}, {0.6, 0.5}, {0.8, 3}, {1, 0.5}},
		{{0, 3}, {1, 3}},
		{{0, 0.5}, {1, 0.5}},
		{{0, 0.5}, {0.301, 3}, {0.302, 0.5}, {1, 0.5}},
	}
	for _, curve := range curves {
		for dayTicks := int64(1); dayTicks <= 40; dayTicks++ {
			w := &World{
				calendarCfg: &CalendarConfig{DayTicks: dayTicks, DemandCurve: curve},
				unlocked:    map[Mechanic]bool{MechCalendar: true},
			}
			allPeak := true
			for tick := int64(0); tick < dayTicks; tick++ {
				if calendarMultiplier(w.calendarCfg, tick) < 2 {
					allPeak = false
					break
				}
			}
			for tick := int64(0); tick < 2*dayTicks; tick++ {
				w.Tick = tick
				want := int64(-1)
				for next := tick + 1; next <= tick+dayTicks; next++ {
					if calendarMultiplier(w.calendarCfg, next%dayTicks) >= 2 &&
						calendarMultiplier(w.calendarCfg, (next-1)%dayTicks) < 2 {
						want = next
						break
					}
				}
				if allPeak {
					want = tick + dayTicks - tick%dayTicks
				}
				if got := w.NextPeakTick(); got != want {
					t.Fatalf("day_ticks=%d tick=%d curve=%v: next peak = %d, want %d", dayTicks, tick, curve, got, want)
				}
			}
		}
	}
}

func TestCalendarNextPeakDoesNotOverflow(t *testing.T) {
	w := calendarTestWorld()
	w.Tick = 1<<63 - 1
	if got := w.NextPeakTick(); got != -1 {
		t.Fatalf("next peak beyond int64 = %d, want -1", got)
	}
}

func TestCalendarLongDayKeepsTimeBelowOne(t *testing.T) {
	w := &World{
		Tick: 1<<63 - 2,
		calendarCfg: &CalendarConfig{
			DayTicks:    1<<63 - 1,
			DemandCurve: [][2]float64{{0, 3}, {1, 3}},
		},
		unlocked: map[Mechanic]bool{MechCalendar: true},
	}
	if got := w.TimeOfDay(); got < 0 || got >= 1 {
		t.Fatalf("time of day = %g, want [0, 1)", got)
	}
	if got := w.NextPeakTick(); got != 1<<63-1 {
		t.Fatalf("always-peak next day = %d, want MaxInt64", got)
	}
}
