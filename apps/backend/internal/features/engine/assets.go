package engine

import (
	"context"
	"errors"
	"math/big"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

func (s *State) setAsset(kind pb.InstrumentType) bool {
	switch kind {
	case pb.InstrumentType_INSTRUMENT_TYPE_SHARE:
		s.Asset = "share"
	case pb.InstrumentType_INSTRUMENT_TYPE_ETF:
		s.Asset = "etf"
	case pb.InstrumentType_INSTRUMENT_TYPE_BOND:
		s.Asset = "bond"
	default:
		return false
	}

	return true
}

var errPrice = errors.New("invalid instrument price")

func rubles(v *pb.MoneyValue) int64 {
	if v.GetCurrency() != "rub" {
		return 0
	}

	return nanos(&pb.Quotation{Units: v.Units, Nano: v.Nano})
}

func available(pos *pb.PositionsResponse) int64 {
	for _, v := range pos.GetMoney() {
		if v.GetCurrency() == "rub" {
			return rubles(v)
		}
	}

	return 0
}

func (b Broker) cash(ctx context.Context, account string) (int64, error) {
	pos, err := b.Positions(ctx, &pb.PositionsRequest{AccountId: account})
	if err != nil || pos == nil || pos.LimitsLoadingInProgress {
		return 0, errPrice
	}

	return available(pos), nil
}

type orderQuote struct {
	price *pb.Quotation
	cost  int64
}

// Bond candles and stop prices are in points. Limit orders use clean currency
// prices, while the cash reservation also includes accrued coupon interest.
func (b Broker) quote(ctx context.Context, s *State, closePrice *pb.Quotation) (orderQuote, error) {
	if s.Asset != "bond" {
		return orderQuote{closePrice, nanos(closePrice)}, nil
	}

	data, err := b.Bond(ctx, &pb.InstrumentRequest{IdType: pb.InstrumentIdType_INSTRUMENT_ID_TYPE_UID, Id: s.UID})
	if err != nil {
		return orderQuote{}, err
	}

	bond := data.GetInstrument()
	if bond == nil || bond.Uid != s.UID || bond.Currency != "rub" || bond.AciValue.GetCurrency() != "rub" ||
		bond.AciValue.Units < 0 || bond.AciValue.Nano < 0 {
		return orderQuote{}, errPrice
	}

	return bondQuote(nanos(closePrice), rubles(bond.Nominal), rubles(bond.AciValue))
}

func bondQuote(points, nominal, aci int64) (orderQuote, error) {
	if points <= 0 || nominal <= 0 || aci < 0 {
		return orderQuote{}, errPrice
	}

	value := new(big.Int).Mul(big.NewInt(points), big.NewInt(nominal))
	rem := new(big.Int)
	value.QuoRem(value, big.NewInt(100e9), rem)

	if rem.Sign() != 0 || !value.IsInt64() || value.Sign() <= 0 || value.Int64() > 9_000_000_000_000_000_000-aci {
		return orderQuote{}, errPrice
	}

	n := value.Int64()

	return orderQuote{&pb.Quotation{Units: n / 1e9, Nano: int32(n % 1e9)}, n + aci}, nil
}
