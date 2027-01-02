package engine

import (
	"fmt"
	"math/big"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

func (c *Config) validStop() bool {
	if c.StopBPS != 0 {
		return c.StopBPS > 0 && c.StopBPS < 10000 && c.Multiplier == 0
	}

	if c.Multiplier == 0 {
		c.Multiplier = 2
	}

	return c.Multiplier >= 1 && c.Multiplier <= 10
}

// Wilder ATR: seed with 14 true ranges, each using the previous completed close.
func atr14(data []*pb.HistoricCandle) *big.Rat {
	var (
		prev  int64
		count int
	)

	atr := new(big.Rat)

	for _, c := range data {
		if !c.GetIsComplete() {
			continue
		}

		high, low, closePrice := nanos(c.High), nanos(c.Low), nanos(c.Close)
		if low == 0 || low > closePrice || closePrice > high {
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

func (s *State) distance(data []*pb.HistoricCandle, price int64) bool {
	if !s.validStop() {
		return false
	}

	if s.StopBPS != 0 {
		return true
	}

	atr := atr14(data)
	if atr == nil {
		return false
	}

	atr.Mul(atr, big.NewRat(s.Multiplier, 1))

	delta := new(big.Int).Quo(atr.Num(), atr.Denom())
	if !delta.IsInt64() || delta.Sign() <= 0 || delta.Int64() >= price {
		return false
	}

	s.Distance = delta.Int64()

	return true
}

func money(n int64) string { return fmt.Sprintf("%d.%09d", n/1e9, n%1e9) }

func (s *State) filled(res *pb.OrderState) {
	s.Long = s.Side == "buy"
	if !s.Long {
		s.clearStop()
		s.Triggered = false
		s.EntryPrice = ""
		s.StopPrice = ""
		s.Distance = 0

		return
	}

	p := res.GetAveragePositionPrice()

	entry := nanos(&pb.Quotation{Units: p.GetUnits(), Nano: p.GetNano()})
	if entry == 0 {
		s.Pending = true
		s.Reason = "entry_price_unavailable"

		return
	}

	s.EntryPrice = money(entry)
	if s.StopBPS > 0 {
		s.Distance = entry/10000*s.StopBPS + entry%10000*s.StopBPS/10000
	}

	step := max(1, s.Step)
	level := max(1, entry-s.Distance)

	level = (level-1)/step*step + step
	if level >= entry {
		level = (entry - 1) / step * step
	}

	s.StopPrice = money(level)
	s.StopStatus = "required"
}
