package engine

import (
	"context"
	"errors"
	"reflect"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"aprol/backend/internal/portfolio"
	"aprol/backend/internal/strategy/ema"
)

type Config struct {
	Sizing portfolio.Policy `json:"sizing"`
	ema.Periods
	StopBPS    int64  `json:"stopLossBps"`
	Multiplier int64  `json:"stopLossAtrMultiplier"`
	Account    string `json:"accountId"`
	UID        string `json:"uid"`
	MaxLotRub  int64  `json:"maxLotRub"`
}

type State struct {
	cancelEntry  bool
	Position     Position `json:"position"`
	Order        Order    `json:"order"`
	StopOrder    Order    `json:"stopOrder"`
	Child        Order    `json:"stopChild"`
	writes       *batch
	ReservedRisk int64 `json:"reservedRiskNano,string"`
	CycleBase    int64 `json:"cycleBaseNano,string"`

	Target   Target         `json:"target"`
	Plan     portfolio.Plan `json:"plan"`
	Asset    string         `json:"asset"`
	Reserved int64          `json:"reservedNano,string"`

	StopID     string `json:"stopOrderId"`
	StopKey    string `json:"stopRequestId"`
	StopStatus string `json:"stopStatus"`
	Step       int64  `json:"priceStepNano,string"`

	Distance   int64  `json:"stopDistanceNano,string"`
	EntryPrice string `json:"entryPrice"`
	StopPrice  string `json:"stopLossPrice"`
	Triggered  bool   `json:"stopTriggered"`
	Config
	Running   bool      `json:"running"`
	Long      bool      `json:"long"`
	Candle    time.Time `json:"candle"`
	RequestID string    `json:"requestId"`
	OrderID   string    `json:"orderId"`
	Pending   bool      `json:"pending"`
	Side      string    `json:"side"`
	Reason    string    `json:"reason"`
	Price     string    `json:"price"`
}

type Engine struct {
	db       *pgxpool.Pool
	endpoint string
	broker   Broker
}

func New(ctx context.Context, db *pgxpool.Pool, endpoint string, b Broker) (*Engine, error) {
	_, err := db.Exec(ctx, "INSERT INTO aprol.engine(endpoint) VALUES ($1) ON CONFLICT DO NOTHING", endpoint)
	if err != nil {
		return nil, err
	}

	if _, err = db.Exec(ctx, "SELECT 1 FROM aprol.engine_risk LIMIT 0"); err != nil {
		return nil, err
	}

	return &Engine{db: db, endpoint: endpoint, broker: b}, nil
}

type key struct{ Account, UID string }

type instance struct {
	*Engine
	key
}

func (e *Engine) instance(k key) instance { return instance{Engine: e, key: k} }

const instanceWhere = "endpoint=$1 AND account_id=$2 AND uid=$3"

func (i instance) read(ctx context.Context) (State, error) {
	var s State

	err := i.db.QueryRow(ctx, "SELECT state FROM aprol.engine_instances WHERE "+instanceWhere,
		i.endpoint, i.Account, i.UID).Scan(&s)

	return s, err
}

func (e *Engine) list(ctx context.Context) ([]State, error) {
	rows, err := e.db.Query(
		ctx,
		`SELECT state FROM aprol.engine_instances WHERE endpoint=$1 ORDER BY account_id,uid`,
		e.endpoint,
	)
	if err != nil {
		return nil, err
	}

	return pgx.CollectRows(rows, pgx.RowTo[State])
}

func (i instance) change(ctx context.Context, create bool, fn func(*State) error) (State, error) {
	return i.update(ctx, create, time.Time{}, func(s *State, _ *capital) error { return fn(s) })
}

type action func(*State, *capital) error

func (i instance) trading(ctx context.Context, now time.Time, fn action) (State, error) {
	return i.update(ctx, false, now, fn)
}

func (i instance) update(ctx context.Context, create bool, now time.Time, fn action) (State, error) {
	var s State

	err := pgx.BeginFunc(ctx, i.db, func(tx pgx.Tx) error {
		a, err := i.lockCapital(ctx, tx, now)
		if err != nil {
			return err
		}

		if create {
			_, err := tx.Exec(ctx, `INSERT INTO aprol.engine_instances(endpoint,account_id,uid,state)
 VALUES ($1,$2,$3,jsonb_build_object('accountId',$2::text,'uid',$3::text)) ON CONFLICT DO NOTHING`,
				i.endpoint, i.Account, i.UID)
			if err != nil {
				return err
			}
		}

		err = tx.QueryRow(ctx, "SELECT state FROM aprol.engine_instances WHERE "+instanceWhere+" FOR UPDATE",
			i.endpoint, i.Account, i.UID).Scan(&s)
		if err != nil {
			return err
		}

		s.Long = s.Position.Lots > 0

		prev := s

		// A migrated stop can trigger or be canceled on the first poll.
		if s.StopOrder.Key == "" {
			s.syncStop()
		}

		if err := fn(&s, a); err != nil {
			return err
		}

		s.Long = s.Position.Lots > 0
		if !s.Pending {
			s.Reserved = 0
			s.ReservedRisk = 0
		}

		if reflect.DeepEqual(prev, s) {
			return nil
		}

		if err := a.record(ctx, prev, &s); err != nil {
			return err
		}

		if err := i.persist(ctx, tx, prev, &s); err != nil {
			return err
		}

		_, err = tx.Exec(ctx, `WITH updated AS (
 UPDATE aprol.engine_instances SET state=$4 WHERE `+instanceWhere+` RETURNING endpoint,state)
 INSERT INTO aprol.engine_events(endpoint,state) SELECT endpoint,state FROM updated`,
			i.endpoint, i.Account, i.UID, s)

		return err
	})

	return s, err
}

var errConflict = errors.New("engine busy")

func (e *Engine) start(ctx context.Context, c Config) (State, error) {
	c.Periods = c.NormalizedPeriods()
	c.Sizing = c.Sizing.Defaults()

	return e.instance(key{c.Account, c.UID}).change(ctx, true, func(s *State) error {
		s.Periods = s.NormalizedPeriods()

		s.Sizing = s.Sizing.Defaults()
		if s.Running || s.Pending || s.Long && s.Config != c {
			return errConflict
		}

		s.Config = c
		s.Running = true
		s.Reason = "started"

		return nil
	})
}

func (i instance) stop(ctx context.Context) (State, error) {
	return i.change(ctx, false, func(s *State) error {
		s.Running = false
		s.Target.Queued = false
		s.Reason = "stopped"

		return nil
	})
}

func (e *Engine) stopAll(ctx context.Context) ([]State, error) {
	rows, err := e.db.Query(ctx, `WITH stopped AS (
 UPDATE aprol.engine_instances SET state=
 jsonb_set(state,'{target}',coalesce(state->'target','{}'::jsonb)||'{"queued":false}') ||
 '{"running":false,"reason":"stopped"}'::jsonb
 WHERE endpoint=$1 AND state @> '{"running":true}' RETURNING endpoint,state)
 INSERT INTO aprol.engine_events(endpoint,state) SELECT endpoint,state FROM stopped RETURNING state`, e.endpoint)
	if err != nil {
		return nil, err
	}

	return pgx.CollectRows(rows, pgx.RowTo[State])
}
