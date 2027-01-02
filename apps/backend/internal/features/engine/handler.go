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
		s, err := e.read(r.Context())
		respond(w, s, err)
	})
	mux.HandleFunc("GET /api/v1/engine/events", func(w http.ResponseWriter, r *http.Request) {
		events, err := e.events(r.Context())
		respond(w, events, err)
	})
	mux.HandleFunc("POST /api/v1/engine/stop", func(w http.ResponseWriter, r *http.Request) {
		s, err := e.stop(r.Context())
		respond(w, s, err)
	})
	mux.HandleFunc("POST /api/v1/engine/start", func(w http.ResponseWriter, r *http.Request) {
		var c Config

		err := httpapi.Decode(r, &c)

		_, invalid := httpapi.ValidateAccountID(c.Account)
		if err != nil || invalid != nil || !uidPattern.MatchString(c.UID) || c.MaxLotRub < 1 ||
			c.MaxLotRub > 9_000_000_000 || !c.validStop() {
			apierror.Error{
				Status:  400,
				Code:    "INVALID_REQUEST",
				Message: "Проверьте счёт, UID, лимит и параметры стоп-лосса.",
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

func (e *Engine) events(ctx context.Context) ([]event, error) {
	rows, err := e.db.Query(ctx, `SELECT created_at,state FROM aprol.engine_events
 WHERE endpoint=$1 ORDER BY id DESC LIMIT 100`, e.endpoint)
	if err != nil {
		return nil, err
	}

	return pgx.CollectRows(rows, pgx.RowToStructByPos[event])
}

func respond(w http.ResponseWriter, v any, err error) {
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
