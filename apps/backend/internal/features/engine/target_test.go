package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/portfolio"
)

func putTarget(t *testing.T, e *Engine, body string, want int) State {
	t.Helper()

	mux := http.NewServeMux()
	e.Register(mux)

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("PUT", "/api/v1/engine/acc/"+uid+"/target", strings.NewReader(body)))

	if w.Code != want {
		t.Fatalf("%d: %s", w.Code, w.Body)
	}

	var s State
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}

	return s
}

func TestTargetInputs(t *testing.T) {
	for _, body := range []string{
		`{"revision":1}`, `{"revision":1,"targetLots":-1}`, `{"targetLots":0}`,
		`{"revision":1,"targetLots":1.5}`, `{"revision":1,"targetLots":null}`,
	} {
		putTarget(t, &Engine{}, body, 400)
	}

	for _, cfg := range []string{`"initialLots":5,"maxPositionLots":4`, `"exitBps":10001`, `"maxOrderRub":-1`} {
		request(t, &Engine{}, "start", strings.TrimSuffix(config, "}")+`,"sizing":{`+cfg+"}}", 400)
	}
}

func TestExecutionGuard(t *testing.T) {
	now := time.Now()
	b := market(now)
	b.Positions = reply[pb.PositionsRequest](&pb.PositionsResponse{
		Money: []*pb.MoneyValue{{Units: 5000, Currency: "rub"}},
	})
	s := State{Running: true, Config: Config{
		Account: "acc", UID: uid, MaxLotRub: 1100,
		Sizing: portfolio.Policy{Initial: 3, Add: 2, Maximum: 5},
	}}

	req := b.decide(t.Context(), &s, now)
	if req.GetQuantity() != 1 || s.Plan.Requested != 3 || s.Plan.Allowed != 1 ||
		s.Plan.Binding != "single_lot_execution" {
		t.Fatal(s)
	}

	if s.setTarget(1, 0) == nil {
		t.Fatal("pending conflict")
	}

	s.Pending = false
	if b.decide(t.Context(), &s, now) != nil {
		t.Fatal("duplicate candle")
	}

	s.Long = true
	s.Position = Position{Lots: 1, Units: 10, LotSize: 10}
	s.Candle = time.Time{}

	b.Positions = reply[pb.PositionsRequest](&pb.PositionsResponse{
		Money:      []*pb.MoneyValue{{Units: 5000, Currency: "rub"}},
		Securities: []*pb.PositionsSecurities{{InstrumentUid: uid, Balance: 10}},
	})
	if b.decide(t.Context(), &s, now) != nil || s.Plan.Requested != 2 || s.Plan.Allowed != 0 {
		t.Fatal(s)
	}
}

func TestEnginePostgresTarget(t *testing.T) {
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
	b.Orders.Post = reply[pb.PostOrderRequest](&pb.PostOrderResponse{})

	e, err := New(ctx, db, "target-"+time.Now().String(), b)
	if err != nil {
		t.Fatal(err)
	}

	putTarget(t, e, `{"revision":1,"targetLots":1}`, 404)
	request(t, e, "start", config, 200)

	first := `{"revision":1,"targetLots":1}`
	second := `{"revision":2,"targetLots":0}`

	putTarget(t, e, first, 200)
	putTarget(t, e, first, 200)
	putTarget(t, e, `{"revision":1,"targetLots":0}`, 409)
	putTarget(t, e, second, 200)
	putTarget(t, e, first, 409)

	s := cycle(t, e, now)
	if s.Pending || s.Target.Queued || s.Plan.Target != 0 {
		t.Fatal(s)
	}

	if putTarget(t, e, second, 200).Target.Queued {
		t.Fatal("replayed consumed target")
	}

	events, err := e.events(ctx, key{"acc", uid})
	if err != nil || len(events) != 4 {
		t.Fatal(err, len(events))
	}

	putTarget(t, e, `{"revision":3,"targetLots":1}`, 200)

	stopped, err := e.stopAll(ctx)
	if err != nil || len(stopped) != 1 || stopped[0].Target.Queued {
		t.Fatal(stopped, err)
	}
}

func TestManualExitOverridesBuy(t *testing.T) {
	now := time.Now()
	b := market(now)
	b.Positions = reply[pb.PositionsRequest](&pb.PositionsResponse{
		Securities: []*pb.PositionsSecurities{{InstrumentUid: uid, Balance: 10}},
	})
	s := longState()

	s.Running = true
	if err := s.setTarget(1, 0); err != nil {
		t.Fatal(err)
	}

	req := b.decide(t.Context(), &s, now)
	if req.GetDirection() != pb.OrderDirection_ORDER_DIRECTION_SELL || req.GetQuantity() != 1 || s.Target.Queued {
		t.Fatal(s, req)
	}
}
