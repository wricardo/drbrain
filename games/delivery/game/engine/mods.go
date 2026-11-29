package engine

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

// Vehicle modifications.
//
// A mod is a per-car purchase that changes the car's effective class: the copy
// of CarClassConfig every rule already reads (the mover, the router, the
// economy, charging). That is the whole trick — no rule needed a new branch,
// because none of them ask the catalogue, they ask the car.
//
// Every mod trades one thing for another: a cargo rack costs a battery unit per
// step and gives up bike lanes, a bigger battery eats hold space, a fast-charge
// port makes each top-up dearer. A mod with no cost would be a free upgrade and
// remove the decision it exists to create.
//
// Fitting costs money and lowers what a sale banks, and removing costs money
// without refunding the purchase: a fitted mod is a sunk cost. Mods are saved
// as ids on the car and re-derived from the city config on load, so a rebalance
// applies to a running save exactly as it does to a new one.

// VehicleModsConfig is the optional city block that prices modifications.
// Absent means the city sells none and the mechanic unlocks nothing.
type VehicleModsConfig struct {
	// Mods is the catalogue, keyed by mod id: the id reaches GraphQL, saves and
	// the cash-ledger memo.
	Mods map[string]VehicleModConfig `json:"mods"`
}

// VehicleModConfig is one purchasable modification.
type VehicleModConfig struct {
	// Name and Description are display text; nothing keys off them.
	Name        string `json:"name"`
	Description string `json:"description"`

	// Price is the base cost in dollars before the pressure cost multiplier,
	// like every other purchase. Zero gives the mod away, which a tutorial city
	// may want.
	Price int `json:"price"`

	// RemovalPrice is what taking the mod off costs; zero removes it free.
	// Removing never refunds the purchase price.
	RemovalPrice int `json:"removal_price"`

	// Classes restricts the mod to vehicles it fits. Empty means every class.
	// An unknown class here is a load error, not a silent no-op.
	Classes []string `json:"classes,omitempty"`

	// Excludes names mods this one cannot be fitted with. Checked both ways.
	Excludes []string `json:"excludes,omitempty"`

	// ResalePenaltyShare is the share of the car's sale value the fitted mod
	// costs. 0.1 is a ten-percent cut while it stays fitted.
	ResalePenaltyShare float64 `json:"resale_penalty_share"`

	// Effects are the stat changes applied in list order as the mod is fitted.
	Effects VehicleModEffects `json:"effects"`
}

// VehicleModEffects are the typed stat deltas one mod applies.
//
// Percentages are whole integers so a config is exact in JSON and identical on
// every load. Derived stats round to the nearest unit and are floored at one
// where a zero would break a rule: a car with no hold or no battery is a bug,
// not a trade-off.
type VehicleModEffects struct {
	// CapacityPct and MaxBatteryPct are percent deltas: 50 grows by half,
	// -25 shrinks by a quarter.
	CapacityPct   int `json:"capacity_pct,omitempty"`
	MaxBatteryPct int `json:"max_battery_pct,omitempty"`
	// StepCostDelta is whole battery units added to the class's step cost.
	StepCostDelta int `json:"step_cost_delta,omitempty"`
	// WagePct and MaintenancePct change the daily operating costs; AgingStepsPct
	// changes the mileage interval that raises maintenance (negative wears
	// faster).
	WagePct        int `json:"wage_pct,omitempty"`
	MaintenancePct int `json:"maintenance_pct,omitempty"`
	AgingStepsPct  int `json:"aging_steps_pct,omitempty"`
	// ChargeRatePct and ChargePricePct change what charging this car delivers
	// and bills per tick.
	ChargeRatePct  int `json:"charge_rate_pct,omitempty"`
	ChargePricePct int `json:"charge_price_pct,omitempty"`
	// NoGroundSurcharge removes the city's ground surcharge for this car.
	NoGroundSurcharge bool `json:"no_ground_surcharge,omitempty"`
	// LaneAccess overrides the class's bike-lane access. A pointer because
	// "force it off" and "leave it alone" are different answers.
	LaneAccess *bool `json:"lane_access,omitempty"`
	// MixedCold lets cold cargo travel with other orders, relaxing the
	// empty-hold rule the cold chain otherwise enforces.
	MixedCold bool `json:"mixed_cold,omitempty"`
	// RestrictedTerrainRemove lifts a class restriction ("ground" on a truck);
	// RestrictedTerrainAdd imposes one.
	RestrictedTerrainRemove []string `json:"restricted_terrain_remove,omitempty"`
	RestrictedTerrainAdd    []string `json:"restricted_terrain_add,omitempty"`
}

