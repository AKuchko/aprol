package engine

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math/big"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

type StopCalls struct {
	Post   httpapi.RPC[pb.PostStopOrderRequest, pb.PostStopOrderResponse]
	List   httpapi.RPC[pb.GetStopOrdersRequest, pb.GetStopOrdersResponse]
	Cancel httpapi.RPC[pb.CancelStopOrderRequest, pb.CancelStopOrderResponse]
}

const (
	activeStop   = pb.StopOrderStatusOption_STOP_ORDER_STATUS_ACTIVE
	canceledStop = pb.StopOrderStatusOption_STOP_ORDER_STATUS_CANCELED
	executedStop = pb.StopOrderStatusOption_STOP_ORDER_STATUS_EXECUTED
	expiredStop  = pb.StopOrderStatusOption_STOP_ORDER_STATUS_EXPIRED
)

func (s *State) clearStop() {
	if s.StopOrder.Key != "" && !s.StopOrder.Final {
		s.StopOrder.Final = true
		s.StopOrder.Status = "canceled"
	}

	s.StopID = ""
	s.StopKey = ""
	s.StopStatus = ""
}

// Reconstruct the same idempotency key even if the transaction fails after the RPC.
func stopKey(seed string) string {
	id := sha256.Sum256([]byte("aprol:stop:" + seed))
	id[6] = id[6]&15 | 80
	id[8] = id[8]&63 | 128

	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:16])
}

func stopQuote(value string) *pb.Quotation {
	p, ok := new(big.Rat).SetString(value)
	if !ok {
		return nil
	}

	p.Mul(p, big.NewRat(1e9, 1))

	if !p.IsInt() || !p.Num().IsInt64() || p.Sign() <= 0 {
		return nil
	}

	n := p.Num().Int64()

	return &pb.Quotation{Units: n / 1e9, Nano: int32(n % 1e9)}
}

func (b Broker) canProtect(ctx context.Context, s *State) bool {
	list, err := b.Stops.List(ctx, &pb.GetStopOrdersRequest{AccountId: s.Account, Status: activeStop})
	if err != nil || list == nil {
		s.Reason = "stops_unavailable"
		return false
	}

	for _, o := range list.StopOrders {
		if o.InstrumentUid == s.UID || o.InstrumentUid == "" {
			s.Reason = "existing_stop"
			return false
		}
	}

	return true
}

func (b Broker) protect(ctx context.Context, s *State) {
	if s.Position.Lots <= 0 {
		return
	}

	if s.StopKey == "" {
		s.StopKey = stopKey(s.RequestID)
	}

	price := stopQuote(s.StopPrice)
	if price == nil {
		s.StopStatus = "unprotected"
		s.Reason = "invalid_stop_price"

		return
	}

	req := &pb.PostStopOrderRequest{
		AccountId: s.Account, InstrumentId: s.UID, Quantity: s.Position.Lots, OrderId: s.StopKey,
		StopPrice: price, Direction: pb.StopOrderDirection_STOP_ORDER_DIRECTION_SELL,
		StopOrderType:     pb.StopOrderType_STOP_ORDER_TYPE_STOP_LOSS,
		ExpirationType:    pb.StopOrderExpirationType_STOP_ORDER_EXPIRATION_TYPE_GOOD_TILL_CANCEL,
		ExchangeOrderType: pb.ExchangeOrderType_EXCHANGE_ORDER_TYPE_MARKET,
	}
	if s.Asset == "bond" {
		req.PriceType = pb.PriceType_PRICE_TYPE_POINT
	}

	res, err := b.Stops.Post(ctx, req)
	if err != nil || res.GetStopOrderId() == "" {
		s.StopStatus = "unconfirmed"
		s.Reason = "stop_submission_unconfirmed"

		return
	}

	s.StopID = res.StopOrderId
	s.StopStatus = "active"
	s.Reason = "stop_accepted"
}

