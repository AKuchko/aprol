package risk

import "math/big"

// Bar represents a completed candle. Supply bars in chronological order.
type Bar struct{ High, Low, Close int64 }

// Wilder ATR: seed with 14 true ranges, each using the previous completed close.
func ATR14(data []Bar) *big.Rat {
	var (
		prev  int64
		count int
	)

	atr := new(big.Rat)

	for _, c := range data {
		high, low, closePrice := c.High, c.Low, c.Close
		if low <= 0 || low > closePrice || closePrice > high {
			return nil
		}

		if prev != 0 {
			tr := big.NewRat(max(high, prev)-min(low, prev), 1)

			count++
			if count <= 14 {
				atr.Add(atr, tr)

				if count == 14 {
					atr.Quo(atr, big.NewRat(14, 1))
				}
			} else {
				atr.Mul(atr, big.NewRat(13, 1))
				atr.Add(atr, tr).Quo(atr, big.NewRat(14, 1))
			}
		}

		prev = closePrice
	}

	if count < 14 || atr.Sign() == 0 {
		return nil
	}

	return atr
}

// StopLevel rounds a long stop up to a tradable tick below entry. A zero result
// indicates that there is no valid protective price for this order.
func StopLevel(entry, distance, step int64) int64 {
	if step <= 0 || entry <= step || distance <= 0 || distance >= entry {
		return 0
	}

	level := entry - distance
	ticks := (level-1)/step + 1

	return min(ticks, (entry-1)/step) * step
}

func FixedDistance(entry, bps int64) int64 {
	if entry <= 0 || bps <= 0 || bps >= 10000 {
		return 0
	}

	return max(1, portion(entry, bps))
}
