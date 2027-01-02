package engine

import (
	"math"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/portfolio"
	"aprol/backend/internal/risk"
)

func testCapital() capital {
	return capital{
		limits: risk.Limits{
			TradeBPS: 100, PortfolioBPS: 300, InstrumentBPS: 8000, DailyLossBPS: 200,
			WeeklyLossBPS: 500, DrawdownBPS: 1000, MaxPositions: 4, MaxConsecutiveLosses: 3,
		},
		account: risk.Account{
			Equity: risk.Equity{Current: 10000e9, DayStart: 10000e9, WeekStart: 10000e9, Peak: 10000e9},
			Cash:   10000e9,
		},
	}
}

func TestAggregateRisk(t *testing.T) {
	a := testCapital()
	s := longState()
	s.StopBPS = 200
	s.StopPrice = money(98e9)
	s.Step = 1e7
	s.Position.Lots = 3
	s.Position.Units = 30
	s.Position.Basis = 3000e9
	q := orderQuote{stopQuote("100"), 100e9}

	a.account.Cash = 2000e9
	if r := a.evaluate(s, q, 2); r.loss != 40e9 || r.cash != 2000e9 {
		t.Fatal(r)
	}

	a.account.Cash = 5000e9
	if r := a.evaluate(s, q, 3); r.reason != risk.TradeRisk {
		t.Fatal(r)
	}
	// A lower average moves the stop on all three original lots.
	q = orderQuote{stopQuote("95"), 95e9}
	if r := a.evaluate(s, q, 2); r.loss != 38e9 {
		t.Fatal(r)
	}

	a.account.OpenRisk = 210e9
	if r := a.evaluate(s, q, 2); r.reason != risk.PortfolioRisk {
		t.Fatal(r)
	}
}

func TestBondRisk(t *testing.T) {
	a := testCapital()
	a.fee, a.slippage = 10, 10
	s := State{Asset: "bond", Position: Position{LotSize: 1, Nominal: 1000e9}, Step: 1e7, Config: Config{StopBPS: 150}}

	q, err := bondQuote(99500000000, 1000e9, 12e9)
	if err != nil {
		t.Fatal(err)
	}
	// 99.5 points -> stop 98.01, or RUB 980.10. Dirty price RUB 1007.
	if r := a.evaluate(s, q, 1); r.cash != 1009014000000 || r.loss != 30928000000 {
		t.Fatal(r)
	}

	if r := a.evaluate(s, q, math.MaxInt64); r.reason != risk.InvalidEntry {
		t.Fatal(r)
	}
}

func TestRiskExecutionGuard(t *testing.T) {
	a := testCapital()
	s := State{
		Config:   Config{StopBPS: 200},
		Step:     1e7,
		Position: Position{LotSize: 10},
		Plan:     portfolio.Plan{Allowed: 3},
	}

	r := a.size(&s, orderQuote{stopQuote("100"), 100e9})
	if s.Plan.Allowed != 1 || s.Plan.Binding != "single_lot_execution" || r.loss != 20e9 {
		t.Fatal(s.Plan, r)
	}
}

func TestBrokerReservedFunds(t *testing.T) {
	a := testCapital()
	a.Engine = &Engine{broker: market(time.Now())}
	pos := &pb.PositionsResponse{
		Money:   []*pb.MoneyValue{{Currency: "rub", Units: 500}},
		Blocked: []*pb.MoneyValue{{Currency: "rub", Units: 1000}},
	}

	states := []State{{
		Config: Config{UID: uid}, Pending: true, Side: "buy", OrderID: "order", Reserved: 1002e9,
		Order: Order{Requested: 1, Remaining: 1},
	}}
	if !a.funds(t.Context(), pos, states) || a.account.Cash != 0 {
		t.Fatal(a.account)
	}

	a.broker.Orders.List = reply[pb.GetOrdersRequest](&pb.GetOrdersResponse{Orders: []*pb.OrderState{{
		Direction: pb.OrderDirection_ORDER_DIRECTION_BUY, InstrumentUid: uid, OrderId: "order", LotsRequested: 1,
		InitialOrderPrice: &pb.MoneyValue{Currency: "rub", Units: 1000},
	}}})
	if !a.funds(t.Context(), pos, states) || a.account.Cash != 498e9 {
		t.Fatal(a.account)
	}
}

