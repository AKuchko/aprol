package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"

	"aprol/backend/internal/httpapi"
	"aprol/backend/internal/strategy/ema"
)

const uid = "e6123145-9665-43e0-8413-cd61b8aa9b13"

func candles(now time.Time, price int64) []*pb.HistoricCandle {
	var data []*pb.HistoricCandle
	for i := 22; i > 0; i-- {
		data = append(data, &pb.HistoricCandle{
			IsComplete: true, Time: timestamppb.New(now.Add(-time.Duration(i) * interval)),
			Close: &pb.Quotation{Units: 100}, High: &pb.Quotation{Units: 101}, Low: &pb.Quotation{Units: 99},
		})
	}

	data[21].Close.Units = price

	return data
}

func TestSignal(t *testing.T) {
	now := time.Now()
	for price, want := range map[int64]string{101: "buy", 99: "sell", 100: "hold"} {
		data := candles(now, price)

		data = append(data, &pb.HistoricCandle{Close: &pb.Quotation{Units: 1}})
		if _, got := signal(data, now, ema.Periods{}); got != want {
			t.Errorf("%d: %s", price, got)
		}

		if c, _ := signal(data, now.Add(interval), ema.Periods{}); c != nil {
			t.Fatal("stale signal")
		}

		if c, _ := signal(data[:21], now, ema.Periods{}); c != nil {
			t.Fatal("not warmed up")
		}
	}
}

func reply[Q, R any](v *R) httpapi.RPC[Q, R] {
	return func(context.Context, *Q, ...grpc.CallOption) (*R, error) { return v, nil }
}

func market(now time.Time) Broker {
	var b Broker

	b.Portfolio = reply[pb.PortfolioRequest](
		&pb.PortfolioResponse{TotalAmountPortfolio: &pb.MoneyValue{Currency: "rub", Units: 10000}},
	)

	b.Stops = fakeStops()
	b.Status = reply[pb.GetTradingStatusRequest](&pb.GetTradingStatusResponse{
		TradingStatus:            pb.SecurityTradingStatus_SECURITY_TRADING_STATUS_NORMAL_TRADING,
		MarketOrderAvailableFlag: true, ApiTradeAvailableFlag: true, LimitOrderAvailableFlag: true,
	})
	b.Instrument = reply[pb.InstrumentRequest](&pb.InstrumentResponse{Instrument: &pb.Instrument{
		MinPriceIncrement: &pb.Quotation{Nano: 10000000},
		Uid:               uid, Currency: "rub", Lot: 10, InstrumentKind: pb.InstrumentType_INSTRUMENT_TYPE_SHARE,
	}})
	b.Positions = reply[pb.PositionsRequest](
		&pb.PositionsResponse{Money: []*pb.MoneyValue{{Currency: "rub", Units: 2000}}},
	)
	b.Candles = reply[pb.GetCandlesRequest](&pb.GetCandlesResponse{Candles: candles(now, 101)})
	b.Orders.List = reply[pb.GetOrdersRequest](&pb.GetOrdersResponse{})

	return b
}

func TestLimits(t *testing.T) {
	now := time.Now()
	b := market(now)

	s := State{Config: Config{Account: "a", UID: uid, MaxLotRub: 1009}}
	if b.decide(t.Context(), &s, now, nil) != nil || s.Reason != "lot_limit" {
		t.Fatal(s)
	}

	s.MaxLotRub = 1010
	if b.decide(t.Context(), &s, now, nil) != nil {
		t.Fatal("duplicate candle")
	}

	s.Candle = time.Time{}

	b.Positions = reply[pb.PositionsRequest](&pb.PositionsResponse{})
	if b.decide(t.Context(), &s, now, nil) != nil || s.Reason != "insufficient_cash" {
		t.Fatal(s)
	}

	s.Long = true

	s.Position = Position{Lots: 1, Units: 10, LotSize: 10}
	if b.decide(t.Context(), &s, now, nil) != nil || s.Reason != "position_mismatch" {
		t.Fatal(s)
	}

	b.Status = reply[pb.GetTradingStatusRequest](&pb.GetTradingStatusResponse{})
	if b.decide(t.Context(), &s, now, nil) != nil || s.Reason != "market_closed" {
		t.Fatal(s)
	}
}

func request(t *testing.T, e *Engine, path, body string, want int) State {
	t.Helper()

	mux := http.NewServeMux()
	e.Register(mux)

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/engine/"+path, strings.NewReader(body)))

	if w.Code != want {
		t.Fatalf("%s: %d %s", path, w.Code, w.Body)
	}

	var s State
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}

	return s
}