// VehicleModInfo is one catalogue row as the API shows it.
type VehicleModInfo struct {
	Mod         string
	Name        string
	Description string
	// Price is what fitting costs right now, pressure multiplier included.
	Price int
	// RemovalPrice is what taking it off costs right now.
	RemovalPrice int
	// Classes is the allowed class list; empty means every class.
	Classes  []string
	Excludes []string
	// Effects are display lines such as "+50% battery capacity" and
	// "-25% hold size", so benefit and drawback are shown together.
	Effects []string
}

// VehicleModPreview is a quote and the exact refusal FitMod would return.
type VehicleModPreview struct {
	Mod     string
	Price   int
	Valid   bool
	Reason  string
	Effects []string
	// ResaleAfter is what a sale would bank with this mod fitted.
	ResaleAfter int
	// Capacity, MaxBattery and StepCost are the stat line after the fit.
	Capacity   int
	MaxBattery int
	StepCost   int
}

// modCatalogue is the copy of the city's catalogue held for this world, so a
// running world never reads back from the CityConfig.
type modCatalogue struct {
	mods map[string]VehicleModConfig
}

func (c modCatalogue) lookup(id string) (VehicleModConfig, bool) {
	m, ok := c.mods[id]
	return m, ok
}

func (c modCatalogue) enabled() bool { return len(c.mods) > 0 }

// modsEnabled requires both the unlock and a priced catalogue: an unlocked
// mechanic over an empty catalogue would advertise a menu with nothing on it.
func (w *World) modsEnabled() bool {
	return w.mods.enabled() && w.Unlocked(MechVehicleMods)
}

// modPrice is the fitted price at current pressure. Mods are purchases, so the
// city's cost multiplier applies exactly as it does to cars and builds.
func (w *World) modPrice(mod string) (int, bool) {
	cfg, ok := w.mods.lookup(mod)
	if !ok {
		return 0, false
	}
	return int(math.Ceil(float64(cfg.Price) * w.CostMultiplier())), true
}

func (w *World) modRemovalPrice(mod string) (int, bool) {
	cfg, ok := w.mods.lookup(mod)
	if !ok {
		return 0, false
	}
	return int(math.Ceil(float64(cfg.RemovalPrice) * w.CostMultiplier())), true
}

