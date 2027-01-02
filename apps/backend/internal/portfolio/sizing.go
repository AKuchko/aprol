// Package portfolio translates a position target into a bounded change in lots.
package portfolio

import (
	"math"

	"aprol/backend/internal/risk"
)

// Policy uses whole lots and whole rubles. Zero optional limits are disabled.
type Policy struct {
	Initial        int64 `json:"initialLots"`
	Add            int64 `json:"addLots"`
	Maximum        int64 `json:"maxPositionLots"`
	ExitBPS        int64 `json:"exitBps"`
	RoundUp        bool  `json:"roundExitUp"`
	MaxOrderRub    int64 `json:"maxOrderRub"`
	MaxPositionRub int64 `json:"maxPositionRub"`
}

func (p Policy) Defaults() Policy {
	if p.Initial == 0 {
		p.Initial = 1
	}

	if p.Maximum == 0 {
		p.Maximum = p.Initial
	}

	if p.ExitBPS == 0 {
		p.ExitBPS = 10000
	}

	return p
}

func (p Policy) Valid() bool {
	p = p.Defaults()

	return p.Initial > 0 && p.Initial <= p.Maximum && p.Add >= 0 && p.Add <= p.Maximum &&
		p.ExitBPS > 0 && p.ExitBPS <= 10000 && p.MaxOrderRub >= 0 && p.MaxOrderRub <= 9_000_000_000 &&
		p.MaxPositionRub >= 0 && p.MaxPositionRub <= 9_000_000_000
}

// Target converts one strategy signal into an absolute target. A manual target
// bypasses this calculation but remains subject to position and order limits.
func (p Policy) Target(signal string, held int64) int64 {
	p = p.Defaults()

	switch signal {
	case "buy":
		if held == 0 {
			return p.Initial
		}

		return held + min(p.Add, max(0, p.Maximum-held))
	case "sell":
		units := held / 10000 * p.ExitBPS
		rem := held % 10000 * p.ExitBPS

		units += rem / 10000
		if p.RoundUp && rem%10000 != 0 {
			units++
		}

		return held - units
	default:
		return held
	}
}

// Capacity amounts are in billionths of a ruble. Cash excludes reservations.
// Risk is optional for the legacy engine. A supplied zero-lot decision vetoes a buy.
type Capacity struct {
	Held, AvailableLots          int64
	UnitCost, LotSize, MaxLotRub int64
	Cash                         int64
	Risk                         *risk.Decision
}

type Plan struct {
	Target    int64  `json:"targetLots"`
	Requested int64  `json:"requestedLots"`
	Allowed   int64  `json:"allowedLots"`
	Side      string `json:"side"`
	Binding   string `json:"binding"`
}

func (d *Plan) Limit(n int64, reason string) {
	if n < d.Allowed {
		d.Allowed = max(0, n)
		d.Binding = reason
	}
}

// Allocate cannot increase the requested change. Reductions do not use buy limits.
func (p Policy) Allocate(target int64, c Capacity) Plan {
	d := Plan{Target: target, Side: "hold", Binding: "hold"}
	if target < 0 || c.Held < 0 || !p.Valid() {
		d.Binding = "invalid_target"
		return d
	}

	if target == c.Held {
		return d
	}

	if target < c.Held {
		d.Side = "sell"
		d.Requested = c.Held - target
		d.Allowed = d.Requested
		d.Binding = "target"
		d.Limit(c.AvailableLots, "available_lots")

		return d
	}

	d.Side = "buy"
	d.Requested = target - c.Held
	d.Allowed = d.Requested
	d.Binding = "target"
	p.Defaults().limitBuy(&d, c)

	return d
}

func (p Policy) limitBuy(d *Plan, c Capacity) {
	if c.UnitCost <= 0 || c.LotSize <= 0 || c.UnitCost > math.MaxInt64/c.LotSize ||
		c.MaxLotRub <= 0 || c.MaxLotRub > 9_000_000_000 {
		d.Limit(0, "invalid_cost")
		return
	}

	cost := c.UnitCost * c.LotSize
	if cost > c.MaxLotRub*1e9 {
		d.Limit(0, "lot_limit")
		return
	}

	d.Limit(p.Maximum-c.Held, "position_lots")

	if p.MaxOrderRub > 0 {
		d.Limit(p.MaxOrderRub*1e9/cost, "order_limit")
	}

	if p.MaxPositionRub > 0 {
		d.Limit(p.MaxPositionRub*1e9/cost-c.Held, "position_limit")
	}

	if c.Risk != nil {
		d.Limit(c.Risk.Lots, "risk_"+string(c.Risk.Binding))
	}

	d.Limit(c.Cash/cost, "insufficient_cash")
}
