package engine

import (
	"context"
	"reflect"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *State) syncOrders() {
	if s.Order.Key != "" && !s.Order.Final {
		if s.Order.ID == "" {
			s.Order.ID = s.OrderID
		}

		if !s.Pending {
			s.Order.Final = true
		}

		if s.Order.Executed == 0 && (s.Order.Status == "prepared" || s.Order.Status == "submitted") {
			s.Order.Status = s.Reason
		}
	}

	s.syncStop()
}

func (s *State) syncStop() {
	if s.StopKey == "" && s.StopID != "" {
		s.StopKey = "legacy:" + s.StopID
	}

	if s.StopKey != "" {
		if s.StopOrder.Key != s.StopKey {
			s.StopOrder = newOrder(s.StopKey, "sell", "stop", s.Position.Lots)
		}

		s.StopOrder.ID = s.StopID
		s.StopOrder.Status = s.StopStatus
	}
}

func (i instance) persist(ctx context.Context, tx pgx.Tx, prev State, s *State) error {
	oldStop := s.StopOrder
	s.syncOrders()

	if oldStop.Key != "" && oldStop.Key != s.StopOrder.Key {
		oldStop.Status = "replaced"

		oldStop.Updated = time.Now().UTC()
		if err := i.storeOrder(ctx, tx, &oldStop); err != nil {
			return err
		}
	}

	for _, pair := range [][2]*Order{
		{&prev.Order, &s.Order}, {&prev.StopOrder, &s.StopOrder}, {&prev.Child, &s.Child},
	} {
		o := pair[1]
		if o.Key == "" || reflect.DeepEqual(pair[0], o) {
			continue
		}

		o.Updated = time.Now().UTC()
		if err := i.storeOrder(ctx, tx, o); err != nil {
			return err
		}
	}

	if s.writes == nil {
		return nil
	}

	for _, f := range s.writes.fills {
		_, err := tx.Exec(ctx, `INSERT INTO aprol.engine_fills
 (endpoint,account_id,execution_id,request_key,lots,amount_nano,fees_nano,executed_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, i.endpoint, i.Account, f.id, s.writes.key, f.lots, f.amount, f.fees, f.at)
		if err != nil {
			return err
		}
	}

	s.writes = nil

	return nil
}

func (i instance) storeOrder(ctx context.Context, tx pgx.Tx, o *Order) error {
	tag, err := tx.Exec(ctx, `INSERT INTO aprol.engine_orders AS old
 (endpoint,account_id,uid,request_key,broker_id,parent_stop_id,side,purpose,requested,executed,
 status,amount_nano,fees_nano,created_at,updated_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
 ON CONFLICT(endpoint,account_id,request_key) DO UPDATE SET
 broker_id=excluded.broker_id, executed=excluded.executed, status=excluded.status,
 amount_nano=excluded.amount_nano,fees_nano=excluded.fees_nano,updated_at=excluded.updated_at
 WHERE old.uid=excluded.uid AND old.side=excluded.side AND old.executed<=excluded.executed
 AND old.requested=excluded.requested AND (old.broker_id='' OR old.broker_id=excluded.broker_id)`,
		i.endpoint, i.Account, i.UID, o.Key, o.ID, o.Parent, o.Side, o.Purpose, o.Requested, o.Executed,
		o.Status, o.Amount, o.Fees, o.Created, o.Updated)
	if err != nil {
		return err
	}

	if tag.RowsAffected() != 1 {
		return errAccounting
	}

	return nil
}
