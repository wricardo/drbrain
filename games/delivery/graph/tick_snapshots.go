package graph

import (
	"sort"
	"strings"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
	"github.com/wricardo/drbrain/games/delivery/game/session"
	"github.com/wricardo/drbrain/games/delivery/graph/model"
)

// Conversion from stored per-tick frames (game/session.TickSnapshot) to the
// GraphQL model. Frames are decoded engine.SavedState values, so this maps the
// same engine types the live snapshot conversion reads, but only the fields the
// frame schema exposes.

func tickSnapshotsFrom(sess *session.Session, rows []session.TickSnapshot) ([]*model.TickSnapshot, error) {
	out := make([]*model.TickSnapshot, 0, len(rows))
	for _, row := range rows {
		frame, err := tickSnapshotFrom(sess, row)
		if err != nil {
			return nil, err
		}
		out = append(out, frame)
	}
	return out, nil
}

func tickSnapshotFrom(sess *session.Session, row session.TickSnapshot) (*model.TickSnapshot, error) {
	state := row.State
	frame, err := sess.FrameView(state)
	if err != nil {
		return nil, err
	}
	out := &model.TickSnapshot{
		SessionID:         row.SessionID,
		Tick:              int(row.Tick),
		RecordedAt:        row.RecordedAt,
		DurationSeconds:   row.DurationSeconds,
		DeliveriesByItem:  make([]*model.ItemCount, 0),
		Cars:              make([]*model.TickCar, 0, len(state.Cars)),
		Orders:            make([]*model.TickOrder, 0, len(state.Orders)),
		City:              cityFrom(frame.City),
		Forecast:          make([]*model.Disruption, 0, len(frame.Forecast)),
		ActiveDisruptions: make([]*model.Disruption, 0, len(frame.ActiveDisruptions)),
		Batches:           batchesFrom(frame.Batches),
		Modifiers:         modifiersFrom(frame.Modifiers),
	}
	frameKitchens := kitchenSites(frame)
	for _, d := range frame.Forecast {
		out.Forecast = append(out.Forecast, disruptionFrom(d, frameKitchens))
	}
	for _, d := range frame.ActiveDisruptions {
		out.ActiveDisruptions = append(out.ActiveDisruptions, disruptionFrom(d, frameKitchens))
	}
	if ledger := state.Ledger; ledger != nil {
		out.Money = ledger.Money
		out.MoneyEarned = ledger.MoneyEarned
		out.Reputation = ledger.Reputation
		out.Deliveries = ledger.Deliveries
		out.LateDeliveries = ledger.LateDeliveries
		out.ExpiredOrders = ledger.ExpiredOrders
		out.OrdersSpoiled = ledger.OrdersSpoiled
		out.OrdersSpawned = ledger.OrdersSpawned
		out.OnTimeStreak = ledger.OnTimeStreak
		out.Tows = ledger.Tows
		out.OperationsPaid = ledger.OperationsPaid
		out.TowFees = ledger.TowFees
		items := make([]string, 0, len(ledger.DeliveriesByItem))
		for item := range ledger.DeliveriesByItem {
			items = append(items, item)
		}
		sort.Strings(items)
		for _, item := range items {
			out.DeliveriesByItem = append(out.DeliveriesByItem, &model.ItemCount{
				Item: item, Count: ledger.DeliveriesByItem[item],
			})
		}
	}
	for _, c := range state.Cars {
		if c == nil {
			continue
		}
		car := &model.TickCar{
			ID:         c.ID,
			Name:       c.Name,
			ClassName:  c.ClassName,
			X:          c.Pos.X,
			Y:          c.Pos.Y,
			Battery:    c.Battery,
			Cargo:      append([]string(nil), c.Cargo...),
			ChargeDue:  c.ChargeDue,
			LastReject: string(c.LastReject),
			StepsTaken: c.StepsTaken,
			AutoRun:    c.AutoRun,
			Tows:       c.Tows,
			Stops:      make([]*model.Point, 0, len(c.Stops)),
		}
		if remaining := c.TowCooldownUntil - state.Tick; remaining > 0 {
			car.TowCooldownTicks = int(remaining)
		}
		for _, stop := range c.Stops {
			car.Stops = append(car.Stops, &model.Point{X: stop.X, Y: stop.Y})
		}
		if car.Cargo == nil {
			car.Cargo = []string{}
		}
		if dir, ok := directionFrom(string(c.QueuedMove)); ok {
			car.QueuedMove = &dir
		}
		out.Cars = append(out.Cars, car)
	}
	for _, o := range state.Orders {
		if o == nil {
			continue
		}
		var spoilTick *int
		if o.EffectiveKind() == engine.KindCold && o.SpoilTick > 0 {
			tick := int(o.SpoilTick)
			spoilTick = &tick
		}
		out.Orders = append(out.Orders, &model.TickOrder{
			ID:            o.ID,
			Item:          o.Item,
			Quantity:      o.Quantity,
			KitchenID:     o.KitchenID,
			Kind:          model.OrderKind(strings.ToUpper(string(o.EffectiveKind()))),
			CustomerID:    o.CustomerID,
			AssignedCar:   o.AssignedCar,
			State:         orderStateFrom(string(o.State)),
			CreatedTick:   int(o.CreatedTick),
			ReadyTick:     int(o.ReadyTick),
			DeadlineTick:  int(o.DeadlineTick),
			SpoilTick:     spoilTick,
			BatchID:       optionalString(o.BatchID),
			DeliveredTick: int(o.DeliveredTick),
			Reward:        o.Reward,
			Penalty:       o.Penalty,
			Paid:          o.Paid,
			Late:          o.Late,
		})
	}
	return out, nil
}
