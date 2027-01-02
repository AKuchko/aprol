package engine

import (
	"math"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

const (
	partial  = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL
	filled   = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL
	canceled = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED
)

func report(lots, price, fees int64, status pb.OrderExecutionReportStatus) *pb.OrderState {
	return &pb.OrderState{
		LotsExecuted: lots, ExecutionReportStatus: status,
		AveragePositionPrice: &pb.MoneyValue{Units: price, Currency: "rub"},
		ExecutedCommission:   &pb.MoneyValue{Units: fees, Currency: "rub"},
	}
}

func TestCumulativeAccounting(t *testing.T) {
	now := time.Now().UTC()
	s := State{
		Position:     Position{LotSize: 10},
		Running:      true,
		Pending:      true,
		Side:         "buy",
		RequestID:    "one",
		Reserved:     5000e9,
		ReservedRisk: 101,
		Candle:       now,
	}
	s.beginOrder(5)

	apply := func(r *pb.OrderState) {
		t.Helper()
		Broker{}.settle(t.Context(), &s, now, nil, r)

		if s.Reason == "order_mismatch" {
			t.Fatal(s)
		}
	}
	apply(report(2, 100, 2, partial))

	if !s.Long || s.Position.Units != 20 ||
		[2]int64{s.Reserved, s.ReservedRisk} != [2]int64{3000e9, 61} {
		t.Fatal(s)
	}

	apply(report(2, 100, 2, partial))
	apply(report(4, 105, 4, partial))
	apply(report(2, 100, 2, canceled))

	if !s.Pending || s.Position.Lots != 4 || s.Position.Average != 105e9 || s.Order.Remaining != 1 ||
		[2]int64{s.Reserved, s.ReservedRisk} != [2]int64{1000e9, 21} {
		t.Fatal(s)
	}

	apply(report(4, 105, 5, canceled))

	if s.Pending ||
		[2]int64{s.Reserved, s.ReservedRisk} != [2]int64{0, 0} ||
		s.Position.Fees != 5e9 || s.Position.Basis != 4200e9 {
		t.Fatal(s)
	}

	apply(report(5, 106, 5, filled))

	if s.Position.Lots != 4 {
		t.Fatal("terminal order changed")
	}
}

func TestPositionLifecycle(t *testing.T) {
	s := State{Position: Position{LotSize: 10}}
	now := time.Now()
	trade := func(side string, lots, price, fees int64) {
		t.Helper()

		s.Side = side
		s.beginOrder(lots)

		if err := s.account(&s.Order, report(lots, price, fees, filled), now); err != nil {
			t.Fatal(err)
		}
	}
	trade("buy", 3, 100, 3)
	trade("buy", 2, 110, 2)

	if s.Order.Purpose != "increase" || s.Position.Average != 104e9 {
		t.Fatal(s)
	}

	trade("sell", 2, 120, 2)

	if !s.Long || s.Position.Units != 30 || s.Order.Purpose != "reduce" || s.Position.Realized != 316e9 {
		t.Fatal(s)
	}

	if err := s.Position.revalue(100e9, now); err != nil || s.Position.Unrealized != -123e9 {
		t.Fatal(s)
	}

	trade("sell", 3, 100, 3)

	if s.Long || s.Position.Basis != 0 || s.Position.Realized != 190e9 || s.Position.Fees != 10e9 {
		t.Fatal(s)
	}
}

func TestStageAccounting(t *testing.T) {
	s := State{Position: Position{LotSize: 2}, Order: newOrder("key", "buy", "entry", 3)}
	r := report(1, 0, 1, partial)

	r.Stages = []*pb.OrderStage{{TradeId: "a", Quantity: 1, Price: &pb.MoneyValue{Units: 100}}}
	if err := s.account(&s.Order, r, time.Now()); err != nil {
		t.Fatal(err)
	}

	r.Stages = append(r.Stages, &pb.OrderStage{TradeId: "b", Quantity: 2, Price: &pb.MoneyValue{Units: 103}})
	r.LotsExecuted = 3

	r.ExecutionReportStatus = filled
	if err := s.account(&s.Order, r, time.Now()); err != nil {
		t.Fatal(err)
	}

	if s.Position.Average != 102e9 || s.Position.Units != 6 || len(s.writes.fills) != 1 ||
		s.writes.fills[0].id != "trade:b" {
		t.Fatal(s)
	}
}

func TestRejectInvalidExecution(t *testing.T) {
	s := State{Position: Position{LotSize: 10}, Order: newOrder("key", "sell", "exit", 1)}
	if err := s.account(&s.Order, report(1, 100, 0, filled), time.Now()); err == nil {
		t.Fatal("oversold")
	}

	if err := s.Position.apply("buy", fill{lots: math.MaxInt64}); err == nil || s.Position.Lots != 0 {
		t.Fatal("overflow modified position")
	}
}

func TestBalanceRecovery(t *testing.T) {
	s := longState()
	sec := &pb.PositionsSecurities{InstrumentUid: uid, Balance: 7, Blocked: 3}

	pos := &pb.PositionsResponse{Securities: []*pb.PositionsSecurities{sec}}
	if s.verify(pos) || s.Position.Verification != "blocked" || s.Position.Observed != 10 {
		t.Fatal(s)
	}

	sec.Blocked = 0

	if s.verify(pos) || s.Position.Verification != "mismatch" || s.Position.Units != 10 {
		t.Fatal(s)
	}

	sec.Balance = 10

	if !s.verify(pos) || s.Position.Verification != "matched" {
		t.Fatal(s)
	}
}

func TestLegacyPosition(t *testing.T) {
	s := longState()
	s.EntryPrice = "100.000000000"
	s.Position = Position{Lots: 1, Verification: "legacy"}

	b := market(time.Now())
	if b.audit(t.Context(), &s) || !s.Position.LegacyBasis || s.Position.Units != 10 || s.Position.Basis != 1000e9 {
		t.Fatal(s)
	}
}

func TestPartialStop(t *testing.T) {
	b := market(time.Now())
	s := longState()
	s.Position = Position{Lots: 5, LotSize: 10, Units: 50, Basis: 5000e9, Average: 100e9}
	s.StopID = "parent"
	s.StopOrder = newOrder("stop", "sell", "stop", 5)
	id := "child"
	stop := &pb.StopOrder{ExchangeOrderId: &id}
	b.Orders.State = reply[pb.GetOrderStateRequest](report(2, 90, 2, partial))
	b.triggered(t.Context(), &s, stop)
	b.triggered(t.Context(), &s, stop)

	if s.Child.Parent != "parent" || s.Position.Lots != 3 || s.StopOrder.Remaining != 3 ||
		s.Position.Realized != -202e9 {
		t.Fatal(s)
	}

	b.Orders.State = reply[pb.GetOrderStateRequest](report(5, 90, 5, filled))
	b.triggered(t.Context(), &s, stop)

	if s.Long || !s.StopOrder.Final || s.StopOrder.Remaining != 0 || s.Position.Realized != -505e9 {
		t.Fatal(s)
	}
}
