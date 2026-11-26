package engine

import (
	"fmt"
	"sort"
)

// districtHidden reports whether every tile of a district is still hidden.
func (w *World) districtHidden(d District) bool {
	for _, r := range d.Rects {
		for y := r[1]; y <= r[3]; y++ {
			for x := r[0]; x <= r[2]; x++ {
				if !w.City.InBounds(Position{x, y}) {
					continue
				}
				if !w.City.Hidden[y][x] {
					return false
				}
			}
		}
	}
	return true
}

// kitchenByID and customerByID resolve entity ids, used by deadline refreshes.
func (w *World) kitchenByID(id string) (Kitchen, bool) {
	for _, k := range w.City.Kitchens {
		if k.ID == id {
			return k, true
		}
	}
	return Kitchen{}, false
}

func (w *World) customerByID(id string) (Customer, bool) {
	for _, c := range w.City.Customers {
		if c.ID == id {
			return c, true
		}
	}
	return Customer{}, false
}

// CarClassCatalog describes every vehicle archetype with its per-session
// availability, ordered cheapest first so a client renders a stable list.
//
// Prices live in the city file, so the UI must read them from here rather than
// hardcode them: a stale client would otherwise quote a cost the server does
// not charge.
func (w *World) CarClassCatalog() []CarClassInfo {
	out := make([]CarClassInfo, 0, len(w.carClasses))
	for name, cc := range w.carClasses {
		out = append(out, CarClassInfo{
			Class:      name,
			Price:      cc.Price,
			Capacity:   cc.Capacity,
			MaxBattery: cc.MaxBattery,
			StepCost:   cc.StepCost,
			Unlocked:   w.BuyCarClass(name) == nil,
			Affordable: w.Ledger.Money >= cc.Price,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Price != out[j].Price {
			return out[i].Price < out[j].Price
		}
		return out[i].Class < out[j].Class
	})
	return out
}

// CarClassInfo is one entry of the purchasable catalogue. Unlocked and
// Affordable are independent answers: a locked class can still be affordable,
// and an unlocked class can be too expensive.
type CarClassInfo struct {
	// Class is the catalogue key that BuyCar and grant_car_class use.
	Class string
	// Price is the purchase price in dollars.
	Price int
	// Capacity is the cargo hold in boxes, not orders.
	Capacity int
	// MaxBattery is a full charge in battery units.
	MaxBattery int
	// StepCost is the battery spent entering a road tile; ground adds
	// City.GroundExtraStepCost.
	StepCost int
	// Unlocked is the grant rule: true when the class declares no
	// requires_grant lock, or a tier has licensed it. It says nothing
	// about the balance.
	Unlocked bool
	// Affordable is Money >= Price when the catalogue was built. It ignores
	// the grant lock, so a caller needs both flags to enable a purchase.
	Affordable bool
}

// BuyCarClass checks whether class is available to buy, without spending
// money. It returns nil when the class exists and its requires_grant lock has
// been satisfied by a tier; unknown or still-locked classes return an
// error naming them. Affordability is not checked here (see
// CarClassInfo.Affordable); BuyCar is the call that charges the price.
//
// The rule is stated by the map, not inferred: a class is locked only when it
// declares requires_grant and no tier has licensed it yet. Inferring
// the lock from Price was the previous rule, and it silently produced dead
// content — priced classes that nothing could ever unlock.
func (w *World) BuyCarClass(class string) error {
	if err := w.guard(); err != nil {
		return err
	}
	cc, ok := w.carClasses[class]
	if !ok {
		return fmt.Errorf("unknown car class %q", class)
	}
	if !cc.RequiresGrant {
		return nil
	}
	if w.buyableClasses[class] {
		return nil
	}
	return fmt.Errorf("car class %q is not unlocked yet", class)
}
