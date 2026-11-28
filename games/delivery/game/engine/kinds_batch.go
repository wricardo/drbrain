package engine

import (
	"fmt"
	"slices"
	"strings"
)

func (w *World) spawnBatchFor(first Customer, kitchen Kitchen, item string, quantity int) bool {
	if !w.Unlocked(MechBatch) {
		return false
	}
	cfg := w.orderKindsCfg[KindBatch]
	eligible := w.eligibleCustomers()
	candidates := eligible[:0]
	for _, cu := range eligible {
		if cu.ID != first.ID && slices.Contains(cu.Demands, item) && w.kindEligible(KindBatch, cfg, cu) && w.routeDistance(kitchen.Pos, cu.Pos) >= 0 {
			candidates = append(candidates, cu)
		}
	}
	if len(candidates)+1 < cfg.DropsMin {
		return false
	}
	n := RollRange(w.Seed, w.Tick, "batch-drops:"+first.ID, cfg.DropsMin, min(cfg.DropsMax, len(candidates)+1))
	members := make([]Customer, 1, n)
	members[0] = first
	for len(members) < n {
		i := Roll(w.Seed, w.Tick, fmt.Sprintf("batch-customer:%s:%d", first.ID, len(members)), len(candidates))
		members = append(members, candidates[i])
		copy(candidates[i:], candidates[i+1:])
		candidates = candidates[:len(candidates)-1]
	}
	batchID := fmt.Sprintf("batch_%d", w.orderSeq+1)
	upper := cfg.MaxSize
	if cfg.SizeByP != nil {
		upper = max(cfg.MinSize, min(upper, int(cfg.SizeByP.At(w.Pressure()))))
	}
	for i, cu := range members {
		if i > 0 {
			quantity = RollRange(w.Seed, w.Tick, "quantity-size:"+cu.ID, cfg.MinSize, upper)
		}
		w.orderSeq++
		o := &Order{
			ID: fmt.Sprintf("ord_%d", w.orderSeq), Item: item, Kind: KindBatch,
			KitchenID: kitchen.ID, CustomerID: cu.ID, Quantity: quantity,
			CreatedTick: w.Tick, Penalty: w.penaltyFor(item), State: OrderPending, BatchID: batchID,
			BatchBonusShare: cfg.BonusShare,
		}
		w.Orders = append(w.Orders, o)
		(batchKindRules{}).onSpawn(w, o, kitchen, cu)
		w.Ledger.OrdersSpawned++
		w.advanceCooldown(cu, item)
	}
	w.spawn.LastSpawnTick = w.Tick
	w.spawn.HasSpawned = true
	return true
}

// checkBatchAssign is every refusal assignBatch can give, without changing
// anything, so a quote and the assignment cannot disagree.
func (w *World) checkBatchAssign(selected *Order, car *Car) error {
	if err := w.requireMechanic(MechBatch, "batch"); err != nil {
		return err
	}
	if selected.State.Terminal() || selected.State == OrderPickedUp {
		return fmt.Errorf("order %q is already %s", selected.ID, selected.State)
	}
	additional := 0
	for _, o := range w.Orders {
		if o.BatchID != selected.BatchID {
			continue
		}
		if o.AssignedCar != "" && o.AssignedCar != car.ID {
			return fmt.Errorf("batch %q belongs to %s", selected.BatchID, o.AssignedCar)
		}
		if o.State.Terminal() || o.State == OrderPickedUp {
			continue
		}
		if o.Expired(w.Tick) {
			return fmt.Errorf("order %q has passed its deadline", o.ID)
		}
		if err := (standardKindRules{}).canAssign(w, o, car); err != nil {
			return err
		}
		if o.State == OrderPending {
			additional += o.Boxes()
		}
	}
	reserved := w.reservedBoxes(car.ID, "")
	if car.FreeBoxes() < reserved+additional {
		return fmt.Errorf("%s cannot take batch %s: %d additional boxes, %d already assigned, %d free", car.Name, selected.BatchID, additional, reserved, car.FreeBoxes())
	}
	return nil
}

// assignBatch reserves every uncollected member for one car. Call
// checkBatchAssign first.
func (w *World) assignBatch(selected *Order, car *Car) {
	for _, o := range w.Orders {
		if o.BatchID != selected.BatchID || o.State.Terminal() || o.State == OrderPickedUp {
			continue
		}
		o.AssignedCar, o.State = car.ID, OrderAssigned
		if !o.DeadlineQuoted {
			if deadline, ok := w.AssignmentDeadline(o, car.Pos); ok {
				o.DeadlineTick, o.DeadlineQuoted = deadline, true
			}
		}
	}
}

func (w *World) unassignBatch(selected *Order) error {
	if err := w.requireMechanic(MechBatch, "batch"); err != nil {
		return err
	}
	changed := false
	for _, o := range w.Orders {
		if o.BatchID == selected.BatchID && o.State == OrderAssigned {
			o.AssignedCar, o.State = "", OrderPending
			changed = true
		}
	}
	if !changed {
		return fmt.Errorf("batch %q has no assigned pickups", selected.BatchID)
	}
	return nil
}

func (w *World) declineBatch(selected *Order) error {
	if err := w.requireMechanic(MechBatch, "batch"); err != nil {
		return err
	}
	changed := false
	for _, o := range w.Orders {
		if o.BatchID == selected.BatchID && (o.State == OrderPending || o.State == OrderAssigned) {
			w.declineSingleOrder(o)
			changed = true
		}
	}
	if !changed {
		return fmt.Errorf("batch %q has no uncollected members", selected.BatchID)
	}
	return nil
}

// BatchStatus is derived from retained orders, so reloads cannot forget failed
// drops or award an all-on-time bonus to only the surviving members.
type BatchStatus struct {
	ID         string   `json:"id"`
	Members    []string `json:"members"`
	Delivered  int      `json:"delivered"`
	OnTime     int      `json:"on_time"`
	Bonus      int      `json:"bonus"`
	bonusShare float64
}

// Batches returns one status row per live batch id, in first-seen order. It is
// derived from the retained orders, never from a separate counter: reloads
// therefore cannot forget a failed drop or award an all-on-time bonus to only
// the surviving members. Members are sorted by id so the row is stable.
func (w *World) Batches() []BatchStatus {
	var out []BatchStatus
	byID := make(map[string]int)
	for _, o := range w.Orders {
		if o == nil || o.BatchID == "" {
			continue
		}
		i, ok := byID[o.BatchID]
		if !ok {
			i = len(out)
			byID[o.BatchID] = i
			out = append(out, BatchStatus{ID: o.BatchID, bonusShare: o.BatchBonusShare})
		}
		out[i].Members = append(out[i].Members, o.ID)
		out[i].Bonus += o.Reward
		if o.State == OrderDone {
			out[i].Delivered++
			if !o.Late {
				out[i].OnTime++
			}
		}
	}
	for i := range out {
		slices.Sort(out[i].Members)
		out[i].Bonus = batchBonus(out[i].Bonus, out[i].bonusShare)
	}
	slices.SortFunc(out, func(a, b BatchStatus) int { return strings.Compare(a.ID, b.ID) })
	return out
}
