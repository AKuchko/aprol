// Package ema evaluates moving average crossovers on completed bars.
package ema

import "math/big"

type Periods struct {
	Fast int `json:"emaFast"`
	Slow int `json:"emaSlow"`
}

// NormalizedPeriods preserves the original 9/21 strategy for existing configurations.
func (p Periods) NormalizedPeriods() Periods {
	if p == (Periods{}) {
		return Periods{Fast: 9, Slow: 21}
	}

	return p
}

func (p Periods) ValidPeriods() bool {
	p = p.NormalizedPeriods()
	return p.Fast > 0 && p.Fast < p.Slow && p.Slow < 288
}

func update(previous, price, weight *big.Rat) {
	delta := new(big.Rat).Sub(price, previous)
	previous.Add(previous, delta.Mul(delta, weight))
}

// Signal compares the two most recent pairs of averages. Both EMAs start at
// the first close. Keep exact ratios to avoid spurious crossings at equality.
func (p Periods) Signal(closes []int64) string {
	p = p.NormalizedPeriods()
	if !p.ValidPeriods() {
		return "invalid_periods"
	}

	if len(closes) <= p.Slow {
		return "warming_up"
	}

	fast := big.NewRat(closes[0], 1)
	slow := new(big.Rat).Set(fast)
	fastWeight := big.NewRat(2, int64(p.Fast+1))
	slowWeight := big.NewRat(2, int64(p.Slow+1))

	var before int

	for _, closePrice := range closes {
		if closePrice <= 0 {
			return "invalid_candles"
		}

		before = fast.Cmp(slow)
		price := big.NewRat(closePrice, 1)
		update(fast, price, fastWeight)
		update(slow, price, slowWeight)
	}

	if before <= 0 && fast.Cmp(slow) > 0 {
		return "buy"
	}

	if before >= 0 && fast.Cmp(slow) < 0 {
		return "sell"
	}

	return "hold"
}
