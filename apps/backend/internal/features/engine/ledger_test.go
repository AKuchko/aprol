package engine

import (
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

func TestEnginePostgresLedger(t *testing.T) {
	if os.Getenv("APROL_ENGINE_TEST") != "1" {
		t.Skip("requires migrated test database")
	}

	ctx := t.Context()

	db, err := pgxpool.New(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	endpoint := "ledger-" + now.String()
	broker := market(now)
	broker.Orders.Post = reply[pb.PostOrderRequest](&pb.PostOrderResponse{})
	broker.Positions = reply[pb.PositionsRequest](&pb.PositionsResponse{
		Money: []*pb.MoneyValue{{Units: 10000, Currency: "rub"}},
	})

	e, err := New(ctx, db, endpoint, broker)
	if err != nil {
		t.Fatal(err)
	}

	request(t, e, "start", config, 200)
	i := e.instance(key{"acc", uid})

	_, err = i.change(ctx, false, func(s *State) error {
		s.Side = "buy"
		s.RequestID = "test-entry"
		s.Pending = true
		s.Position.LotSize = 10
		s.Reserved = 5000e9
		s.Candle = now
		s.beginOrder(5)

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, r := range []*pb.OrderState{
		report(2, 100, 2, partial), report(2, 100, 2, partial), report(4, 105, 4, partial), report(4, 105, 4, canceled),
	} {
		restarted, err := New(ctx, db, endpoint, broker)
		if err != nil {
			t.Fatal(err)
		}

		_, err = restarted.instance(i.key).change(ctx, false, func(s *State) error {
			broker.settle(ctx, s, now, nil, r)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	assertLedger(t, i)
}

func assertLedger(t *testing.T, i instance) {
	t.Helper()
	ctx := t.Context()

	var count, lots, amount, fees int64

	err := i.db.QueryRow(ctx, `SELECT count(*),sum(lots),sum(amount_nano),sum(fees_nano)
 FROM aprol.engine_fills WHERE endpoint=$1`, i.endpoint).Scan(&count, &lots, &amount, &fees)
	if err != nil || count != 2 || lots != 4 || amount != 4200e9 || fees != 4e9 {
		t.Fatal(err, count, lots, amount, fees)
	}

	s, err := i.read(ctx)
	if err != nil || s.Position.Lots != 4 || s.Pending || !s.Long || s.Order.Remaining != 1 || s.Reserved != 0 {
		t.Fatal(err, s)
	}

	var remaining int64

	err = i.db.QueryRow(ctx, "SELECT remaining FROM aprol.engine_orders WHERE endpoint=$1", i.endpoint).Scan(&remaining)
	if err != nil || remaining != 1 {
		t.Fatal(remaining, err)
	}
}

func TestEnginePostgresDuplicateTrade(t *testing.T) {
	if os.Getenv("APROL_ENGINE_TEST") != "1" {
		t.Skip("requires migrated test database")
	}

	ctx := t.Context()

	db, err := pgxpool.New(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()

	e, err := New(ctx, db, "dedup-"+now.String(), market(now))
	if err != nil {
		t.Fatal(err)
	}

	for n, k := range []key{{"a", uid}, {"a", secondUID}, {"b", uid}} {
		i := e.instance(k)

		_, err = i.change(ctx, true, func(s *State) error {
			s.Position.LotSize = 10
			s.Order = newOrder(k.UID, "buy", "entry", 1)
			r := report(1, 100, 1, filled)
			r.Stages = []*pb.OrderStage{{TradeId: "shared", Quantity: 1, Price: &pb.MoneyValue{Units: 100}}}

			return s.account(&s.Order, r, now)
		})
		if (n == 1) != (err != nil) {
			t.Fatalf("instance %d: %v", n, err)
		}
	}

	states, err := e.list(ctx)
	if err != nil || len(states) != 2 {
		t.Fatal(err, states)
	}
}
