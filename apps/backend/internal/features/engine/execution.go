package engine

import (
	"context"
	"fmt"
	"slices"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

type batch struct {
	key   string
	fills []fill
}

func newOrder(key, side, purpose string, lots int64) Order {
	now := time.Now().UTC()

	return Order{
		Key: key, Side: side, Purpose: purpose, Requested: lots, Remaining: lots,
		Status: "prepared", Created: now, Updated: now,
	}
}

func (s *State) beginOrder(lots int64) {
	purpose := "entry"

	switch {
	case s.Side == "buy" && s.Position.Lots > 0:
		purpose = "increase"
	case s.Side == "sell" && lots < s.Position.Lots:
		purpose = "reduce"
	case s.Side == "sell":
		purpose = "exit"
	}

	s.Order = newOrder(s.RequestID, s.Side, purpose, lots)
	s.Order.InitialReserve = s.Reserved
	s.Order.InitialRisk = s.ReservedRisk
}

func terminal(status pb.OrderExecutionReportStatus) bool {
	switch status {
	case pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL,
		pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED,
		pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_REJECTED:
		return true
	default:
		return false
	}
}

func fee(m *pb.MoneyValue) (int64, error) {
	if m == nil {
		return 0, nil
	}

	if m.Currency != "" && m.Currency != "rub" || m.Units < 0 || m.Nano < 0 || m.Nano >= 1e9 ||
		m.Units > 9_000_000_000 {
		return 0, errAccounting
	}

	return m.Units*1e9 + int64(m.Nano), nil
}

func totalFees(res *pb.OrderState) (int64, error) {
	commission, err := fee(res.ExecutedCommission)
	if err != nil {
		return 0, err
	}

	service, err := fee(res.ServiceCommission)
	if err != nil {
		return 0, err
	}

	return sum(commission, service)
}

// Prices from order reports and market data are in points for bonds.
// PnL uses clean ruble amounts, without interest or coupon cash flows.
func (s *State) amount(price, lots int64) (int64, error) {
	if price <= 0 || s.Position.LotSize <= 0 {
		return 0, errAccounting
	}

	if s.Asset == "bond" {
		q, err := bondQuote(price, s.Position.Nominal, 0)
		if err != nil {
			return 0, err
		}

		price = q.cost
	}

	units, err := product(lots, s.Position.LotSize)
	if err != nil {
		return 0, err
	}

	return product(price, units)
}

func rawPrice(m *pb.MoneyValue) int64 {
	return nanos(&pb.Quotation{Units: m.GetUnits(), Nano: m.GetNano()})
}

func (s *State) stages(o *Order, res *pb.OrderState, now time.Time) ([]fill, error) {
	var result []fill

	left := res.LotsExecuted - o.Executed
	ids := slices.Clone(o.TradeIDs)

	for _, stage := range res.Stages {
		id := stage.GetTradeId()
		if id == "" {
			return nil, nil
		}

		if slices.Contains(ids, id) {
			continue
		}

		if stage.Quantity <= 0 || stage.Quantity > left {
			return nil, errAccounting
		}

		amount, err := s.amount(rawPrice(stage.Price), stage.Quantity)
		if err != nil {
			return nil, err
		}

		at := now
		if stage.ExecutionTime.IsValid() {
			at = stage.ExecutionTime.AsTime()
		}

		result = append(result, fill{id: "trade:" + id, lots: stage.Quantity, amount: amount, at: at})
		ids = append(ids, id)
		left -= stage.Quantity
	}

	if left != 0 {
		return nil, errAccounting
	}

	o.TradeIDs = ids

	return result, nil
}

func (s *State) deltas(o *Order, res *pb.OrderState, now time.Time) ([]fill, error) {
	lots := res.LotsExecuted - o.Executed

	fees, err := totalFees(res)
	if err != nil {
		return nil, err
	}

	fees = max(fees, o.Fees) - o.Fees
	if lots == 0 && fees == 0 {
		return nil, nil
	}

	if lots > 0 && len(res.Stages) > 0 && !o.Aggregate {
		fills, err := s.stages(o, res, now)
		if err != nil {
			return nil, err
		}

		if len(fills) > 0 {
			fills[len(fills)-1].fees = fees
			return fills, nil
		}
	}

	f := fill{lots: lots, fees: fees, at: now, id: fmt.Sprintf("cum:%s:%d:%d", o.Key, res.LotsExecuted, o.Fees+fees)}
	if lots > 0 {
		total, err := s.cumulativeAmount(res)
		if err != nil || total <= o.Amount {
			return nil, errAccounting
		}

		f.amount = total - o.Amount
		o.Aggregate = true
	}

	return []fill{f}, nil
}

func (s *State) cumulativeAmount(res *pb.OrderState) (int64, error) {
	if s.Asset != "bond" && rubles(res.ExecutedOrderPrice) > 0 {
		return rubles(res.ExecutedOrderPrice), nil
	}

	return s.amount(rawPrice(res.AveragePositionPrice), res.LotsExecuted)
}

func (o Order) accepts(res *pb.OrderState) bool {
	if res.OrderId != "" && o.ID != "" && res.OrderId != o.ID {
		return false
	}

	if res.LotsRequested != 0 && res.LotsRequested != o.Requested {
		return false
	}

	if res.LotsExecuted > o.Requested || res.LotsExecuted < 0 {
		return false
	}

	if res.ExecutionReportStatus == pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL &&
		res.LotsExecuted != o.Requested {
		return false
	}

	return res.Direction == pb.OrderDirection_ORDER_DIRECTION_UNSPECIFIED ||
		res.Direction == pb.OrderDirection_ORDER_DIRECTION_BUY && o.Side == "buy" ||
		res.Direction == pb.OrderDirection_ORDER_DIRECTION_SELL && o.Side == "sell"
}

// Validate the complete update before exposing the new position. Cumulative
// snapshots are monotonically increasing even when delivered out of order.
func (s *State) account(o *Order, res *pb.OrderState, now time.Time) error {
	if !o.accepts(res) {
		return errAccounting
	}

	if res.LotsExecuted < o.Executed || o.Final {
		return nil
	}

	next := *o
	pos := s.Position

	fills, err := s.deltas(&next, res, now)
	if err != nil {
		return err
	}

	for _, f := range fills {
		if err := pos.apply(o.Side, f); err != nil {
			return err
		}

		next.Amount, err = sum(next.Amount, f.amount)
		if err != nil {
			return err
		}

		next.Fees += f.fees
		next.Executed += f.lots
	}

	if res.OrderId != "" {
		next.ID = res.OrderId
	}

	next.Remaining = next.Requested - next.Executed

	next.Final = terminal(res.ExecutionReportStatus)
	if next.Executed == 0 || next.Final || len(fills) > 0 {
		next.Status = res.ExecutionReportStatus.String()
	}

	if len(fills) > 0 {
		s.writes = &batch{key: o.Key, fills: fills}
		s.Position = pos
		s.Long = pos.Lots > 0
	}

	*o = next

	return nil
}

func (b Broker) metadata(ctx context.Context, s *State) bool {
	data, err := b.Instrument(ctx, &pb.InstrumentRequest{IdType: pb.InstrumentIdType_INSTRUMENT_ID_TYPE_UID, Id: s.UID})
	if err != nil || data.GetInstrument().GetUid() != s.UID || data.Instrument.Lot <= 0 ||
		!s.setAsset(data.Instrument.InstrumentKind) {
		s.Reason = "instrument_unavailable"
		return false
	}

	return b.configureLot(ctx, s, int64(data.Instrument.Lot))
}
