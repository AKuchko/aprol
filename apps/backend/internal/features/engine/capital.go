package engine

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/risk"
)

type capital struct {
	instance
	tx            pgx.Tx
	limits        risk.Limits
	account       risk.Account
	fee, slippage int64
	observed      bool
}

var moscow = time.FixedZone("MSK", 3*3600)

// Every instrument acquires the account row before its own row. The lock
// covers the snapshot, decision and reservation, including across processes.
func (i instance) lockCapital(ctx context.Context, tx pgx.Tx, now time.Time) (*capital, error) {
	_, err := tx.Exec(ctx, `INSERT INTO aprol.engine_risk(endpoint,account_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`,
		i.endpoint, i.Account)
	if err != nil {
		return nil, err
	}

	a := &capital{instance: i, tx: tx}

	err = tx.QueryRow(ctx, `SELECT limits,fee_bps,slippage_bps,halted,losses,equity FROM aprol.engine_risk
 WHERE endpoint=$1 AND account_id=$2 FOR UPDATE`, i.endpoint, i.Account).Scan(&a.limits, &a.fee, &a.slippage,
		&a.account.Halted, &a.account.ConsecutiveLosses, &a.account.Equity)
	if err != nil || now.IsZero() {
		return a, err
	}

	return a, a.observe(ctx, now)
}

func (a *capital) observe(ctx context.Context, now time.Time) error {
	if a.broker.Portfolio == nil {
		return nil
	}

	rpc, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	data, err := a.broker.Portfolio(rpc, &pb.PortfolioRequest{AccountId: a.Account})
	if err != nil || data == nil || data.AccountId != "" && data.AccountId != a.Account {
		return nil
	}

	v := data.TotalAmountPortfolio

	balance := rubles(v)
	if balance == 0 && (v.GetCurrency() != "rub" || v.Units != 0 || v.Nano != 0) {
		return nil
	}

	next, err := a.account.Observe(a.limits, now.In(moscow), balance, 0)
	if err != nil {
		return nil
	}

	a.observed = true
	if a.account.Equity == next {
		return nil
	}

	a.account.Equity = next
	_, err = a.tx.Exec(ctx, `UPDATE aprol.engine_risk SET equity=$3 WHERE endpoint=$1 AND account_id=$2`,
		a.endpoint, a.Account, next)

	return err
}

func (a *capital) record(ctx context.Context, prev State, s *State) error {
	if !prev.Long && s.Long {
		s.CycleBase = prev.Position.Realized
	}

	if !prev.Long || s.Long {
		return nil
	}

	_, err := a.tx.Exec(ctx, `UPDATE aprol.engine_risk SET losses=CASE
 WHEN $3 THEN least(losses::bigint+1,2147483647) ELSE 0 END WHERE endpoint=$1 AND account_id=$2`,
		a.endpoint, a.Account, s.Position.Realized < s.CycleBase)

	return err
}

func (a *capital) snapshot(ctx context.Context, s *State, pos *pb.PositionsResponse) risk.Reason {
	if !a.observed || !s.verify(pos) {
		return risk.InvalidAccount
	}

	rows, err := a.tx.Query(ctx, `SELECT state FROM aprol.engine_instances WHERE endpoint=$1 AND account_id=$2`,
		a.endpoint, a.Account)
	if err != nil {
		return risk.InvalidAccount
	}

	states, err := pgx.CollectRows(rows, pgx.RowTo[State])
	if err != nil {
		return risk.InvalidAccount
	}

	if !a.funds(ctx, pos, states) {
		return risk.InvalidAccount
	}

	return a.collect(ctx, s, states, pos)
}

