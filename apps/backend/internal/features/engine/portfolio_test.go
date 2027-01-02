package engine

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
)

const secondUID = "12345678-9665-43e0-8413-cd61b8aa9b13"

func TestBondPrices(t *testing.T) {
	b := market(time.Now())
	b.Bond = reply[pb.InstrumentRequest](&pb.BondResponse{Instrument: &pb.Bond{
		Uid: uid, Currency: "rub", Nominal: &pb.MoneyValue{Units: 1000, Currency: "rub"},
		AciValue: &pb.MoneyValue{Units: 12, Nano: 500000000, Currency: "rub"},
	}})
	s := State{Asset: "bond", Config: Config{Account: "acc", UID: uid, MaxLotRub: 1000}}

	quote, err := b.quote(t.Context(), &s, &pb.Quotation{Units: 99, Nano: 500000000})
	if err != nil || nanos(quote.price) != 995e9 || quote.cost != 1007500000000 {
		t.Fatal(quote, err)
	}

	pos := &pb.PositionsResponse{Money: []*pb.MoneyValue{{Units: 2000, Currency: "rub"}}}

	s.Plan = s.plan(1, quote, 1, available(pos))
	if s.Plan.Allowed != 0 || s.Plan.Binding != "lot_limit" {
		t.Fatal(s)
	}

	s.MaxLotRub = 1010

	s.Plan = s.plan(1, quote, 1, available(pos))

	s.Reserved, s.ReservedRisk = quote.cost, 1

	req := prepare(&s, quote)
	if req.GetPriceType() != pb.PriceType_PRICE_TYPE_CURRENCY || s.Reserved != quote.cost {
		t.Fatal(req, s)
	}

	if _, err := bondQuote(1, 1, 0); err == nil {
		t.Fatal("unrepresentable price")
	}
}

func portfolioBroker(counter *atomic.Int32) Broker {
	now := time.Now().UTC().Truncate(interval)
	b := market(now)
	b.Instrument = func(
		_ context.Context, q *pb.InstrumentRequest, _ ...grpc.CallOption,
	) (*pb.InstrumentResponse, error) {
		return &pb.InstrumentResponse{Instrument: &pb.Instrument{
			Uid: q.Id, Currency: "rub", Lot: 10, InstrumentKind: pb.InstrumentType_INSTRUMENT_TYPE_ETF,
			MinPriceIncrement: &pb.Quotation{Nano: 10000000},
		}}, nil
	}
	b.Orders.Post = func(
		_ context.Context, _ *pb.PostOrderRequest, _ ...grpc.CallOption,
	) (*pb.PostOrderResponse, error) {
		counter.Add(1)
		return nil, errors.New("lost response")
	}

	return b
}

func TestEnginePostgresPortfolio(t *testing.T) {
	if os.Getenv("APROL_ENGINE_TEST") != "1" {
		t.Skip("requires migrated test database")
	}

	ctx := t.Context()

	db, err := pgxpool.New(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	endpoint := "portfolio-" + time.Now().String()

	defer func() {
		for _, table := range []string{"engine_events", "engine_instances", "engine"} {
			if _, err := db.Exec(ctx, "DELETE FROM aprol."+table+" WHERE endpoint=$1", endpoint); err != nil {
				t.Error(err)
			}
		}
	}()

	var sent atomic.Int32

	b := portfolioBroker(&sent)

	e, err := New(ctx, db, endpoint, b)
	if err != nil {
		t.Fatal(err)
	}

	for _, k := range []key{{"a", uid}, {"a", secondUID}, {"b", uid}} {
		_, err = e.start(ctx, Config{Account: k.Account, UID: k.UID, MaxLotRub: 1100, StopBPS: 150})
		if err != nil {
			t.Fatal(err)
		}
	}

	if err = e.cycle(ctx); err != nil {
		t.Fatal(err)
	}

	if sent.Load() != 2 {
		t.Fatalf("expected one purchase per account, got %d", sent.Load())
	}

	restarted, err := New(ctx, db, endpoint, b)
	if err != nil {
		t.Fatal(err)
	}

	verifyPortfolio(t, restarted)
}

func verifyPortfolio(t *testing.T, e *Engine) {
	t.Helper()
	ctx := t.Context()

	states, err := e.list(ctx)
	if err != nil || len(states) != 3 {
		t.Fatal(err, states)
	}

	if states[0].Pending == states[1].Pending || !states[2].Pending {
		t.Fatal(states)
	}

	verifyReservations(t, states)
	request(t, e, "a/"+uid+"/stop", "", 200)

	other, err := e.instance(key{"b", uid}).read(ctx)
	if err != nil || !other.Running {
		t.Fatal(err, other)
	}

	events, err := e.events(ctx, key{"a", uid})
	if err != nil || len(events) == 0 {
		t.Fatal(err)
	}

	for _, v := range events {
		if v.State.Account != "a" || v.State.UID != uid {
			t.Fatal(v)
		}
	}

	stopped, err := e.stopAll(ctx)
	if err != nil || len(stopped) != 2 {
		t.Fatal(err, stopped)
	}
}

func TestInstanceValidation(t *testing.T) {
	mux := http.NewServeMux()
	new(Engine).Register(mux)

	for _, path := range []string{"acc/bad", "bad!/" + uid} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/engine/"+path, nil))

		if w.Code != 400 {
			t.Fatal(w.Code)
		}
	}
}

func TestBondStopPoints(t *testing.T) {
	b := market(time.Now())
	s := longState()
	s.Asset = "bond"
	b.Stops.Post = func(
		_ context.Context, q *pb.PostStopOrderRequest, _ ...grpc.CallOption,
	) (*pb.PostStopOrderResponse, error) {
		if q.PriceType != pb.PriceType_PRICE_TYPE_POINT || nanos(q.StopPrice) != 96500000000 {
			t.Fatal(q)
		}

		return &pb.PostStopOrderResponse{StopOrderId: "bond-stop"}, nil
	}
	b.protect(t.Context(), &s)

	if s.StopID != "bond-stop" {
		t.Fatal(s)
	}
}

func verifyReservations(t *testing.T, states []State) {
	t.Helper()

	for _, state := range states {
		if state.Pending && (state.Reserved <= 1010e9 || state.ReservedRisk <= 0) {
			t.Fatal(state)
		}
	}
}
