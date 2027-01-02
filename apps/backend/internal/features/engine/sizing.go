package engine

import (
	"context"
	"math/big"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/portfolio"
	"aprol/backend/internal/risk"
)

// Round reservations up. All callers supply 0 <= n <= total.
func ceilRatio(value, n, total int64) int64 {
	v := new(big.Int).Mul(big.NewInt(value), big.NewInt(n))
	v.Add(v, big.NewInt(total-1))

	return v.Quo(v, big.NewInt(total)).Int64()
}

func (a *capital) expenses(value int64) (int64, error) {
	return sum(ceilRatio(value, a.fee, 10000), ceilRatio(value, a.slippage, 10000))
}

func (a *capital) openLoss(s State) (int64, bool) {
	p := s.Position

	stop, err := s.amount(nanos(stopQuote(s.StopPrice)), p.Lots)
	if err != nil || stop <= 0 || p.Basis <= 0 {
		return 0, false
	}

	mark, err := product(p.Mark, p.Units)
	if err != nil {
		return 0, false
	}

	value := max(p.Basis, mark)

	exit, err := a.expenses(value)
	if err != nil {
		return 0, false
	}

	loss, err := sum(max(0, value-stop), p.OpenFees, exit)

	return loss, err == nil
}

type reservation struct {
	cash, loss int64
	reason     risk.Reason
}

func (s State) projectedStop(basis, units int64) int64 {
	entry := basis / units

	if s.Asset == "bond" {
		if s.Position.Nominal <= 0 {
			return 0
		}

		v := new(big.Int).Mul(big.NewInt(entry), big.NewInt(100e9))
		v.Quo(v, big.NewInt(s.Position.Nominal))

		if !v.IsInt64() {
			return 0
		}

		entry = v.Int64()
	}

	s.setEntry(entry)

	return nanos(stopQuote(s.StopPrice))
}

// Reprice every lot at the projected common stop. Evaluate the entire
// instrument as one indivisible exposure, with only the increment charged to cash.
func (a *capital) evaluate(s State, q orderQuote, n int64) reservation {
	bad := reservation{reason: risk.InvalidEntry}

	p := s.Position
	if n <= 0 || p.LotSize <= 0 || s.Step <= 0 || q.cost <= 0 || nanos(q.price) <= 0 {
		return bad
	}

	units, err := product(n, p.LotSize)
	if err != nil {
		return bad
	}

	total, err := sum(p.Units, units)
	if err != nil {
		return bad
	}

	clean, err := product(nanos(q.price), units)
	if err != nil {
		return bad
	}

	basis, err := sum(p.Basis, clean)
	if err != nil {
		return bad
	}

	lots, err := sum(p.Lots, n)
	if err != nil {
		return bad
	}

	stop, err := s.amount(s.projectedStop(basis, total), lots)
	if err != nil || stop <= 0 || stop >= basis {
		return bad
	}

	added, err := product(q.cost, units)
	if err != nil {
		return bad
	}

	return a.price(s, q, added, stop)
}

func (a *capital) price(s State, q orderQuote, added, stop int64) reservation {
	bad := reservation{reason: risk.InvalidEntry}

	buy, err := a.expenses(added)
	if err != nil {
		return bad
	}

	cash, err := sum(added, buy)
	if err != nil {
		return bad
	}

	held, err := product(q.cost, s.Position.Units)
	if err != nil {
		return bad
	}

	value, err := sum(max(s.Position.Basis, held), added)
	if err != nil {
		return bad
	}

	exit, err := a.expenses(value)
	if err != nil {
		return bad
	}

	costs, err := sum(buy, exit, s.Position.OpenFees)
	if err != nil {
		return bad
	}

	// Accrued interest counts towards exposure. Do not rely on recovering it at exit.
	decision := a.limits.Evaluate(a.account, risk.Entry{
		Price: value, Stop: stop, LotSize: 1, CostsPerLot: costs, CashPerLot: cash, MaxLots: 1,
	})
	if decision.Lots == 0 {
		return reservation{reason: decision.Binding}
	}

	loss := decision.Risk

	if s.Long {
		old, ok := a.openLoss(s)
		if !ok {
			return bad
		}

		loss = max(1, loss-old)
	}

	return reservation{cash: cash, loss: loss}
}

func (a *capital) size(s *State, q orderQuote) reservation {
	low, high := int64(0), s.Plan.Allowed

	var (
		best   reservation
		reason risk.Reason
	)

	for low < high {
		mid := high - (high-low)/2

		r := a.evaluate(*s, q, mid)
		if r.reason != "" {
			high = mid - 1
			reason = r.reason

			continue
		}

		low = mid
		best = r
	}

	s.Plan.Limit(low, string(reason))
	// The stop replacement protocol must be in place before execution expands.
	s.Plan.Limit(1-s.Position.Lots, "single_lot_execution")

	if s.Plan.Allowed > 0 && low != s.Plan.Allowed {
		return a.evaluate(*s, q, s.Plan.Allowed)
	}

	return best
}

func (b Broker) entry(ctx context.Context, s *State, a *capital, target int64, q orderQuote,
	bars []*pb.HistoricCandle, closePrice *pb.Quotation, pos *pb.PositionsResponse,
) *pb.PostOrderRequest {
	lot := s.Position.LotSize
	s.Plan = s.Sizing.Allocate(target, portfolio.Capacity{
		Held: s.Position.Lots, LotSize: lot, UnitCost: q.cost,
		MaxLotRub: s.MaxLotRub, Cash: available(pos),
	})

	candidate := *s
	switch {
	case s.Plan.Allowed == 0:
	case a == nil:
		s.Plan.Limit(0, "invalid_account")
	case s.Step <= 0 || nanos(closePrice)%s.Step != 0:
		s.Plan.Limit(0, "invalid_price_step")
	case !candidate.distance(bars, nanos(closePrice)):
		s.Plan.Limit(0, "stop_unavailable")
	case !s.Long && !b.canProtect(ctx, s):
		s.Plan.Limit(0, s.Reason)
	default:
		if reason := a.snapshot(ctx, s, pos); reason != "" {
			s.Plan.Limit(0, string(reason))
			break
		}

		candidate.Plan = s.Plan
		r := a.size(&candidate, q)

		s.Plan = candidate.Plan
		if r.reason != "" {
			s.Plan.Limit(0, string(r.reason))
		}

		if s.Plan.Allowed > 0 {
			s.Distance = candidate.Distance
			s.Reserved, s.ReservedRisk = r.cash, r.loss

			return prepare(s, q)
		}
	}

	s.Reason = s.Plan.Binding

	return nil
}

func (a *capital) confirm(ctx context.Context, s *State, req *pb.PostOrderRequest) bool {
	pos, err := a.broker.Positions(ctx, &pb.PositionsRequest{AccountId: s.Account})
	if err != nil {
		s.Reason = "positions_unavailable"
		return false
	}

	if reason := a.snapshot(ctx, s, pos); reason != "" {
		s.Reason = string(reason)
		return false
	}

	q := orderQuote{req.Price, nanos(req.Price)}
	if s.Asset == "bond" {
		points := share(q.cost, 100e9, s.Position.Nominal)

		q, err = a.broker.quote(ctx, s, stopQuote(money(points)))
		if err != nil || nanos(q.price) != nanos(req.Price) {
			s.Reason = "price_unavailable"
			return false
		}
	}

	r := a.evaluate(*s, q, req.Quantity)
	if r.reason != "" {
		s.Reason = string(r.reason)
		return false
	}

	if r.cash > s.Reserved || r.loss > s.ReservedRisk {
		s.Reason = "reservation_changed"
		return false
	}

	return true
}
