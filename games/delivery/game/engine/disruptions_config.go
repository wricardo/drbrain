package engine

import (
	"fmt"
	"math"
)

// DisruptionsConfig defines the city's optional forecast shocks. Each
// window draws its expected event count from pressure.curves.disruption_rate.
// Missing kind blocks are disabled; configured kinds compete by weight.
type DisruptionsConfig struct {
	AnnounceLeadTicks int                       `json:"announce_lead_ticks"`
	WindowTicks       int                       `json:"window_ticks"`
	Closure           *ClosureDisruptionConfig  `json:"closure,omitempty"`
	Storm             *StormDisruptionConfig    `json:"storm,omitempty"`
	Outage            *OutageDisruptionConfig   `json:"outage,omitempty"`
	Festival          *FestivalDisruptionConfig `json:"festival,omitempty"`
	Strike            *StrikeDisruptionConfig   `json:"strike,omitempty"`
	missing           []string
}

// DisruptionKindConfig defines selection and the inclusive duration range.
type DisruptionKindConfig struct {
	Weight      float64 `json:"weight"`
	DurationMin int     `json:"duration_min"`
	DurationMax int     `json:"duration_max"`
	FromTier    int     `json:"from_tier"`
}

// ClosureDisruptionConfig configures forecast street works: a closure is a
// contiguous run of SegmentTiles walkable tiles inside one district (or the
// whole city), closed for DurationMin..DurationMax ticks. MaxConcurrent is the
// cap on concurrent reservations across the schedule; zero is uncapped, which
// makes the scheduler derive every window eagerly.
type ClosureDisruptionConfig struct {
	DisruptionKindConfig
	SegmentTiles int `json:"segment_tiles"`
	// MaxConcurrent caps chronological closure reservations; zero is uncapped.
	MaxConcurrent int `json:"max_concurrent"`
}

// StormDisruptionConfig configures a storm: while active it adds
// StormStepAdd battery to each step and multiplies drain by StormDrainMult,
// across the whole map when WholeMap is set and inside one district otherwise.
type StormDisruptionConfig struct {
	DisruptionKindConfig
	StormStepAdd   int     `json:"storm_step_add"`
	StormDrainMult float64 `json:"storm_drain_mult"`
	WholeMap       bool    `json:"whole_map"`
}

// OutageDisruptionConfig configures a charging outage: every charging tile
// inside the affected district reports ChargingOutageAt, so rate is 0 and a
// car there gains nothing. No extra knobs beyond the shared kind block.
type OutageDisruptionConfig struct{ DisruptionKindConfig }

// FestivalDisruptionConfig configures a demand festival: during the window,
// demand is multiplied by FestivalMult and the express-kind weight is raised
// by FestivalExpressAdd (an additive pressure-style boost).
type FestivalDisruptionConfig struct {
	DisruptionKindConfig
	FestivalMult       float64 `json:"festival_mult"`
	FestivalExpressAdd float64 `json:"festival_express_add"`
}

// StrikeDisruptionConfig configures a kitchen strike: the named kitchen stops
// preparing and handing over orders for the window. No extra knobs beyond the
// shared kind block.
type StrikeDisruptionConfig struct{ DisruptionKindConfig }

func cloneDisruptionsConfig(cfg *DisruptionsConfig) *DisruptionsConfig {
	if cfg == nil {
		return nil
	}
	copy := *cfg
	if cfg.Closure != nil {
		copy.Closure = new(*cfg.Closure)
	}
	if cfg.Storm != nil {
		copy.Storm = new(*cfg.Storm)
	}
	if cfg.Outage != nil {
		copy.Outage = new(*cfg.Outage)
	}
	if cfg.Festival != nil {
		copy.Festival = new(*cfg.Festival)
	}
	if cfg.Strike != nil {
		copy.Strike = new(*cfg.Strike)
	}
	return &copy
}

func (cfg *DisruptionsConfig) kind(kind DisruptionKind) *DisruptionKindConfig {
	switch kind {
	case DisruptionClosure:
		if cfg.Closure != nil {
			return &cfg.Closure.DisruptionKindConfig
		}
	case DisruptionStorm:
		if cfg.Storm != nil {
			return &cfg.Storm.DisruptionKindConfig
		}
	case DisruptionOutage:
		if cfg.Outage != nil {
			return &cfg.Outage.DisruptionKindConfig
		}
	case DisruptionFestival:
		if cfg.Festival != nil {
			return &cfg.Festival.DisruptionKindConfig
		}
	case DisruptionStrike:
		if cfg.Strike != nil {
			return &cfg.Strike.DisruptionKindConfig
		}
	}
	return nil
}

