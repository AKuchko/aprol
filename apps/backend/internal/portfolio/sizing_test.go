package portfolio

import (
	"math"
	"testing"

	"aprol/backend/internal/risk"
)

func TestTarget(t *testing.T) {
	p := Policy{Initial: 3, Add: 2, Maximum: 6, ExitBPS: 5000}
	for _, tc := range []struct {
		signal     string
		held, want int64
	}{
		{"buy", 0, 3}, {"buy", 3, 5}, {"buy", 5, 6}, {"buy", 6, 6}, {"sell", 5, 3}, {"sell", 1, 1}, {"hold", 4, 4},
	} {
		if got := p.Target(tc.signal, tc.held); got != tc.want {
			t.Errorf("%+v: %d", tc, got)
		}
	}

	p.RoundUp = true
	if p.Target("sell", 5) != 2 || p.Target("sell", 1) != 0 {
		t.Fatal("round up")
	}

	p = Policy{}
	if p.Target("buy", 0) != 1 || p.Target("buy", 1) != 1 || p.Target("sell", 1) != 0 {
		t.Fatal("legacy behavior")
	}
}

func TestAllocation(t *testing.T) {
	p := Policy{Maximum: 10, MaxOrderRub: 500, MaxPositionRub: 900}
	c := Capacity{
		Held: 4, UnitCost: 10e9, LotSize: 10, MaxLotRub: 100, Cash: 800e9,
		Risk: &risk.Decision{Lots: 3, Binding: risk.TradeRisk},
	}

	d := p.Allocate(10, c)
	if d.Requested != 6 || d.Allowed != 3 || d.Binding != "risk_trade_risk" {
		t.Fatal(d)
	}

	c.Risk.Lots = 100
	if p.Allocate(5, c).Allowed != 1 {
		t.Fatal("risk increased a request")
	}

	c.Risk.Lots = 0
	if p.Allocate(10, c).Allowed != 0 {
		t.Fatal("risk veto ignored")
	}

	c.AvailableLots = 2
	if p.Allocate(0, c).Allowed != 2 || p.Allocate(3, c).Allowed != 1 {
		t.Fatal("exit")
	}
}

func TestMoneyLimits(t *testing.T) {
	p := Policy{Maximum: 10}
	c := Capacity{Held: 4, UnitCost: 10e9, LotSize: 10, MaxLotRub: 100, Cash: 299e9}
	check := func(lots int64, reason string) {
		t.Helper()

		d := p.Allocate(10, c)
		if d.Allowed != lots || d.Binding != reason {
			t.Fatal(d)
		}
	}
	check(2, "insufficient_cash")

	p.MaxOrderRub = 150

	check(1, "order_limit")

	p.MaxPositionRub = 499

	check(0, "position_limit")

	c.MaxLotRub = 99

	check(0, "lot_limit")

	c.UnitCost = math.MaxInt64

	check(0, "invalid_cost")
}
