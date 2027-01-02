package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
)

func fakeStops() StopCalls {
	list := &pb.GetStopOrdersResponse{}
	o := &pb.StopOrder{StopOrderId: "broker-id", InstrumentUid: uid, Status: activeStop}

	return StopCalls{
		List: reply[pb.GetStopOrdersRequest](list),
		Post: func(
			_ context.Context, q *pb.PostStopOrderRequest, _ ...grpc.CallOption,
		) (*pb.PostStopOrderResponse, error) {
			list.StopOrders = []*pb.StopOrder{o}
			return &pb.PostStopOrderResponse{StopOrderId: o.StopOrderId}, nil
		},
		Cancel: func(
			_ context.Context, q *pb.CancelStopOrderRequest, _ ...grpc.CallOption,
		) (*pb.CancelStopOrderResponse, error) {
			o.Status = canceledStop
			return &pb.CancelStopOrderResponse{}, nil
		},
	}
}

func longState() State {
	return State{
		Position: Position{Lots: 1, Units: 10, LotSize: 10, Basis: 1000e9, Average: 100e9},
		Config:   Config{Account: "acc", UID: uid}, Long: true, RequestID: "buy-key", StopPrice: "96.500000000",
	}
}

func TestStopRetry(t *testing.T) {
	b := market(time.Now())
	s := longState()

	var first string

	b.Stops.Post = func(
		_ context.Context, q *pb.PostStopOrderRequest, _ ...grpc.CallOption,
	) (*pb.PostStopOrderResponse, error) {
		if q.Quantity != 1 || q.AccountId != "acc" || q.InstrumentId != uid || q.ConfirmMarginTrade ||
			nanos(q.StopPrice) != 96500000000 {
			t.Fatal(q)
		}

		if q.Direction != pb.StopOrderDirection_STOP_ORDER_DIRECTION_SELL ||
			q.StopOrderType != pb.StopOrderType_STOP_ORDER_TYPE_STOP_LOSS ||
			q.ExchangeOrderType != pb.ExchangeOrderType_EXCHANGE_ORDER_TYPE_MARKET ||
			q.ExpirationType != pb.StopOrderExpirationType_STOP_ORDER_EXPIRATION_TYPE_GOOD_TILL_CANCEL {
			t.Fatal(q)
		}

		if first == "" {
			first = q.OrderId
			return nil, errors.New("timeout")
		}

		if first != q.OrderId {
			t.Fatal("new key on retry")
		}

		return &pb.PostStopOrderResponse{StopOrderId: "id"}, nil
	}
	b.protect(t.Context(), &s)

	if s.StopStatus != "unconfirmed" || !uidPattern.MatchString(first) {
		t.Fatal(s)
	}

	s = longState()
	b.protect(t.Context(), &s)

	if s.StopID != "id" {
		t.Fatal(s)
	}
}

func TestActivationWinsCancellation(t *testing.T) {
	ctx := t.Context()
	s := longState()
	b := market(time.Now())
	b.protect(ctx, &s)

	id := "exchange-id"

	b.Stops.List = reply[pb.GetStopOrdersRequest](&pb.GetStopOrdersResponse{StopOrders: []*pb.StopOrder{{
		StopOrderId: s.StopID, InstrumentUid: uid, Status: executedStop, ExchangeOrderId: &id,
	}}})
	if b.release(ctx, &s) {
		t.Fatal("second sell allowed")
	}

	child := &pb.OrderState{}

	b.Orders.State = reply[pb.GetOrderStateRequest](child)
	if b.protected(ctx, &s) || !s.Triggered || !s.Long {
		t.Fatal(s)
	}

	child.LotsExecuted = 1
	child.AveragePositionPrice = &pb.MoneyValue{Units: 96}
	child.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL

	if b.protected(ctx, &s) || s.Long || s.StopID != "" || s.OrderID != id {
		t.Fatal(s)
	}
}

func TestMissingStopBlocksSale(t *testing.T) {
	b := market(time.Now())
	s := longState()

	s.StopID = "unknown"
	if b.protected(t.Context(), &s) || s.StopStatus != "unknown" {
		t.Fatal(s)
	}
}

func TestStopStep(t *testing.T) {
	s := State{Step: 10000000, Side: "buy", Distance: 123456789}
	s.setEntry(100e9)

	if s.StopPrice != "99.880000000" {
		t.Fatal(s)
	}
}

func TestRestoreAfterRejectedExit(t *testing.T) {
	b := market(time.Now())
	ctx := t.Context()
	s := longState()
	b.Positions = reply[pb.PositionsRequest](&pb.PositionsResponse{
		Securities: []*pb.PositionsSecurities{{InstrumentUid: uid, Balance: 10}},
	})
	b.protect(ctx, &s)

	original := s.StopKey
	if !b.release(ctx, &s) {
		t.Fatal(s)
	}

	s.Side = "sell"
	s.RequestID = "exit"
	s.Pending = true
	b.Orders.Post = reply[pb.PostOrderRequest](&pb.PostOrderResponse{})
	b.Orders.State = reply[pb.GetOrderStateRequest](&pb.OrderState{
		ExecutionReportStatus: pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_REJECTED,
	})
	b.send(ctx, &s, &pb.PostOrderRequest{}, time.Now())

	if !s.Long || s.Pending || s.StopStatus != "active" || s.StopKey == original {
		t.Fatal(s)
	}
}

func TestStoppedEngineKeepsProtection(t *testing.T) {
	b := market(time.Now())
	s := longState()
	ctx := t.Context()
	b.protect(ctx, &s)
	b.Stops.Post = nil

	b.Stops.Cancel = nil
	if !b.protected(ctx, &s) || s.StopID != "broker-id" || s.Running {
		t.Fatal(s)
	}
}
