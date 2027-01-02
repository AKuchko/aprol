package ema

import "testing"

func TestPeriods(t *testing.T) {
	p := Periods{Fast: 2, Slow: 4}

	prices := []int64{100, 100, 100, 100, 101}
	if p.Signal(prices) != "buy" || (Periods{}).Signal(prices) != "warming_up" {
		t.Fatal("independent periods")
	}

	prices[4] = 99
	if p.Signal(prices) != "sell" {
		t.Fatal("downward crossover")
	}

	for _, bad := range []Periods{{Fast: 1}, {Slow: 2}, {Fast: 2, Slow: 2}, {Fast: 4, Slow: 2}, {Fast: 2, Slow: 288}} {
		if bad.ValidPeriods() {
			t.Fatal(bad)
		}
	}
}
