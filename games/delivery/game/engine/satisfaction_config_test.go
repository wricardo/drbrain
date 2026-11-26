package engine

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestSatisfactionConfigRejectsInvalidFloats(t *testing.T) {
	for _, field := range []struct {
		name string
		ptr  func(*SatisfactionConfig) *float64
		bad  []float64
	}{
		{"start", func(s *SatisfactionConfig) *float64 { return &s.Start }, []float64{-1, 0, 100, 101}},
		{"on_time", func(s *SatisfactionConfig) *float64 { return &s.OnTime }, []float64{-1}},
		{"late", func(s *SatisfactionConfig) *float64 { return &s.Late }, []float64{1}},
		{"expired", func(s *SatisfactionConfig) *float64 { return &s.Expired }, []float64{1}},
		{"declined", func(s *SatisfactionConfig) *float64 { return &s.Declined }, []float64{1}},
		{"spoiled", func(s *SatisfactionConfig) *float64 { return &s.Spoiled }, []float64{1}},
		{"frequency_at_zero", func(s *SatisfactionConfig) *float64 { return &s.FrequencyAtZero }, []float64{-1, 0}},
		{"frequency_at_100", func(s *SatisfactionConfig) *float64 { return &s.FrequencyAt100 }, []float64{-1, 0}},
		{"tip_max", func(s *SatisfactionConfig) *float64 { return &s.TipMax }, []float64{-0.01, 1.01}},
		{"churn_below", func(s *SatisfactionConfig) *float64 { return &s.ChurnBelow }, []float64{-1, 60, 61}},
		{"return_satisfaction", func(s *SatisfactionConfig) *float64 { return &s.ReturnSatisfaction }, []float64{-1, 14, 101}},
	} {
		for _, bad := range append(field.bad, math.NaN(), math.Inf(1), math.Inf(-1)) {
			t.Run(fmt.Sprintf("%s/%g", field.name, bad), func(t *testing.T) {
				cfg := minimalCityConfig()
				cfg.Satisfaction = defaultSatisfactionConfig()
				*field.ptr(cfg.Satisfaction) = bad
				err := cfg.validate()
				if err == nil || !strings.Contains(err.Error(), "satisfaction."+field.name) || !strings.Contains(err.Error(), "suggested") {
					t.Fatalf("error = %v, want named path and suggested value", err)
				}
			})
		}
	}
}

func TestSatisfactionConfigRejectsInvalidIntegers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*SatisfactionConfig)
	}{
		{"drift_every_ticks/zero", func(s *SatisfactionConfig) { s.DriftEveryTicks = 0 }},
		{"drift_every_ticks/negative", func(s *SatisfactionConfig) { s.DriftEveryTicks = -1 }},
		{"churn_ticks/zero", func(s *SatisfactionConfig) { s.ChurnTicks = 0 }},
		{"churn_ticks/negative", func(s *SatisfactionConfig) { s.ChurnTicks = -1 }},
		{"win_back_price/negative", func(s *SatisfactionConfig) { s.WinBackPrice = -1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := minimalCityConfig()
			cfg.Satisfaction = defaultSatisfactionConfig()
			tc.change(cfg.Satisfaction)
			path := "satisfaction." + strings.SplitN(tc.name, "/", 2)[0]
			if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "suggested") {
				t.Fatalf("error = %v, want %s and suggested value", err, path)
			}
		})
	}
}

func TestSatisfactionConfigAcceptsExplicitBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*SatisfactionConfig)
	}{
		{"suggested", func(s *SatisfactionConfig) {}},
		{"zero deltas", func(s *SatisfactionConfig) { s.OnTime, s.Late, s.Expired, s.Declined, s.Spoiled = 0, 0, 0, 0, 0 }},
		{"no tips", func(s *SatisfactionConfig) { s.TipMax = 0 }},
		{"maximum tips", func(s *SatisfactionConfig) { s.TipMax = 1 }},
		{"no churn", func(s *SatisfactionConfig) { s.ChurnBelow = 0 }},
		{"zero return", func(s *SatisfactionConfig) { s.ChurnBelow, s.ReturnSatisfaction = 0, 0 }},
		{"return at threshold", func(s *SatisfactionConfig) { s.ReturnSatisfaction = s.ChurnBelow }},
		{"maximum return", func(s *SatisfactionConfig) { s.ReturnSatisfaction = 100 }},
		{"free win-back", func(s *SatisfactionConfig) { s.WinBackPrice = 0 }},
		{"one tick intervals", func(s *SatisfactionConfig) { s.DriftEveryTicks, s.ChurnTicks = 1, 1 }},
		{"small positive frequency factors", func(s *SatisfactionConfig) { s.FrequencyAtZero, s.FrequencyAt100 = 0.01, 0.01 }},
		{"start near zero", func(s *SatisfactionConfig) { s.Start, s.ChurnBelow = 0.01, 0 }},
		{"start near maximum", func(s *SatisfactionConfig) { s.Start = 99.99 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := minimalCityConfig()
			cfg.Satisfaction = defaultSatisfactionConfig()
			tc.change(cfg.Satisfaction)
			if err := cfg.validate(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSatisfactionConfigRemainsOptIn(t *testing.T) {
	cfg := completeConfig(&CityConfig{})
	if cfg.Satisfaction != nil {
		t.Fatal("completeConfig enabled customer satisfaction")
	}
	cfg.Satisfaction = &SatisfactionConfig{}
	completeConfig(cfg)
	if *cfg.Satisfaction != (SatisfactionConfig{}) {
		t.Fatal("completeConfig overwrote explicit satisfaction settings")
	}
}