func (b Broker) lookupStop(ctx context.Context, s *State) *pb.StopOrder {
	list, err := b.Stops.List(ctx, &pb.GetStopOrdersRequest{
		AccountId: s.Account, Status: pb.StopOrderStatusOption_STOP_ORDER_STATUS_ALL,
	})
	if err == nil {
		for _, o := range list.GetStopOrders() {
			if o.StopOrderId == s.StopID && o.InstrumentUid == s.UID {
				return o
			}
		}
	}

	s.StopStatus = "unknown"
	s.Reason = "stop_state_unknown"

	return nil
}

func (b Broker) protected(ctx context.Context, s *State) bool {
	if s.StopID == "" {
		if !b.ownsLot(ctx, s) {
			return false
		}

		b.protect(ctx, s)

		return false
	}

	order := b.lookupStop(ctx, s)
	switch order.GetStatus() {
	case activeStop:
		s.StopStatus = "active"
		return true
	case executedStop:
		b.triggered(ctx, s, order)
	case canceledStop, expiredStop:
		b.replace(ctx, s)
	default:
		s.StopStatus = "unknown"
		s.Reason = "stop_state_unknown"
	}

	return false
}

func (b Broker) replace(ctx context.Context, s *State) {
	s.StopStatus = "unprotected"
	if !b.ownsLot(ctx, s) || !b.canProtect(ctx, s) {
		return
	}

	s.StopKey = stopKey(s.StopID)
	s.StopID = ""
	s.Triggered = false
	b.protect(ctx, s)
}

func (b Broker) ownsLot(ctx context.Context, s *State) bool {
	return b.audit(ctx, s)
}

func (b Broker) triggered(ctx context.Context, s *State, o *pb.StopOrder) {
	s.Triggered = true
	s.StopStatus = "triggered"
	s.Reason = "stop_awaiting_fill"

	id := o.GetExchangeOrderId()
	if id == "" {
		b.audit(ctx, s)
		return
	}

	if s.Child.Parent != s.StopID {
		s.Child = newOrder("child:"+id, "sell", "stop_exit", s.Position.Lots)
		s.Child.Parent = s.StopID
		s.Child.ID = id
	}

	if s.Child.ID != id {
		s.Reason = "order_mismatch"
		return
	}

	req := &pb.GetOrderStateRequest{
		AccountId: s.Account, OrderId: id,
		OrderIdType: pb.OrderIdType_ORDER_ID_TYPE_EXCHANGE.Enum(),
	}
	if s.Asset == "bond" {
		req.PriceType = pb.PriceType_PRICE_TYPE_POINT
	}

	child, err := b.Orders.State(ctx, req)
	if err != nil || child == nil {
		return
	}

	if child.InstrumentUid != "" && child.InstrumentUid != s.UID ||
		s.account(&s.Child, child, time.Now().UTC()) != nil {
		s.Reason = "order_mismatch"
		return
	}

	s.StopOrder.Executed = s.Child.Executed

	s.StopOrder.Remaining = s.Child.Remaining
	if !s.Long {
		s.Side = "sell"
		s.OrderID = id
		s.StopOrder.Final = true
		s.StopOrder.Status = "executed"
		s.afterFill()
		s.Reason = "stop_filled"

		return
	}

	if s.Child.Final {
		b.replace(ctx, s)
	}
}

// A successful cancellation request alone does not exclude concurrent activation.
func (b Broker) release(ctx context.Context, s *State) bool {
	if s.StopID == "" || s.StopStatus != "active" {
		return false
	}

	_, err := b.Stops.Cancel(ctx, &pb.CancelStopOrderRequest{AccountId: s.Account, StopOrderId: s.StopID})
	if err != nil {
		s.Reason = "stop_cancel_unconfirmed"
		s.StopStatus = "unknown"

		return false
	}

	o := b.lookupStop(ctx, s)
	if o.GetStatus() != canceledStop {
		s.Reason = "stop_cancel_unconfirmed"
		s.StopStatus = "unknown"

		return false
	}

	if !b.ownsLot(ctx, s) {
		s.StopStatus = "unprotected"
		return false
	}

	s.clearStop()
	s.StopStatus = "exiting"

	return ctx.Err() == nil
}