// VehicleModCatalog lists the catalogue in id order with prices scaled for the
// current pressure, so a client shows what the server would charge.
func (w *World) VehicleModCatalog() []VehicleModInfo {
	if !w.modsEnabled() {
		return nil
	}
	out := make([]VehicleModInfo, 0, len(w.mods.mods))
	for id, cfg := range w.mods.mods {
		price, _ := w.modPrice(id)
		removal, _ := w.modRemovalPrice(id)
		out = append(out, VehicleModInfo{
			Mod: id, Name: cfg.Name, Description: cfg.Description,
			Price: price, RemovalPrice: removal,
			Classes:  append([]string(nil), cfg.Classes...),
			Excludes: append([]string(nil), cfg.Excludes...),
			Effects:  modEffectLines(cfg.Effects),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mod < out[j].Mod })
	return out
}

// effectiveClass derives a car's stats from its base class and fitted mods.
//
// Mods apply in fitted order (the saved order), so two capacity mods compose
// deterministically and a save replays to exactly the class it was written
// with. An unknown mod id is ignored: a save written before a catalogue entry
// was retired must still load, and ignoring it cannot invent a stat.
func (w *World) effectiveClass(className string, mods []string) CarClassConfig {
	base, ok := w.carClasses[className]
	if !ok {
		// A car whose class left the catalogue keeps what it had; there is
		// nothing to re-derive from.
		return CarClassConfig{}
	}
	class := base
	class.RestrictedTerrain = append([]string(nil), base.RestrictedTerrain...)
	class.PeakBannedDistricts = append([]string(nil), base.PeakBannedDistricts...)
	for _, id := range mods {
		cfg, ok := w.mods.lookup(id)
		if !ok {
			continue
		}
		applyModEffects(&class, cfg.Effects)
	}
	return class
}

// applyModEffects mutates the class copy in place. Floors live here, once,
// rather than at every reader.
func applyModEffects(class *CarClassConfig, e VehicleModEffects) {
	class.Capacity = max(1, pctAdjust(class.Capacity, e.CapacityPct))
	class.MaxBattery = max(1, pctAdjust(class.MaxBattery, e.MaxBatteryPct))
	class.StepCost = max(1, class.StepCost+e.StepCostDelta)
	class.WagePerDay = max(0, pctAdjust(class.WagePerDay, e.WagePct))
	class.MaintenancePerDay = max(0, pctAdjust(class.MaintenancePerDay, e.MaintenancePct))
	class.AgingSteps = max(1, pctAdjust(class.AgingSteps, e.AgingStepsPct))
	class.ChargeRatePct += e.ChargeRatePct
	class.ChargePricePct += e.ChargePricePct
	if e.NoGroundSurcharge {
		class.NoGroundSurcharge = true
	}
	if e.LaneAccess != nil {
		class.LaneAccess = *e.LaneAccess
	}
	if e.MixedCold {
		class.MixedCold = true
	}
	for _, terrain := range e.RestrictedTerrainRemove {
		if i := slices.Index(class.RestrictedTerrain, terrain); i >= 0 {
			class.RestrictedTerrain = append(class.RestrictedTerrain[:i], class.RestrictedTerrain[i+1:]...)
		}
	}
	for _, terrain := range e.RestrictedTerrainAdd {
		if !slices.Contains(class.RestrictedTerrain, terrain) {
			class.RestrictedTerrain = append(class.RestrictedTerrain, terrain)
		}
	}
}

// pctAdjust applies a whole-percent delta, rounding halves away from zero so a
// -25% cut of 10 is 8 rather than the surprise 7.
func pctAdjust(v, pct int) int {
	if pct == 0 {
		return v
	}
	return int(math.Round(float64(v) * (1 + float64(pct)/100)))
}

// classGroundExtra is the city's ground surcharge as this class pays it. A car
// with off-road tyres pays none, which is why the surcharge is asked per class
// instead of read off the City at every call site.
func (w *World) classGroundExtra(class CarClassConfig) int {
	if class.NoGroundSurcharge {
		return 0
	}
	return w.City.GroundExtraStepCost
}

// modEffectLines renders the effects for a client, benefit and drawback alike,
// so a player sees the trade before paying for it.
func modEffectLines(e VehicleModEffects) []string {
	var out []string
	pct := func(v int, label string) {
		if v != 0 {
			out = append(out, fmt.Sprintf("%+d%% %s", v, label))
		}
	}
	pct(e.MaxBatteryPct, "battery capacity")
	pct(e.CapacityPct, "hold size")
	pct(e.WagePct, "driver wage")
	pct(e.MaintenancePct, "maintenance")
	pct(e.AgingStepsPct, "mileage interval")
	pct(e.ChargeRatePct, "charge rate")
	pct(e.ChargePricePct, "charge price")
	if e.StepCostDelta != 0 {
		out = append(out, fmt.Sprintf("%+d battery per step", e.StepCostDelta))
	}
	if e.NoGroundSurcharge {
		out = append(out, "no ground battery surcharge")
	}
	if e.LaneAccess != nil {
		if *e.LaneAccess {
			out = append(out, "may use bike lanes")
		} else {
			out = append(out, "cannot use bike lanes")
		}
	}
	if e.MixedCold {
		out = append(out, "cold cargo may share the hold")
	}
	for _, terrain := range e.RestrictedTerrainRemove {
		out = append(out, "allows "+terrain+" terrain")
	}
	for _, terrain := range e.RestrictedTerrainAdd {
		out = append(out, "bans "+terrain+" terrain")
	}
	return out
}

// modAllowsClass reports whether the mod fits a car class. Empty means every
// class.
func modAllowsClass(cfg VehicleModConfig, class string) bool {
	return len(cfg.Classes) == 0 || slices.Contains(cfg.Classes, class)
}

// ModQuote prices fitting mod on carID without changing anything. Every refusal
// FitMod would give comes back as Valid=false with the reason.
func (w *World) ModQuote(carID, mod string) (VehicleModPreview, error) {
	car, ok := w.Car(carID)
	if !ok {
		return VehicleModPreview{}, fmt.Errorf("%w %q", ErrNoCar, carID)
	}
	preview := w.checkMod(car, mod)
	return preview, nil
}

// checkMod is every refusal FitMod can give, before anything changes.
func (w *World) checkMod(car *Car, mod string) VehicleModPreview {
	cfg, known := w.mods.lookup(mod)
	preview := VehicleModPreview{Mod: mod}
	if price, ok := w.modPrice(mod); ok {
		preview.Price = price
	}
	if known {
		preview.Effects = modEffectLines(cfg.Effects)
	}
	refuse := func(err error) VehicleModPreview {
		preview.Valid, preview.Reason = false, err.Error()
		return preview
	}
	if err := w.guard(); err != nil {
		return refuse(err)
	}
	if !w.modsEnabled() {
		return refuse(errLocked("vehicle modifications"))
	}
	if !known {
		return refuse(fmt.Errorf("unknown vehicle mod %q", mod))
	}
	if !modAllowsClass(cfg, car.ClassName) {
		return refuse(fmt.Errorf("%s cannot take %s", car.ClassName, mod))
	}
	if slices.Contains(car.Mods, mod) {
		return refuse(fmt.Errorf("%s already has %s", car.Name, mod))
	}
	for _, other := range car.Mods {
		otherCfg, ok := w.mods.lookup(other)
		if !ok {
			continue
		}
		if slices.Contains(otherCfg.Excludes, mod) || slices.Contains(cfg.Excludes, other) {
			return refuse(fmt.Errorf("%s conflicts with %s already fitted", mod, other))
		}
	}
	// Fitting happens in the workshop: parked at a depot with an empty hold, so
	// a mod cannot be swapped mid-route to squeeze a delivery.
	if !w.Parked(car) {
		return refuse(fmt.Errorf("%s must be parked at a depot to be modified", car.Name))
	}
	if len(car.Cargo) > 0 {
		return refuse(fmt.Errorf("%s is carrying cargo; deliver it before modifying", car.Name))
	}
	next := w.effectiveClass(car.ClassName, append(append([]string(nil), car.Mods...), mod))
	preview.Capacity, preview.MaxBattery, preview.StepCost = next.Capacity, next.MaxBattery, next.StepCost
	preview.ResaleAfter = w.carSaleValueWithMods(car, append(append([]string(nil), car.Mods...), mod))
	if !w.canSpend(preview.Price) {
		return refuse(fmt.Errorf("%s costs $%d, you have $%d", mod, preview.Price, w.Ledger.Money))
	}
	preview.Valid = true
	return preview
}

// FitMod buys one modification for one car. The stats are always re-derived
// from the base class, so fitting is a function of (class, fitted mods) rather
// than an accumulation of previous applications.
func (w *World) FitMod(carID, mod string) error {
	car, ok := w.Car(carID)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoCar, carID)
	}
	preview := w.checkMod(car, mod)
	if !preview.Valid {
		return fmt.Errorf("%s", preview.Reason)
	}
	car.Mods = append(car.Mods, mod)
	car.Class = w.effectiveClass(car.ClassName, car.Mods)
	car.Battery = min(car.Battery, car.Class.MaxBattery)
	w.recordCash(CashVehicleMod, -preview.Price, car, "", "fitted "+mod+" to "+car.Name)
	w.emit(EventModFitted, car, fmt.Sprintf("fitted %s to %s for $%d", mod, car.Name, preview.Price))
	return nil
}

