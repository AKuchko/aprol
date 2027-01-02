package engine

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

func (e *Engine) cycle(ctx context.Context) error {
	rows, err := e.db.Query(ctx, `SELECT account_id,uid FROM aprol.engine_instances
 WHERE endpoint=$1 AND (state @> '{"running":true}' OR state @> '{"long":true}' OR state @> '{"pending":true}')
 ORDER BY (state @> '{"pending":true}') DESC,(state @> '{"long":true}') DESC,account_id,uid`, e.endpoint)
	if err != nil {
		return err
	}

	keys, err := pgx.CollectRows(rows, pgx.RowToStructByPos[key])
	if err != nil {
		return err
	}
	// Leave connections for HTTP control and authentication. Cycles never overlap.
	slots := make(chan struct{}, 4)

	var wg sync.WaitGroup

	failures := make([]error, len(keys))
	for n, k := range keys {
		if ctx.Err() != nil {
			break
		}

		slots <- struct{}{}

		wg.Go(func() {
			defer func() { <-slots }()

			failures[n] = e.instance(k).tick(ctx, time.Now().UTC())
		})
	}

	wg.Wait()

	return errors.Join(failures...)
}
