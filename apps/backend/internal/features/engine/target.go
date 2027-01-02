package engine

import (
	"context"
	"net/http"

	"aprol/backend/internal/apierror"
	"aprol/backend/internal/httpapi"
	"aprol/backend/internal/portfolio"
)

// Target is a one-shot instruction for the next unprocessed candle.
type Target struct {
	Revision int64 `json:"revision"`
	Lots     int64 `json:"targetLots"`
	Queued   bool  `json:"queued"`
}

func (s *State) setTarget(revision, lots int64) error {
	if revision == s.Target.Revision && lots == s.Target.Lots {
		return nil
	}

	if !s.Running || s.Pending || revision <= s.Target.Revision || revision-s.Target.Revision != 1 ||
		lots > s.Sizing.Defaults().Maximum {
		return errConflict
	}

	s.Target = Target{Revision: revision, Lots: lots, Queued: true}
	s.Reason = "target_queued"

	return nil
}

func (e *Engine) target(w http.ResponseWriter, r *http.Request) {
	var cmd struct {
		Revision int64  `json:"revision"`
		Lots     *int64 `json:"targetLots"`
	}
	if httpapi.Decode(r, &cmd) != nil || cmd.Lots == nil || *cmd.Lots < 0 || cmd.Revision <= 0 {
		apierror.Error{Status: 400, Code: "INVALID_REQUEST", Message: "Укажите revision и targetLots."}.Write(w)
		return
	}

	e.scoped(func(ctx context.Context, i instance) (any, error) {
		return i.change(ctx, false, func(s *State) error { return s.setTarget(cmd.Revision, *cmd.Lots) })
	})(w, r)
}

func (s *State) heldLots() int64 {
	if s.Long {
		return 1
	}

	return 0
}

func (s *State) goal(signal string) int64 {
	if s.Target.Queued {
		s.Target.Queued = false
		return s.Target.Lots
	}

	return s.Sizing.Target(signal, s.heldLots())
}

// Until multi-lot fills and protection are supported, never grow beyond one lot.
func (s *State) plan(target int64, quote orderQuote, lot, cash int64) portfolio.Plan {
	held := s.heldLots()

	d := s.Sizing.Allocate(target, portfolio.Capacity{
		Held: held, AvailableLots: held, LotSize: lot, UnitCost: quote.cost, MaxLotRub: s.MaxLotRub,
		Cash: cash,
	})
	if d.Side == "buy" {
		d.Limit(1-held, "single_lot_execution")
	}

	return d
}
