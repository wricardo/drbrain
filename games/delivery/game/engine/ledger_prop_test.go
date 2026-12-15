package engine

import (
	"math/rand/v2"
	"reflect"
	"testing"
)

// The monthly report is derived twice: incrementally by addCashToMonth while a
// session runs, and by rebuildCashMonths after a save is imported. Category()
// promises that an unknown kind falls into "other" rather than disappearing,
// so a newly added CashEntryKind cannot make the report disagree with the
// statement. These tests pin the partition, not one hand-built case.

func propLedgerKinds() []CashEntryKind {
	return []CashEntryKind{
		CashOpening, CashDelivery, CashLateDelivery, CashBatchBonus, CashContractBonus,
		CashContractPenalty, CashOrderFine, CashWage, CashMaintenance, CashRent,
		CashAutomation, CashInterest, CashCharging, CashTow, CashCarPurchase,
		CashCarSale, CashGrant, CashLicense, CashBuild, CashTip, CashWinBack,
		CashVehicleMod, CashLeaseDeposit, CashLease, CashLeaseExit, CashGigShare,
		CashBusinessPurchase, CashBusinessSale, CashBusinessIncome, CashBusinessLoss,
		CashBusinessCapex, CashInsurance, CashInsuranceCovered, CashGuaranteeBonus,
		CashSurgeBonus, CashEntryKind("kind_from_the_future"),
	}
}

// propCheckMonths recomputes the report from the statement and compares it
// bucket by bucket: one month per tick slice, one side per movement, one
// category per movement, and the categories in the deterministic report order.
func propCheckMonths(t *testing.T, entries []CashEntry, months []MonthSummary, ticksPerMonth int64) {
	t.Helper()
	wantMonths := 0
	income := map[int]int{}
	expenses := map[int]int{}
	byCategory := map[int]map[CashCategory][2]int{}
	for _, e := range entries {
		category := e.Kind.Category()
		if category == CashCategoryOpening {
			continue
		}
		month := monthForTick(e.Tick, ticksPerMonth)
		wantMonths = max(wantMonths, month)
		if e.Amount > 0 {
			income[month] += e.Amount
		} else if e.Amount < 0 {
			expenses[month] += -e.Amount
		}
		if byCategory[month] == nil {
			byCategory[month] = map[CashCategory][2]int{}
		}
		pair := byCategory[month][category]
		if e.Amount > 0 {
			pair[0] += e.Amount
		} else if e.Amount < 0 {
			pair[1] += -e.Amount
		}
		byCategory[month][category] = pair
	}

	if len(months) != wantMonths {
		t.Fatalf("months = %d, statement spans %d (ticksPerMonth=%d)", len(months), wantMonths, ticksPerMonth)
	}
	for i, sum := range months {
		month := i + 1
		if sum.Index != month {
			t.Fatalf("month %d has index %d", month, sum.Index)
		}
		start, end := monthBounds(month, ticksPerMonth)
		if sum.StartTick != start || sum.EndTick != end {
			t.Fatalf("month %d bounds = [%d,%d], want [%d,%d]", month, sum.StartTick, sum.EndTick, start, end)
		}
		if sum.Income != income[month] || sum.Expenses != expenses[month] {
			t.Fatalf("month %d income/expenses = %d/%d, want %d/%d",
				month, sum.Income, sum.Expenses, income[month], expenses[month])
		}
		want := byCategory[month]
		if len(sum.Categories) != len(want) {
			t.Fatalf("month %d has %d categories, statement uses %d: %+v",
				month, len(sum.Categories), len(want), sum.Categories)
		}
		lastRank := -1
		var catIncome, catExpenses int
		for _, c := range sum.Categories {
			rank := cashCategoryRank(c.Category)
			if rank <= lastRank {
				t.Fatalf("month %d categories are not in report order: %+v", month, sum.Categories)
			}
			lastRank = rank
			pair, ok := want[c.Category]
			if !ok {
				t.Fatalf("month %d reports category %q the statement never used", month, c.Category)
			}
			if c.Income != pair[0] || c.Expenses != pair[1] {
				t.Fatalf("month %d category %q = %d/%d, want %d/%d",
					month, c.Category, c.Income, c.Expenses, pair[0], pair[1])
			}
			catIncome += c.Income
			catExpenses += c.Expenses
		}
		if catIncome != sum.Income || catExpenses != sum.Expenses {
			t.Fatalf("month %d categories total %d/%d, month says %d/%d",
				month, catIncome, catExpenses, sum.Income, sum.Expenses)
		}
	}
}