func TestEnginePostgresLocks(t *testing.T) {
	if os.Getenv("APROL_ENGINE_TEST") != "1" {
		t.Skip("requires migrated test database")
	}

	ctx := t.Context()

	db, err := pgxpool.New(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	endpoint := "risk-" + time.Now().String()
	now := time.Date(2026, 1, 6, 10, 0, 0, 0, time.UTC)
	broker := market(now)
	broker.Orders.Post = reply[pb.PostOrderRequest](&pb.PostOrderResponse{})

	e, err := New(ctx, db, endpoint, broker)
	if err != nil {
		t.Fatal(err)
	}

	request(t, e, "start", config, 200)

	for n, tc := range []struct {
		equity int64
		reason string
	}{
		{10000, "halted"}, {8800, "daily_loss"}, {10000, "daily_loss"},
	} {
		_, err = db.Exec(ctx, "UPDATE aprol.engine_risk SET halted=$2 WHERE endpoint=$1", endpoint, n == 0)
		if err != nil {
			t.Fatal(err)
		}

		now = now.Add(2 * interval)
		broker.Candles = reply[pb.GetCandlesRequest](&pb.GetCandlesResponse{Candles: candles(now, 101)})
		broker.Portfolio = reply[pb.PortfolioRequest](&pb.PortfolioResponse{
			TotalAmountPortfolio: &pb.MoneyValue{Currency: "rub", Units: tc.equity},
		})

		restarted, err := New(ctx, db, endpoint, broker)
		if err != nil {
			t.Fatal(err)
		}

		if s := cycle(t, restarted, now); s.Pending || s.Reason != tc.reason {
			t.Fatal(s.Reason)
		}
	}

	var v risk.Equity

	err = db.QueryRow(ctx, "SELECT equity FROM aprol.engine_risk WHERE endpoint=$1", endpoint).Scan(&v)
	if err != nil || !v.DailyLocked || !v.WeeklyLocked || !v.DrawdownLocked || v.Peak != 10000e9 {
		t.Fatal(v, err)
	}
}

func TestEnginePostgresRiskCompetition(t *testing.T) {
	if os.Getenv("APROL_ENGINE_TEST") != "1" {
		t.Skip("requires migrated test database")
	}

	ctx := t.Context()

	db, err := pgxpool.New(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	endpoint := "risk-race-" + time.Now().String()

	var sent atomic.Int32

	broker := portfolioBroker(&sent)
	broker.Positions = reply[pb.PositionsRequest](&pb.PositionsResponse{
		Money: []*pb.MoneyValue{{Currency: "rub", Units: 5000}},
	})

	e, err := New(ctx, db, endpoint, broker)
	if err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{uid, secondUID} {
		_, err = e.start(ctx, Config{Account: "acc", UID: id, MaxLotRub: 1100, StopBPS: 150})
		if err != nil {
			t.Fatal(err)
		}
	}

	_, err = db.Exec(
		ctx,
		`UPDATE aprol.engine_risk SET limits=limits||'{"PortfolioBPS":30}' WHERE endpoint=$1`,
		endpoint,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err = e.cycle(ctx); err != nil {
		t.Fatal(err)
	}

	states, err := e.list(ctx)
	if err != nil || len(states) != 2 || sent.Load() != 1 {
		t.Fatal(err, sent.Load())
	}

	for _, s := range states {
		if !s.Pending && s.Reason != "portfolio_risk" {
			t.Fatal(s.Reason)
		}
	}
}