func TestControls(t *testing.T) {
	request(t, &Engine{}, "start", "{}", 400)
	request(t, &Engine{}, "start", strings.Replace(config, "}", `,"emaFast":20,"emaSlow":10}`, 1), 400)
	request(t, &Engine{}, "start", config, 503)
}

const config = `{"accountId":"acc","uid":"` + uid + `","maxLotRub":1100}`

func cycle(t *testing.T, e *Engine, now time.Time) State {
	t.Helper()

	i := e.instance(key{"acc", uid})
	if err := i.tick(t.Context(), now); err != nil {
		t.Fatal(err)
	}

	s, err := i.read(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func TestEnginePostgres(t *testing.T) {
	if os.Getenv("APROL_ENGINE_TEST") != "1" {
		t.Skip("requires migrated test database")
	}

	ctx := t.Context()

	db, err := pgxpool.New(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC().Truncate(interval)
	b := market(now)

	var sent []*pb.PostOrderRequest

	b.Orders.Post = func(
		_ context.Context, q *pb.PostOrderRequest, _ ...grpc.CallOption,
	) (*pb.PostOrderResponse, error) {
		sent = append(sent, q)
		return nil, errors.New("lost response")
	}
	endpoint := "test-" + time.Now().String()

	e, err := New(ctx, db, endpoint, b)
	if err != nil {
		t.Fatal(err)
	}

	request(t, e, "start", config, 200)
	request(t, e, "start", config, 409)

	s := cycle(t, e, now)
	if !s.Pending || len(sent) != 1 || sent[0].Direction != pb.OrderDirection_ORDER_DIRECTION_BUY {
		t.Fatal(s)
	}

	b.Orders.State = reply[pb.GetOrderStateRequest](&pb.OrderState{
		ExecutionReportStatus: pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL,
		LotsExecuted:          1,
		AveragePositionPrice:  &pb.MoneyValue{Units: 100},
	})

	e, err = New(ctx, db, endpoint, b)
	if err != nil {
		t.Fatal(err)
	}

	if s = cycle(t, e, now); !s.Long || s.Pending || len(sent) != 1 || s.StopID != "broker-id" {
		t.Fatal(s)
	}

	haltAccount(t, db, endpoint)

	next := now.Add(interval)
	e.broker.Positions = reply[pb.PositionsRequest](&pb.PositionsResponse{
		Securities: []*pb.PositionsSecurities{{InstrumentUid: uid, Balance: 10}},
	})
	e.broker.Candles = reply[pb.GetCandlesRequest](&pb.GetCandlesResponse{Candles: candles(next, 99)})

	s = cycle(t, e, next)
	if !s.Pending || len(sent) != 2 || sent[1].Direction != pb.OrderDirection_ORDER_DIRECTION_SELL {
		t.Fatal(s)
	}

	cycle(t, e, next)
	request(t, e, "acc/"+uid+"/stop", "", 200)

	checkEvents(t, e)
}

func checkEvents(t *testing.T, e *Engine) {
	t.Helper()

	events, err := e.events(t.Context(), key{})
	if err != nil || len(events) < 6 || events[0].State.Running || events[0].State.Long {
		t.Fatal(err, events)
	}
}

func TestCancelAndConfirm(t *testing.T) {
	now := time.Now()
	for _, running := range []bool{false, true} {
		s := State{
			Pending:   true,
			Running:   running,
			RequestID: "key",
			Side:      "sell",
			Long:      true,
			Position:  Position{Lots: 1, Units: 10, LotSize: 10},
			Candle:    now.Add(-interval),
		}
		if running {
			s.Candle = now.Add(-2 * interval)
		}

		b := market(now)
		result := &pb.OrderState{ExecutionReportStatus: pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_NEW}
		b.Orders.State = reply[pb.GetOrderStateRequest](result)
		b.Orders.Cancel = func(
			_ context.Context, q *pb.CancelOrderRequest, _ ...grpc.CallOption,
		) (*pb.CancelOrderResponse, error) {
			if q.OrderId != "key" || q.GetOrderIdType() != pb.OrderIdType_ORDER_ID_TYPE_REQUEST {
				t.Fatal(q)
			}

			return &pb.CancelOrderResponse{}, nil
		}
		b.reconcile(t.Context(), &s, now)

		if !s.Pending || s.Reason != "cancel_requested" {
			t.Fatal(s)
		}

		result.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED

		b.reconcile(t.Context(), &s, now)

		if s.Pending || !s.Long {
			t.Fatal(s)
		}
	}
}

func haltAccount(t *testing.T, db *pgxpool.Pool, endpoint string) {
	t.Helper()

	_, err := db.Exec(t.Context(), "UPDATE aprol.engine_risk SET halted=true WHERE endpoint=$1", endpoint)
	if err != nil {
		t.Fatal(err)
	}
}
