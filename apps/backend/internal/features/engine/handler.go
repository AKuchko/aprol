package engine

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"

	"aprol/backend/internal/apierror"
	"aprol/backend/internal/httpapi"
)

var uidPattern = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

func (e *Engine) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/engine", func(w http.ResponseWriter, r *http.Request) {
		s, err := e.list(r.Context())
		respond(w, s, err)
	})
	mux.HandleFunc("GET /api/v1/engine/events", func(w http.ResponseWriter, r *http.Request) {
		events, err := e.events(r.Context(), key{})
		respond(w, events, err)
	})
	mux.HandleFunc("POST /api/v1/engine/stop", func(w http.ResponseWriter, r *http.Request) {
		s, err := e.stopAll(r.Context())
		respond(w, s, err)
	})

	const path = "/api/v1/engine/{accountId}/{uid}"
	mux.HandleFunc("PUT "+path+"/target", e.target)
	mux.HandleFunc("GET "+path, e.scoped(func(ctx context.Context, i instance) (any, error) { return i.read(ctx) }))
	mux.HandleFunc(
		"POST "+path+"/stop",
		e.scoped(func(ctx context.Context, i instance) (any, error) { return i.stop(ctx) }),
	)
	mux.HandleFunc("GET "+path+"/events", e.scoped(func(ctx context.Context, i instance) (any, error) {
		return e.events(ctx, i.key)
	}))
	mux.HandleFunc("POST /api/v1/engine/start", func(w http.ResponseWriter, r *http.Request) {
		var c Config

		err := httpapi.Decode(r, &c)

		_, invalid := httpapi.ValidateAccountID(c.Account)
		if err != nil || invalid != nil || !uidPattern.MatchString(c.UID) || c.MaxLotRub < 1 ||
			c.MaxLotRub > 9_000_000_000 || !c.validStop() || !c.ValidPeriods() || !c.Sizing.Valid() {
			apierror.Error{
				Status:  400,
				Code:    "INVALID_REQUEST",
				Message: "Проверьте счёт, UID, лимиты, стоп, периоды EMA и sizing.",
			}.Write(
				w,
			)

			return
		}

		if e.broker.Orders.Post == nil {
			apierror.Error{Status: 503, Code: "BROKER_NOT_CONFIGURED", Message: "Брокер не подключён."}.Write(w)
			return
		}

		s, err := e.start(r.Context(), c)
		respond(w, s, err)
	})
}

type event struct {
	At    time.Time `json:"at"`
	State State     `json:"state"`
}

func (e *Engine) scoped(fn func(context.Context, instance) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httpapi.ValidateAccountID(r.PathValue("accountId"))

		uid := r.PathValue("uid")
		if err != nil || !uidPattern.MatchString(uid) {
			apierror.Error{Status: 400, Code: "INVALID_REQUEST", Message: "Проверьте счёт и UID."}.Write(w)
			return
		}

		result, err := fn(r.Context(), e.instance(key{id, uid}))
		respond(w, result, err)
	}
}

func (e *Engine) events(ctx context.Context, k key) ([]event, error) {
	rows, err := e.db.Query(ctx, `SELECT created_at,state FROM aprol.engine_events
 WHERE endpoint=$1 AND ($2::text='' OR (state->>'accountId'=$2 AND state->>'uid'=$3))
 ORDER BY id DESC LIMIT 100`, e.endpoint, k.Account, k.UID)
	if err != nil {
		return nil, err
	}

	return pgx.CollectRows(rows, pgx.RowToStructByPos[event])
}

func respond(w http.ResponseWriter, v any, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		apierror.Error{Status: 404, Code: "INSTANCE_NOT_FOUND", Message: "Инструмент не настроен."}.Write(w)
		return
	}

	if errors.Is(err, errConflict) {
		apierror.Error{Status: 409, Code: "ENGINE_BUSY", Message: "Проверьте состояние движка и позицию."}.Write(w)
		return
	}

	if err != nil {
		apierror.Error{Status: 503, Code: "ENGINE_UNAVAILABLE", Message: "Движок недоступен."}.Write(w)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Print("engine: failed to write response")
	}
}
