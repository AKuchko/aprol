package risk

import (
	"errors"
	"math"
	"time"
)

// Equity tracks one account. Supply ordered, marked-to-market balances and net
// external cash flows since the previous observation. Session is the trading
// date assigned by the caller, including for overnight sessions.
type Equity struct {
	Session        time.Time
	Current        int64
	DayStart       int64
	WeekStart      int64
	Peak           int64
	DailyLocked    bool
	WeeklyLocked   bool
	DrawdownLocked bool
}

var ErrObservation = errors.New("invalid equity observation")

func adjust(base, flow int64) (int64, bool) {
	if base < 0 || flow <= -base || flow > math.MaxInt64-base {
		return 0, false
	}

	return base + flow, true
}

// Observe returns a new snapshot. On failure it preserves the previous one.
// Daily and weekly locks survive recoveries until the next trading period.
// DrawdownLocked requires an explicit reset by the account owner.
func (v Equity) Observe(l Limits, session time.Time, balance, flow int64) (Equity, error) {
	if !l.Valid() || session.IsZero() || balance < 0 {
		return v, ErrObservation
	}

	y, m, d := session.Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)

	if v.Session.IsZero() {
		if balance == 0 || flow != 0 {
			return v, ErrObservation
		}

		return Equity{Session: day, Current: balance, DayStart: balance, WeekStart: balance, Peak: balance}, nil
	}

	if day.Before(v.Session) {
		return v, ErrObservation
	}

	next := v.rollover(day)

	for _, base := range []*int64{&next.DayStart, &next.WeekStart, &next.Peak} {
		n, ok := adjust(*base, flow)
		if !ok {
			return v, ErrObservation
		}

		*base = n
	}

	next.Session = day
	next.Current = balance
	next.Peak = max(next.Peak, balance)
	next.DailyLocked = next.DailyLocked || reached(next.DayStart, balance, l.DailyLossBPS)
	next.WeeklyLocked = next.WeeklyLocked || reached(next.WeekStart, balance, l.WeeklyLossBPS)
	next.DrawdownLocked = next.DrawdownLocked || reached(next.Peak, balance, l.DrawdownBPS)

	return next, nil
}

func (v Equity) DayPnL() int64   { return v.Current - v.DayStart }
func (v Equity) WeekPnL() int64  { return v.Current - v.WeekStart }
func (v Equity) Drawdown() int64 { return v.Peak - v.Current }

func (v Equity) rollover(day time.Time) Equity {
	next := v
	if day.After(v.Session) {
		next.DayStart = v.Current
		next.DailyLocked = false
	}

	year, week := day.ISOWeek()

	prevYear, prevWeek := v.Session.ISOWeek()
	if year != prevYear || week != prevWeek {
		next.WeekStart = v.Current
		next.WeeklyLocked = false
	}

	return next
}