// Only offset broker blocks attributable to a matching live buy. Unknown
// requests retain their entire local reservation until reconciliation.
func (a *capital) funds(ctx context.Context, pos *pb.PositionsResponse, states []State) bool {
	list, err := a.broker.Orders.List(ctx, &pb.GetOrdersRequest{AccountId: a.Account})
	if err != nil || list == nil {
		return false
	}

	pending := map[string]State{}

	var reserved int64

	for _, s := range states {
		if s.UID == a.UID || !s.Pending || s.Side != "buy" {
			continue
		}

		pending[s.UID] = s

		reserved, err = sum(reserved, s.Reserved)
		if err != nil || s.Reserved <= 0 {
			return false
		}
	}

	blocked := available(&pb.PositionsResponse{Money: pos.Blocked})

	for _, o := range list.Orders {
		if o.Direction != pb.OrderDirection_ORDER_DIRECTION_BUY {
			continue
		}

		s, ok := pending[o.InstrumentUid]
		if !ok || !s.matchesBuy(o) {
			return false
		}

		delete(pending, s.UID)
		covered := min(blocked, s.Reserved, share(rubles(o.InitialOrderPrice), s.Order.Remaining, s.Order.Requested))
		blocked -= covered
		reserved -= covered
	}

	a.account.Cash = max(0, available(pos)-reserved)

	return true
}

func (a *capital) collect(ctx context.Context, s *State, states []State, pos *pb.PositionsResponse) risk.Reason {
	known := map[string]bool{}

	for _, other := range states {
		if other.UID == s.UID {
			other = *s
		}

		if other.Long {
			known[other.UID] = true
			if reason := a.holding(ctx, other, pos); reason != "" {
				return reason
			}
		}

		if other.UID != s.UID && other.Pending && other.Side == "buy" {
			if other.ReservedRisk <= 0 || !a.addRisk(other.ReservedRisk) {
				return risk.InvalidAccount
			}

			if !other.Long {
				a.account.Positions++
			}
		}
	}

	if !knownHoldings(pos, known) {
		return risk.Unprotected
	}

	return a.limits.Block(a.account)
}

func knownHoldings(pos *pb.PositionsResponse, known map[string]bool) bool {
	for _, sec := range pos.Securities {
		if !known[sec.InstrumentUid] && (sec.Balance != 0 || sec.Blocked != 0) {
			return false
		}
	}

	if len(pos.Futures) > 0 || len(pos.Options) > 0 {
		return false
	}

	return true
}

func (a *capital) addRisk(loss int64) bool {
	total, err := sum(a.account.OpenRisk, loss)
	a.account.OpenRisk = total

	return err == nil
}

func (a *capital) covered(ctx context.Context, s *State) bool {
	if s.StopID == "" || s.StopStatus != "active" || s.Triggered {
		return false
	}

	o := a.broker.lookupStop(ctx, s)

	return o.GetStatus() == activeStop && rawPrice(o.StopPrice) == nanos(stopQuote(s.StopPrice)) &&
		o.LotsRequested == s.Position.Lots &&
		o.Direction == pb.StopOrderDirection_STOP_ORDER_DIRECTION_SELL &&
		o.OrderType == pb.StopOrderType_STOP_ORDER_TYPE_STOP_LOSS
}

func (a *capital) holding(ctx context.Context, other State, pos *pb.PositionsResponse) risk.Reason {
	if !other.verify(pos) || !a.covered(ctx, &other) {
		return risk.Unprotected
	}

	if other.UID != a.UID {
		loss, ok := a.openLoss(other)
		if !ok || !a.addRisk(loss) {
			return risk.InvalidAccount
		}

		a.account.Positions++
	}

	return ""
}

func (a *capital) locked() bool {
	return !a.observed || a.limits.Block(a.account) != ""
}

func (s State) matchesBuy(o *pb.OrderState) bool {
	return s.OrderID != "" && s.OrderID == o.OrderId && s.Order.Executed == o.LotsExecuted &&
		s.Order.Requested > 0 && s.Order.Requested == o.LotsRequested &&
		s.Order.Remaining == s.Order.Requested-s.Order.Executed
}
