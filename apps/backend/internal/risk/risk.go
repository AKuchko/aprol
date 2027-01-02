// Package risk evaluates long entries without I/O. Amounts are integer billionths
// of one currency unit. Percentages use basis points (100 bps = 1%).
package risk

import "math"

type Limits struct {
	TradeBPS             int64
	PortfolioBPS         int64
	InstrumentBPS        int64
	DailyLossBPS         int64
	WeeklyLossBPS        int64
	DrawdownBPS          int64
	MaxPositions         int
	MaxConsecutiveLosses int
}

// Account includes reservations for outstanding entries. InstrumentValue is the
// existing exposure to the proposed instrument. Cash excludes reserved funds.
type Account struct {
	Equity
	Cash              int64
	OpenRisk          int64
	InstrumentValue   int64
	Positions         int
	ConsecutiveLosses int
	Halted            bool
	Unprotected       bool
}

// Entry prices are per unit. Fees and expected slippage are conservative per-lot
// estimates for the entire round trip. Zero MaxLots means no additional cap.
type Entry struct {
	Price       int64
	Stop        int64
	LotSize     int64
	CostsPerLot int64
	// CashPerLot is incremental funding for an aggregate position including paid lots. Zero uses full cost.
	CashPerLot int64
	MaxLots    int64
}

type Reason string

const (
	InvalidLimits  Reason = "invalid_limits"
	InvalidAccount Reason = "invalid_account"
	InvalidEntry   Reason = "invalid_entry"
	Halted         Reason = "halted"
	Unprotected    Reason = "unprotected_position"
	DailyLoss      Reason = "daily_loss"
	WeeklyLoss     Reason = "weekly_loss"
	Drawdown       Reason = "drawdown"
	LossStreak     Reason = "loss_streak"
	PositionCount  Reason = "position_count"
	TradeRisk      Reason = "trade_risk"
	PortfolioRisk  Reason = "portfolio_risk"
	Concentration  Reason = "concentration"
	Cash           Reason = "cash"
	LotLimit       Reason = "lot_limit"
)

// Lots == 0 always means rejection. Binding identifies the tightest constraint.
type Decision struct {
	Lots     int64
	Notional int64
	Risk     int64
	Costs    int64
	Binding  Reason
}

func (l Limits) Valid() bool {
	if l.MaxPositions <= 0 || l.MaxConsecutiveLosses <= 0 {
		return false
	}

	for _, bps := range []int64{
		l.TradeBPS, l.PortfolioBPS, l.InstrumentBPS,
		l.DailyLossBPS, l.WeeklyLossBPS, l.DrawdownBPS,
	} {
		if bps <= 0 || bps > 10000 {
			return false
		}
	}

	return true
}

func (a Account) valid() bool {
	return a.Current > 0 && a.Cash >= 0 && a.OpenRisk >= 0 && a.InstrumentValue >= 0 && a.Positions >= 0 &&
		a.ConsecutiveLosses >= 0 && a.DayStart > 0 && a.WeekStart > 0 &&
		a.Peak >= max(a.Current, a.DayStart, a.WeekStart) &&
		(a.Positions > 0 || a.InstrumentValue == 0)
}

// Split before multiplying to avoid overflow at large balances.
func portion(value, bps int64) int64 {
	return value/10000*bps + value%10000*bps/10000
}

func reached(start, equity, bps int64) bool {
	return equity <= portion(start, 10000-bps)
}

// Block checks account-wide restrictions. Never use it to block protective exits.
func (l Limits) Block(a Account) Reason {
	switch {
	case !l.Valid():
		return InvalidLimits
	case a.Halted:
		return Halted
	case a.Unprotected:
		return Unprotected
	case !a.valid():
		return InvalidAccount
	case a.DailyLocked || reached(a.DayStart, a.Current, l.DailyLossBPS):
		return DailyLoss
	case a.WeeklyLocked || reached(a.WeekStart, a.Current, l.WeeklyLossBPS):
		return WeeklyLoss
	case a.DrawdownLocked || reached(a.Peak, a.Current, l.DrawdownBPS):
		return Drawdown
	case a.ConsecutiveLosses >= l.MaxConsecutiveLosses:
		return LossStreak
	case a.Positions > l.MaxPositions || a.Positions == l.MaxPositions && a.InstrumentValue == 0:
		return PositionCount
	default:
		return ""
	}
}

// Evaluate returns the largest whole number of lots satisfying every limit.
func (l Limits) Evaluate(a Account, e Entry) Decision {
	if reason := l.Block(a); reason != "" {
		return Decision{Binding: reason}
	}

	if e.Stop <= 0 || e.Stop >= e.Price || e.LotSize <= 0 || e.CostsPerLot < 0 || e.MaxLots < 0 ||
		e.Price > (math.MaxInt64-e.CostsPerLot)/e.LotSize {
		return Decision{Binding: InvalidEntry}
	}

	value := e.Price * e.LotSize
	loss := (e.Price-e.Stop)*e.LotSize + e.CostsPerLot
	lots := portion(a.Current, l.TradeBPS) / loss
	binding := TradeRisk
	capLots := func(n int64, reason Reason) {
		if n = max(0, n); n < lots {
			lots = n
			binding = reason
		}
	}
	capLots((portion(a.Current, l.PortfolioBPS)-a.OpenRisk)/loss, PortfolioRisk)
	capLots((portion(a.Current, l.InstrumentBPS)-a.InstrumentValue)/value, Concentration)

	cash := e.CashPerLot
	if cash < 0 || cash > value+e.CostsPerLot {
		return Decision{Binding: InvalidEntry}
	}

	if cash == 0 {
		cash = value + e.CostsPerLot
	}

	capLots(min(a.Cash, a.Current)/cash, Cash)

	if e.MaxLots > 0 {
		capLots(e.MaxLots, LotLimit)
	}

	return Decision{
		Lots:     lots,
		Notional: lots * value,
		Risk:     lots * loss,
		Costs:    lots * e.CostsPerLot,
		Binding:  binding,
	}
}
