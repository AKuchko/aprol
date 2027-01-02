package engine

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"aprol/backend/internal/features/orders"
	"aprol/backend/internal/httpapi"
	"aprol/backend/internal/portfolio"
)

type Broker struct {
	Portfolio  httpapi.RPC[pb.PortfolioRequest, pb.PortfolioResponse]
	Prices     httpapi.RPC[pb.GetLastPricesRequest, pb.GetLastPricesResponse]
	Bond       httpapi.RPC[pb.InstrumentRequest, pb.BondResponse]
	Stops      StopCalls
	Orders     orders.Calls
	Instrument httpapi.RPC[pb.InstrumentRequest, pb.InstrumentResponse]
	Positions  httpapi.RPC[pb.PositionsRequest, pb.PositionsResponse]
	Status     httpapi.RPC[pb.GetTradingStatusRequest, pb.GetTradingStatusResponse]
	Candles    httpapi.RPC[pb.GetCandlesRequest, pb.GetCandlesResponse]
}

func (e *Engine) Run(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		if err := e.cycle(ctx); err != nil && ctx.Err() == nil {
			log.Print("engine: failed to persist cycle")
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (e instance) tick(parent context.Context, now time.Time) error {
	dbctx, done := context.WithTimeout(parent, 14*time.Second)
	defer done()

	ctx, cancel := context.WithTimeout(dbctx, 12*time.Second)
	defer cancel()

	var req *pb.PostOrderRequest

	state, err := e.trading(dbctx, now, func(s *State, a *capital) error {
		if s.Pending && s.Side == "buy" && a.locked() {
			s.cancelEntry = true
		}

		ready := e.broker.refresh(ctx, s, now)
		s.cancelEntry = false
		e.broker.mark(ctx, s)

		if !ready {
			return nil
		}

		if s.Running && !now.Before(s.Candle.Add(2*interval)) {
			req = e.broker.decide(ctx, s, now, a)
		}

		return nil
	})
	if err != nil || req == nil || !state.Pending {
		return err
	}

	return e.dispatch(dbctx, req, now)
}

// The request ID is durable before dispatch. Never repost after an ambiguous response.
func (e instance) dispatch(dbctx context.Context, req *pb.PostOrderRequest, now time.Time) error {
	deadline, _ := dbctx.Deadline()

	ctx, cancel := context.WithDeadline(dbctx, deadline.Add(-time.Second))
	defer cancel()

	_, err := e.trading(dbctx, now, func(s *State, a *capital) error {
		if !s.Pending || s.RequestID != req.OrderId {
			return nil
		}

		if !s.Running || time.Until(deadline) < 4*time.Second {
			s.Pending = false
			return nil
		}

		if s.Side == "buy" && !a.confirm(ctx, s, req) {
			s.Pending = false
			return nil
		}

		if s.Side == "sell" && !e.broker.release(ctx, s) {
			s.Pending = false
			return nil
		}

		e.broker.send(ctx, s, req, now)

		return nil
	})

	return err
}

func (b Broker) reconcile(ctx context.Context, s *State, now time.Time) {
	req := &pb.GetOrderStateRequest{
		AccountId: s.Account, OrderId: s.RequestID,
		OrderIdType: pb.OrderIdType_ORDER_ID_TYPE_REQUEST.Enum(),
	}

	if s.Asset == "bond" {
		req.PriceType = pb.PriceType_PRICE_TYPE_POINT
	}

	res, err := b.Orders.State(ctx, req)
	if err != nil || res == nil {
		s.Reason = "awaiting_confirmation"
		return
	}

	if res.InstrumentUid != "" && res.InstrumentUid != s.UID ||
		res.OrderRequestId != "" && res.OrderRequestId != s.RequestID {
		s.Reason = "order_mismatch"
		return
	}

	b.settle(ctx, s, now, req, res)
}

func (b Broker) settle(ctx context.Context, s *State, now time.Time, req *pb.GetOrderStateRequest, res *pb.OrderState) {
	if s.Order.Key == "" {
		// Only pre-migration requests lack an order snapshot. They always requested one lot.
		s.beginOrder(1)
		s.Order.ID = s.OrderID
	}

	previous := s.Order.Executed

	if err := s.account(&s.Order, res, now); err != nil {
		s.Reason = "order_mismatch"
		return
	}

	s.OrderID = s.Order.ID
	s.Pending = !s.Order.Final

	s.Reason = s.Order.Status
	if s.Order.Executed > previous {
		s.afterFill()
	}

	if !s.Pending {
		s.Reserved = 0
		s.ReservedRisk = 0

		return
	}

	if s.Side == "buy" {
		s.Reserved = ceilRatio(s.Order.InitialReserve, s.Order.Remaining, s.Order.Requested)
		s.ReservedRisk = ceilRatio(s.Order.InitialRisk, s.Order.Remaining, s.Order.Requested)
	}

	if !s.Running || s.cancelEntry || now.Sub(s.Candle) >= 2*interval {
		_, err := b.Orders.Cancel(
			ctx,
			&pb.CancelOrderRequest{AccountId: s.Account, OrderId: req.OrderId, OrderIdType: req.OrderIdType},
		)
		if err != nil {
			s.Reason = "cancel_failed"
		} else {
			s.Reason = "cancel_requested"
		}
	}
}

func (b Broker) ready(ctx context.Context, s *State) (int64, string) {
	status, err := b.Status(ctx, &pb.GetTradingStatusRequest{InstrumentId: &s.UID})
	if err != nil {
		return 0, "status_unavailable"
	}

	if !tradable(status) {
		return 0, "market_closed"
	}

	data, err := b.Instrument(ctx, &pb.InstrumentRequest{Id: s.UID, IdType: pb.InstrumentIdType_INSTRUMENT_ID_TYPE_UID})
	if err != nil {
		return 0, "instrument_unavailable"
	}

	i := data.GetInstrument()
	if i == nil || i.Uid != s.UID || i.Currency != "rub" || i.Lot <= 0 ||
		!s.setAsset(i.InstrumentKind) {
		return 0, "unsupported_instrument"
	}

	s.Step = nanos(i.MinPriceIncrement)
	if s.Step == 0 {
		return 0, "price_step_unavailable"
	}

	active, err := b.Orders.List(ctx, &pb.GetOrdersRequest{AccountId: s.Account})
	if err != nil || active == nil {
		return 0, "orders_unavailable"
	}

	for _, o := range active.Orders {
		if o.InstrumentUid == s.UID || o.InstrumentUid == "" {
			return 0, "active_order"
		}
	}

	return int64(i.Lot), ""
}

func (b Broker) decide(ctx context.Context, s *State, now time.Time, a *capital) *pb.PostOrderRequest {
	lot, reason := b.ready(ctx, s)
	if reason != "" {
		s.Reason = reason
		return nil
	}

	pos, err := b.Positions(ctx, &pb.PositionsRequest{AccountId: s.Account})
	if err != nil || pos == nil || pos.LimitsLoadingInProgress {
		s.Reason = "positions_unavailable"
		return nil
	}

	if !b.configureLot(ctx, s, lot) || !s.verify(pos) {
		s.Reason = "position_mismatch"
		return nil
	}

	return b.strategy(ctx, s, now, a, pos)
}

func (b Broker) strategy(
	ctx context.Context,
	s *State,
	now time.Time,
	a *capital,
	pos *pb.PositionsResponse,
) *pb.PostOrderRequest {
	data, err := b.Candles(ctx, &pb.GetCandlesRequest{
		InstrumentId: &s.UID, From: timestamppb.New(now.Add(-24 * time.Hour)),
		To: timestamppb.New(now), Interval: pb.CandleInterval_CANDLE_INTERVAL_5_MIN,
	})
	if err != nil {
		s.Reason = "candles_unavailable"
		return nil
	}

	candle, side := signal(data.GetCandles(), now, s.Periods)
	if candle == nil {
		s.Reason = side
		return nil
	}

	if !candle.Time.AsTime().After(s.Candle) {
		return nil
	}

	s.Candle = candle.Time.AsTime()

	target := s.goal(side)

	s.Plan = portfolio.Plan{Target: target, Side: "hold", Binding: "hold"}
	if target == s.heldLots() {
		s.Reason = "hold"
		return nil
	}

	quote, err := b.quote(ctx, s, candle.Close)
	if err != nil {
		s.Reason = "price_unavailable"
		s.Plan.Binding = s.Reason

		return nil
	}

	if target > s.heldLots() {
		return b.entry(ctx, s, a, target, quote, data.GetCandles(), candle.Close, pos)
	}

	s.Plan = s.plan(target, quote, s.Position.LotSize, available(pos))
	if s.Plan.Allowed == 0 {
		s.Reason = s.Plan.Binding
		return nil
	}

	return prepare(s, quote)
}

func prepare(s *State, quote orderQuote) *pb.PostOrderRequest {
	price := quote.price

	side := s.Plan.Side
	if s.Pending || s.Plan.Allowed != 1 || side != "buy" && side != "sell" || s.Long != (side == "sell") {
		s.Reason = "execution_blocked"
		return nil
	}

	direction := pb.OrderDirection_ORDER_DIRECTION_SELL
	if side == "buy" {
		direction = pb.OrderDirection_ORDER_DIRECTION_BUY

		if s.Reserved <= 0 || s.ReservedRisk <= 0 {
			s.Reason = "missing_reservation"
			return nil
		}
	}

	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		s.Reason = "id_unavailable"
		return nil
	}

	id[6] = id[6]&15 | 64
	id[8] = id[8]&63 | 128
	s.RequestID = fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
	s.OrderID = ""
	s.Pending = true
	s.Side = side
	s.Price = fmt.Sprintf("%d.%09d", price.Units, price.Nano)
	s.Reason = "prepared"
	s.beginOrder(s.Plan.Allowed)

	req := &pb.PostOrderRequest{
		InstrumentId: s.UID, AccountId: s.Account, OrderId: s.RequestID, Quantity: s.Plan.Allowed,
		Price: price, Direction: direction, OrderType: pb.OrderType_ORDER_TYPE_LIMIT,
	}
	if s.Asset == "bond" {
		req.PriceType = pb.PriceType_PRICE_TYPE_CURRENCY
	}

	if side == "sell" {
		req.TimeInForce = pb.TimeInForceType_TIME_IN_FORCE_FILL_AND_KILL
	}

	return req
}

func tradable(status *pb.GetTradingStatusResponse) bool {
	return status.GetApiTradeAvailableFlag() && status.GetLimitOrderAvailableFlag() &&
		status.GetTradingStatus() == pb.SecurityTradingStatus_SECURITY_TRADING_STATUS_NORMAL_TRADING
}

func (b Broker) send(ctx context.Context, s *State, req *pb.PostOrderRequest, now time.Time) {
	res, err := b.Orders.Post(ctx, req)
	if err != nil {
		switch grpcstatus.Code(err) {
		case codes.InvalidArgument, codes.PermissionDenied, codes.Unauthenticated, codes.FailedPrecondition:
			s.Pending = false
			s.Running = false

			s.Reason = "submission_rejected"
			if s.Long {
				b.protect(ctx, s)
			}
		default:
			s.Reason = "submission_unknown"
		}

		return
	}

	s.OrderID = res.GetOrderId()

	s.Reason = "submitted"
	if res.GetLotsExecuted() > 0 || s.Side == "sell" {
		b.reconcile(ctx, s, now)

		if s.Long && !s.Pending {
			b.protect(ctx, s)
		}
	}
}
