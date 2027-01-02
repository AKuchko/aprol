package engine

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Config struct {
	StopBPS    int64  `json:"stopLossBps"`
	Multiplier int64  `json:"stopLossAtrMultiplier"`
	Account    string `json:"accountId"`
	UID        string `json:"uid"`
	MaxLotRub  int64  `json:"maxLotRub"`
}

type State struct {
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

	return &Engine{db: db, endpoint: endpoint, broker: b}, nil
}

func (e *Engine) read(ctx context.Context) (State, error) {
	var s State

	err := e.db.QueryRow(ctx, "SELECT state FROM aprol.engine WHERE endpoint=$1", e.endpoint).Scan(&s)

	return s, err
}

// Serialize decisions and control requests across server instances.
func (e *Engine) change(ctx context.Context, fn func(*State) error) (State, error) {
	var s State

	err := pgx.BeginFunc(ctx, e.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, "SELECT state FROM aprol.engine WHERE endpoint=$1 FOR UPDATE", e.endpoint).Scan(&s)
		if err != nil {
			return err
		}

		prev := s
		if err := fn(&s); err != nil {
			return err
		}

		if prev == s {
			return nil
		}

		_, err = tx.Exec(ctx, `WITH updated AS (
 UPDATE aprol.engine SET state=$2 WHERE endpoint=$1 RETURNING endpoint,state)
 INSERT INTO aprol.engine_events(endpoint,state) SELECT endpoint,state FROM updated`, e.endpoint, s)

		return err
	})

	return s, err
}

var errConflict = errors.New("engine busy")

func (e *Engine) start(ctx context.Context, c Config) (State, error) {
	return e.change(ctx, func(s *State) error {
		if s.Running || s.Pending || s.Long && s.Config != c {
			return errConflict
		}

		if s.Account != c.Account || s.UID != c.UID {
			if s.Long {
				return errConflict
			}

			*s = State{}
		}

		s.Config = c
		s.Running = true
		s.Reason = "started"

		return nil
	})
}

func (e *Engine) stop(ctx context.Context) (State, error) {
	return e.change(ctx, func(s *State) error {
		s.Running = false
		s.Reason = "stopped"

		return nil
	})
}
