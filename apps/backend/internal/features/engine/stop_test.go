package engine

import (
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

func TestStopDistance(t *testing.T) {
	data := candles(time.Now(), 101)

	s := State{Side: "buy"}
	if !s.distance(data, 101e9) || s.Distance != 4e9 {
		t.Fatal(s)
	}

	fill := &pb.OrderState{AveragePositionPrice: &pb.MoneyValue{Units: 100}}
	s.filled(fill)

	if s.StopPrice != "96.000000000" {
		t.Fatal(s)
	}

	s = State{Side: "buy", Config: Config{StopBPS: 150}}
	if !s.distance(nil, 101e9) {
		t.Fatal(s)
	}

	s.filled(fill)

	if s.StopPrice != "98.500000000" {
		t.Fatal(s)
	}

	s.Side = "sell"
	s.filled(fill)

	if s.Long || s.StopPrice != "" {
		t.Fatal(s)
	}
}

func TestATRGap(t *testing.T) {
	data := candles(time.Now(), 100)
	data[14].High.Units = 111
	data[14].Low.Units = 109

	data[14].Close.Units = 110
	if atr14(data[:14]) != nil {
		t.Fatal("missing history")
	}

	if got := atr14(data[:15]); got.RatString() != "18500000000/7" {
		t.Fatal(got)
	}

	data[14].IsComplete = false
	if atr14(data[:15]) != nil {
		t.Fatal("incomplete candle")
	}
}

func TestStopValidation(t *testing.T) {
	for _, c := range []Config{{StopBPS: -1}, {Multiplier: 11}, {Multiplier: 2, StopBPS: 200}, {StopBPS: 10000}} {
		if c.validStop() {
			t.Fatal(c)
		}
	}
}