func TestLedgerMonthlySummaryMatchesTheStatement(t *testing.T) {
	r := rand.New(rand.NewPCG(20261207, 4321))
	kinds := propLedgerKinds()
	for trial := range 300 {
		ticksPerMonth := int64(1 + r.IntN(24)) // 1 makes every tick its own month
		n := r.IntN(60)
		entries := make([]CashEntry, 0, n+1)
		// Opening capital is a statement line that must never reach the report.
		entries = append(entries, CashEntry{Seq: 0, Tick: 0, Kind: CashOpening, Amount: 5000, Balance: 5000})
		for i := range n {
			amount := r.IntN(2000) - 1000
			if amount == 0 {
				amount = 1 // a $0 charge records no entry at all
			}
			entries = append(entries, CashEntry{
				Seq:    i + 1,
				Tick:   int64(r.IntN(int(ticksPerMonth * 6))),
				Kind:   kinds[r.IntN(len(kinds))],
				Amount: amount,
			})
		}

		live := &Ledger{}
		for _, e := range entries {
			live.addCashToMonth(e, ticksPerMonth)
		}
		propCheckMonths(t, entries, live.Months, ticksPerMonth)

		rebuilt := &Ledger{Cash: entries}
		rebuilt.rebuildCashMonths(ticksPerMonth)
		if !reflect.DeepEqual(live.Months, rebuilt.Months) {
			t.Fatalf("trial %d: incremental months differ from the rebuild\nlive=%+v\nrebuilt=%+v",
				trial, live.Months, rebuilt.Months)
		}

		// The report is a sum over a set: statement order must not matter.
		shuffled := append([]CashEntry(nil), entries...)
		r.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		again := &Ledger{Cash: shuffled}
		again.rebuildCashMonths(ticksPerMonth)
		if !reflect.DeepEqual(live.Months, again.Months) {
			t.Fatalf("trial %d: report depends on statement order\nwant=%+v\ngot=%+v",
				trial, live.Months, again.Months)
		}
	}
}

func TestUnknownCashKindReportsUnderOther(t *testing.T) {
	future := CashEntryKind("kind_from_the_future")
	if got := future.Category(); got != CashCategoryOther {
		t.Fatalf("unknown kind category = %q, want %q", got, CashCategoryOther)
	}
	l := &Ledger{}
	l.addCashToMonth(CashEntry{Tick: 5, Kind: future, Amount: 7}, 10)
	if len(l.Months) != 1 || l.Months[0].Income != 7 || l.Months[0].Expenses != 0 {
		t.Fatalf("unknown kind dropped from the totals: %+v", l.Months)
	}
	if len(l.Months[0].Categories) != 1 || l.Months[0].Categories[0].Category != CashCategoryOther {
		t.Fatalf("unknown kind did not land in other: %+v", l.Months[0].Categories)
	}
}

func TestMonthBucketsPartitionTheClock(t *testing.T) {
	for _, ticksPerMonth := range []int64{1, 7, 600} {
		for month := 1; month <= 6; month++ {
			start, end := monthBounds(month, ticksPerMonth)
			if got := monthForTick(start, ticksPerMonth); got != month {
				t.Fatalf("ticksPerMonth=%d month %d: start tick %d maps to month %d",
					ticksPerMonth, month, start, got)
			}
			if got := monthForTick(end, ticksPerMonth); got != month {
				t.Fatalf("ticksPerMonth=%d month %d: last tick %d maps to month %d",
					ticksPerMonth, month, end, got)
			}
			if got := monthForTick(end+1, ticksPerMonth); got != month+1 {
				t.Fatalf("ticksPerMonth=%d month %d: next tick %d maps to month %d, want %d",
					ticksPerMonth, month, end+1, got, month+1)
			}
		}
	}
}