func validateDisruptionsConfig(city *CityConfig) []string {
	cfg := city.Disruptions
	if cfg == nil {
		return nil
	}
	var problems []string
	for _, field := range cfg.missing {
		problems = append(problems, "disruptions."+field+" is required (suggested: specify this knob explicitly)")
	}
	if cfg.WindowTicks <= 0 {
		problems = append(problems, "disruptions.window_ticks must be > 0 (suggested 600)")
	}
	if cfg.AnnounceLeadTicks < 0 {
		problems = append(problems, "disruptions.announce_lead_ticks must be >= 0 (suggested 60)")
	}
	count := 0
	for _, kind := range disruptionKinds {
		settings := cfg.kind(kind)
		if settings == nil {
			continue
		}
		count++
		path := "disruptions." + string(kind)
		if math.IsNaN(settings.Weight) || math.IsInf(settings.Weight, 0) || settings.Weight <= 0 {
			problems = append(problems, path+".weight must be finite and > 0 (suggested 1)")
		}
		if settings.DurationMin <= 0 {
			problems = append(problems, path+".duration_min must be > 0 (suggested 60)")
		}
		if settings.DurationMax < settings.DurationMin {
			problems = append(problems, fmt.Sprintf("%s.duration_max must be >= duration_min (suggested %d)", path, max(60, settings.DurationMin)))
		}
		if settings.FromTier < 0 {
			problems = append(problems, path+".from_tier must be >= 0 (suggested 9)")
		}
	}
	if count == 0 {
		problems = append(problems, "disruptions must configure at least one kind (suggested storm)")
	}
	if cfg.Closure != nil && cfg.Closure.SegmentTiles <= 0 {
		problems = append(problems, "disruptions.closure.segment_tiles must be > 0 (suggested 3)")
	}
	if cfg.Closure != nil && cfg.Closure.MaxConcurrent < 0 {
		problems = append(problems, "disruptions.closure.max_concurrent must be >= 0 (suggested 1; 0 means uncapped)")
	}
	if cfg.Storm != nil {
		if cfg.Storm.StormStepAdd < 0 {
			problems = append(problems, "disruptions.storm.storm_step_add must be >= 0 (suggested 1)")
		}
		if math.IsNaN(cfg.Storm.StormDrainMult) || math.IsInf(cfg.Storm.StormDrainMult, 0) || cfg.Storm.StormDrainMult < 1 {
			problems = append(problems, "disruptions.storm.storm_drain_mult must be finite and >= 1 (suggested 1.5)")
		}
	}
	if cfg.Festival != nil {
		if math.IsNaN(cfg.Festival.FestivalMult) || math.IsInf(cfg.Festival.FestivalMult, 0) || cfg.Festival.FestivalMult < 1 {
			problems = append(problems, "disruptions.festival.festival_mult must be finite and >= 1 (suggested 2)")
		}
		if math.IsNaN(cfg.Festival.FestivalExpressAdd) || math.IsInf(cfg.Festival.FestivalExpressAdd, 0) || cfg.Festival.FestivalExpressAdd < 0 {
			problems = append(problems, "disruptions.festival.festival_express_add must be finite and >= 0 (suggested 1)")
		}
	}
	return problems
}

// UnmarshalJSON records missing knobs for the loader. Required:
// announce_lead_ticks and window_ticks, plus, for every kind block that is
// present, weight/duration_min/duration_max/from_tier and that kind's own
// knobs. Absent kind blocks are simply disabled rather than an error.
func (cfg *DisruptionsConfig) UnmarshalJSON(raw []byte) error {
	type plain DisruptionsConfig
	var value plain
	missing, err := decodeRequiredConfig(raw, &value, "announce_lead_ticks", "window_ticks")
	if err != nil {
		return err
	}
	settings := DisruptionsConfig(value)
	for _, kind := range disruptionKinds {
		if settings.kind(kind) == nil {
			continue
		}
		prefix := string(kind) + "."
		required := []string{prefix + "weight", prefix + "duration_min", prefix + "duration_max", prefix + "from_tier"}
		switch kind {
		case DisruptionClosure:
			required = append(required, prefix+"segment_tiles", prefix+"max_concurrent")
		case DisruptionStorm:
			required = append(required, prefix+"storm_step_add", prefix+"storm_drain_mult", prefix+"whole_map")
		case DisruptionFestival:
			required = append(required, prefix+"festival_mult", prefix+"festival_express_add")
		}
		extra, err := decodeRequiredConfig(raw, &value, required...)
		if err != nil {
			return err
		}
		missing = append(missing, extra...)
	}
	*cfg = DisruptionsConfig(value)
	cfg.missing = missing
	return nil
}
