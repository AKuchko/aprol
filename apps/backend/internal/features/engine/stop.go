package engine

import (
	"fmt"
	"math/big"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/risk"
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

func atr14(data []*pb.HistoricCandle) *big.Rat {
	bars := make([]risk.Bar, 0, len(data))
	for _, c := range data {
		if c.GetIsComplete() {
			bars = append(bars, risk.Bar{High: nanos(c.High), Low: nanos(c.Low), Close: nanos(c.Close)})
		}
	}

	return risk.ATR14(bars)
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
		s.Distance = risk.FixedDistance(entry, s.StopBPS)
	}

	step := max(1, s.Step)
	level := risk.StopLevel(entry, min(s.Distance, entry-1), step)
	s.StopPrice = money(level)
	s.StopStatus = "required"
}
