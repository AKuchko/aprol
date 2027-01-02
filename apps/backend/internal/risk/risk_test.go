package risk

import (
	"math"
	"testing"
	"time"
)

const rub int64 = 1e9

func example() (Limits, Account, Entry) {
	l := Limits{
		TradeBPS: 50, PortfolioBPS: 300, InstrumentBPS: 5000, DailyLossBPS: 200, WeeklyLossBPS: 500,
		DrawdownBPS: 1000, MaxPositions: 5, MaxConsecutiveLosses: 3,
	}
	capital := 100000 * rub
	a := Account{Equity: Equity{Current: capital, DayStart: capital, WeekStart: capital, Peak: capital}, Cash: capital}

	return l, a, Entry{Price: 300 * rub, Stop: 295 * rub, LotSize: 10}
}

func TestSizing(t *testing.T) {
	for _, tc := range []struct {
		reason Reason
		lots   int64
		change func(*Account, *Entry)
	}{
		{TradeRisk, 10, func(*Account, *Entry) {}},
		{TradeRisk, 9, func(_ *Account, e *Entry) { e.CostsPerLot = 1 }},
		{TradeRisk, 0, func(_ *Account, e *Entry) { e.Stop = 200 * rub }},
		{PortfolioRisk, 3, func(a *Account, _ *Entry) { a.OpenRisk = 2850 * rub; a.Positions = 1 }},
		{PortfolioRisk, 0, func(a *Account, _ *Entry) { a.OpenRisk = 4000 * rub; a.Positions = 1 }},
		{Cash, 2, func(a *Account, _ *Entry) { a.Cash = 9000*rub - 1 }},
		{Concentration, 4, func(a *Account, _ *Entry) { a.InstrumentValue = 38000 * rub; a.Positions = 5 }},
		{LotLimit, 1, func(_ *Account, e *Entry) { e.MaxLots = 1 }},
		{InvalidEntry, 0, func(_ *Account, e *Entry) { e.Price = math.MaxInt64 }},
		{InvalidEntry, 0, func(_ *Account, e *Entry) { e.Stop = e.Price }},
		{InvalidEntry, 0, func(_ *Account, e *Entry) { e.LotSize = 0 }},
		{InvalidEntry, 0, func(_ *Account, e *Entry) { e.CostsPerLot = -1 }},
		{InvalidAccount, 0, func(a *Account, _ *Entry) { a.Cash = -1 }},
		{Halted, 0, func(a *Account, _ *Entry) { a.Halted = true }},
		{Unprotected, 0, func(a *Account, _ *Entry) { a.Unprotected = true }},
		{LossStreak, 0, func(a *Account, _ *Entry) { a.ConsecutiveLosses = 3 }},
		{PositionCount, 0, func(a *Account, _ *Entry) { a.Positions = 5 }},
		{DailyLoss, 0, func(a *Account, _ *Entry) { a.Current = 98000 * rub }},
		{WeeklyLoss, 0, func(a *Account, _ *Entry) { a.Current = 95000 * rub; a.DayStart = a.Current }},
		{Drawdown, 0, func(a *Account, _ *Entry) {
			a.Current = 90000 * rub
			a.DayStart = a.Current
			a.WeekStart = a.Current
		}},
	} {
		l, a, e := example()
		tc.change(&a, &e)

		d := l.Evaluate(a, e)
		if d.Lots != tc.lots || d.Binding != tc.reason || d.Notional != tc.lots*3000*rub ||
			d.Costs != tc.lots*e.CostsPerLot || d.Risk != tc.lots*50*rub+d.Costs {
			t.Errorf("%s: %+v", tc.reason, d)
		}
	}
}

func TestLimits(t *testing.T) {
	l, a, e := example()

	l.TradeBPS = 10001
	if l.Evaluate(a, e).Binding != InvalidLimits {
		t.Fatal("invalid configuration accepted")
	}

	if portion(math.MaxInt64, 10000) != math.MaxInt64 {
		t.Fatal("overflow")
	}

	if reached(101, 99, 200) || !reached(101, 98, 200) {
		t.Fatal("fractional boundary")
	}
}

func TestEquity(t *testing.T) {
	l, a, e := example()
	friday := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	observe := func(days int, balance, flow int64) {
		t.Helper()

		v, err := a.Observe(l, friday.AddDate(0, 0, days), balance*rub, flow*rub)
		if err != nil {
			t.Fatal(err)
		}

		a.Equity = v
	}
	a.Equity = Equity{}

	observe(0, 100000, 0)
	observe(0, 150000, 50000)
	observe(0, 100000, -50000)

	if a.DayPnL() != 0 || a.WeekPnL() != 0 || a.Drawdown() != 0 {
		t.Fatal(a)
	}

	observe(0, 98000, 0)
	observe(0, 100000, 0)

	if l.Evaluate(a, e).Binding != DailyLoss {
		t.Fatal("loss lock lost on recovery")
	}

	observe(3, 100000, 0)

	if l.Block(a) != "" {
		t.Fatal(a)
	}

	observe(3, 94000, 0)
	observe(4, 96000, 0)

	if l.Block(a) != WeeklyLoss || a.DayPnL() != 2000*rub || a.WeekPnL() != -4000*rub {
		t.Fatal(a)
	}

	observe(4, 90000, 0)
	observe(10, 100000, 0)

	if l.Block(a) != Drawdown {
		t.Fatal("drawdown lock lost")
	}

	old, err := a.Observe(l, friday, 100000*rub, 0)
	if err == nil || old != a.Equity {
		t.Fatal("out of order observation accepted")
	}
}

func TestStop(t *testing.T) {
	if StopLevel(1000, 123, 10) != 880 || StopLevel(1000, 1, 10) != 990 || StopLevel(10, 1, 10) != 0 {
		t.Fatal("incorrect tick rounding")
	}

	if FixedDistance(100*rub, 150) != 1500000000 || FixedDistance(100*rub, 10000) != 0 {
		t.Fatal("invalid fixed stop")
	}

	bars := make([]Bar, 16)
	for i := range bars {
		bars[i] = Bar{High: 102, Low: 98, Close: 100}
	}

	if ATR14(bars).RatString() != "4" {
		t.Fatal("unexpected ATR")
	}

	bars[15].Close = 103
	if ATR14(bars) != nil {
		t.Fatal("invalid candle accepted")
	}
}
