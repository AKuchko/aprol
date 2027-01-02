package engine

import (
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/strategy/ema"
)

const interval = 5 * time.Minute

func nanos(q *pb.Quotation) int64 {
	if q == nil || q.Units < 0 || q.Units > 9_000_000_000 || q.Nano < 0 || q.Nano >= 1e9 {
		return 0
	}

	return q.Units*1e9 + int64(q.Nano)
}

func signal(candles []*pb.HistoricCandle, now time.Time, periods ema.Periods) (*pb.HistoricCandle, string) {
	var last *pb.HistoricCandle

	closes := make([]int64, 0, len(candles))
	for _, c := range candles {
		if !c.GetIsComplete() {
			continue
		}

		price := nanos(c.Close)
		if price == 0 || !c.Time.IsValid() || last != nil && !c.Time.AsTime().After(last.Time.AsTime()) {
			return nil, "invalid_candles"
		}

		last = c

		closes = append(closes, price)
	}

	side := periods.Signal(closes)
	if side != "buy" && side != "sell" && side != "hold" {
		return nil, side
	}

	age := now.Sub(last.Time.AsTime())
	if age < interval || age >= 2*interval {
		return nil, "stale_candles"
	}

	return last, side
}