// RemoveMod takes a modification off, charging its removal price and returning
// the car to the stats of its remaining mods. No purchase money comes back.
func (w *World) RemoveMod(carID, mod string) error {
	if err := w.guard(); err != nil {
		return err
	}
	car, ok := w.Car(carID)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoCar, carID)
	}
	if !w.modsEnabled() {
		return errLocked("vehicle modifications")
	}
	if !slices.Contains(car.Mods, mod) {
		return fmt.Errorf("%s does not have %s", car.Name, mod)
	}
	if !w.Parked(car) {
		return fmt.Errorf("%s must be parked at a depot to be modified", car.Name)
	}
	if len(car.Cargo) > 0 {
		return fmt.Errorf("%s is carrying cargo; deliver it before modifying", car.Name)
	}
	price, _ := w.modRemovalPrice(mod)
	if !w.canSpend(price) {
		return fmt.Errorf("removing %s costs $%d, you have $%d", mod, price, w.Ledger.Money)
	}
	kept := make([]string, 0, len(car.Mods))
	for _, fitted := range car.Mods {
		if fitted != mod {
			kept = append(kept, fitted)
		}
	}
	car.Mods = kept
	car.Class = w.effectiveClass(car.ClassName, car.Mods)
	// A smaller battery cannot hold the charge it had: the surplus is lost, not
	// banked, exactly as it would be if the pack were physically swapped.
	car.Battery = min(car.Battery, car.Class.MaxBattery)
	if price > 0 {
		w.recordCash(CashVehicleMod, -price, car, "", "removed "+mod+" from "+car.Name)
	}
	w.emit(EventModRemoved, car, fmt.Sprintf("removed %s from %s", mod, car.Name))
	return nil
}

// modResalePenalty is the share of a sale the fitted mods cost, capped below 1
// so a heavily modified car is still worth something.
func (w *World) modResalePenalty(car *Car) float64 {
	penalty := 0.0
	for _, id := range car.Mods {
		if cfg, ok := w.mods.lookup(id); ok {
			penalty += cfg.ResalePenaltyShare
		}
	}
	return min(penalty, 0.9)
}

// carSaleValueWithMods prices a sale for a hypothetical fitted set, so a quote
// can show the resale cost before the player pays for the fit.
func (w *World) carSaleValueWithMods(car *Car, mods []string) int {
	probe := *car
	probe.Mods = mods
	return w.CarSaleValue(&probe)
}
