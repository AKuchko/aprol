package engine

import (
	"math/big"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

const interval = 5 * time.Minute

func nanos(q *pb.Quotation) int64 {
	if q == nil || q.Units < 0 || q.Units > 9_000_000_000 || q.Nano < 0 || q.Nano >= 1e9 {
		return 0
	}

	return q.Units*1e9 + int64(q.Nano)
}

// EMA starts with the first close. Keep exact ratios through the crossover comparison.
func ema(prev *big.Rat, close, divisor int64) *big.Rat {
	delta := new(big.Rat).Sub(big.NewRat(close, 1), prev)
	return prev.Add(prev, delta.Quo(delta, big.NewRat(divisor, 1)))
}

func signal(candles []*pb.HistoricCandle, now time.Time) (*pb.HistoricCandle, string) {
	var (
		fast, slow    *big.Rat
		last          *pb.HistoricCandle
		before, count int
	)

	for _, c := range candles {
		if !c.GetIsComplete() {
			continue
		}

		price := nanos(c.Close)
		if price == 0 || !c.Time.IsValid() || last != nil && !c.Time.AsTime().After(last.Time.AsTime()) {
			return nil, "invalid_candles"
		}

		if count == 0 {
			fast, slow = big.NewRat(price, 1), big.NewRat(price, 1)
		}

		before = fast.Cmp(slow)
		fast = ema(fast, price, 5)
		slow = ema(slow, price, 11)
		last = c
		count++
	}

	if count < 22 {
		return nil, "warming_up"
	}

	age := now.Sub(last.Time.AsTime())
	if age < interval || age >= 2*interval {
		return nil, "stale_candles"
	}

	if before <= 0 && fast.Cmp(slow) > 0 {
		return last, "buy"
	}

	if before >= 0 && fast.Cmp(slow) < 0 {
		return last, "sell"
	}

	return last, "hold"
}
