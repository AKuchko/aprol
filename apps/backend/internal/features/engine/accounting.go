package engine

import (
	"errors"
	"math"
	"math/big"
	"time"
)

// All accounting amounts are integer billionths of a ruble. Keep gross basis
// and unallocated acquisition fees separately so the last exit takes all dust.
type Position struct {
	Nominal      int64     `json:"nominalNano,string"`
	Lots         int64     `json:"lots"`
	Units        int64     `json:"units"`
	LotSize      int64     `json:"lotSize"`
	Basis        int64     `json:"basisNano,string"`
	Average      int64     `json:"averageNano,string"`
	OpenFees     int64     `json:"openFeesNano,string"`
	Fees         int64     `json:"feesNano,string"`
	Realized     int64     `json:"realizedNano,string"`
	Unrealized   int64     `json:"unrealizedNano,string"`
	Mark         int64     `json:"markNano,string"`
	MarkTime     time.Time `json:"markTime"`
	Verification string    `json:"verification"`
	Free         int64     `json:"freeUnits"`
	Blocked      int64     `json:"blockedUnits"`
	Observed     int64     `json:"observedUnits"`
	LegacyBasis  bool      `json:"legacyBasis"`
}

type Order struct {
	TradeIDs       []string  `json:"tradeIds,omitempty"`
	Aggregate      bool      `json:"aggregate"`
	Final          bool      `json:"final"`
	Key            string    `json:"key"`
	ID             string    `json:"id"`
	Parent         string    `json:"parentStopId"`
	Side           string    `json:"side"`
	Purpose        string    `json:"purpose"`
	Requested      int64     `json:"requested"`
	Executed       int64     `json:"executed"`
	Remaining      int64     `json:"remaining"`
	Status         string    `json:"status"`
	Amount         int64     `json:"amountNano,string"`
	Fees           int64     `json:"feesNano,string"`
	Created        time.Time `json:"created"`
	Updated        time.Time `json:"updated"`
	InitialRisk    int64     `json:"initialRiskNano,string"`
	InitialReserve int64     `json:"initialReserveNano,string"`
}

type fill struct {
	id                 string
	lots, amount, fees int64
	at                 time.Time
}

var errAccounting = errors.New("inconsistent execution data")

func product(a, b int64) (int64, error) {
	if a < 0 || b < 0 || b != 0 && a > math.MaxInt64/b {
		return 0, errAccounting
	}

	return a * b, nil
}

func share(value, n, total int64) int64 {
	v := new(big.Int).Mul(big.NewInt(value), big.NewInt(n))
	return v.Quo(v, big.NewInt(total)).Int64()
}

func sum(values ...int64) (int64, error) {
	var n big.Int
	for _, v := range values {
		n.Add(&n, big.NewInt(v))
	}

	if !n.IsInt64() {
		return 0, errAccounting
	}

	return n.Int64(), nil
}

func (p *Position) apply(side string, f fill) error {
	if f.lots < 0 || f.amount < 0 || f.fees < 0 || p.LotSize <= 0 {
		return errAccounting
	}

	next := *p

	fees, err := sum(p.Fees, f.fees)
	if err != nil {
		return err
	}

	next.Fees = fees

	switch side {
	case "buy":
		err = next.buy(f)
	case "sell":
		err = next.sell(f)
	default:
		return errAccounting
	}

	if err != nil {
		return err
	}

	next.Units, err = product(next.Lots, next.LotSize)
	if err != nil {
		return err
	}

	next.Average = 0
	if next.Units > 0 {
		next.Average = next.Basis / next.Units
	}

	next.Mark = 0
	next.MarkTime = time.Time{}
	next.Unrealized = 0
	next.Verification = "unchecked"
	*p = next

	return nil
}

func (p *Position) buy(f fill) error {
	var err error

	p.Lots, err = sum(p.Lots, f.lots)
	if err != nil {
		return err
	}

	p.Basis, err = sum(p.Basis, f.amount)
	if err != nil {
		return err
	}

	p.OpenFees, err = sum(p.OpenFees, f.fees)

	return err
}

func (p *Position) sell(f fill) error {
	if p.Lots <= 0 || f.lots > p.Lots {
		return errAccounting
	}

	basis := share(p.Basis, f.lots, p.Lots)
	fees := share(p.OpenFees, f.lots, p.Lots)

	pnl, err := sum(p.Realized, f.amount, -basis, -fees, -f.fees)
	if err != nil {
		return err
	}

	p.Realized = pnl
	p.Basis -= basis
	p.OpenFees -= fees
	p.Lots -= f.lots

	return nil
}

func (p *Position) revalue(price int64, at time.Time) error {
	if price <= 0 || at.IsZero() || at.Before(p.MarkTime) {
		return errAccounting
	}

	value, err := product(price, p.Units)
	if err != nil {
		return err
	}

	pnl, err := sum(value, -p.Basis, -p.OpenFees)
	if err != nil {
		return err
	}

	p.Mark = price
	p.MarkTime = at
	p.Unrealized = pnl

	return nil
}
