package engine

import (
	"context"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

func (b Broker) configureLot(ctx context.Context, s *State, lot int64) bool {
	p := &s.Position
	if p.Lots > 0 && p.LotSize != 0 && p.LotSize != lot {
		p.Verification = "lot_changed"
		s.Reason = "position_mismatch"

		return false
	}

	if s.Asset == "bond" && p.Nominal == 0 {
		data, err := b.Bond(ctx, &pb.InstrumentRequest{Id: s.UID, IdType: pb.InstrumentIdType_INSTRUMENT_ID_TYPE_UID})
		if err != nil || data.GetInstrument().GetUid() != s.UID || rubles(data.Instrument.Nominal) == 0 {
			s.Reason = "nominal_unavailable"
			return false
		}

		p.Nominal = rubles(data.Instrument.Nominal)
	}

	p.LotSize = lot
	if p.Lots > 0 && p.Units == 0 {
		amount, err := s.amount(nanos(stopQuote(s.EntryPrice)), p.Lots)
		if err != nil {
			s.Reason = "legacy_basis_unknown"
			return false
		}

		p.Units = p.Lots * lot
		p.LegacyBasis = true
		p.Basis = amount
		p.Average = amount / p.Units
	}

	return true
}

func (s *State) verify(pos *pb.PositionsResponse) bool {
	p := &s.Position
	p.Verification = "unavailable"

	if pos == nil || pos.LimitsLoadingInProgress || pos.AccountId != "" && pos.AccountId != s.Account {
		return false
	}

	return p.compare(pos.Securities, s.UID)
}

func (p *Position) compare(securities []*pb.PositionsSecurities, uid string) bool {
	var (
		free, blocked int64
		frozen        bool
	)

	for _, sec := range securities {
		if sec.InstrumentUid != uid {
			continue
		}

		var err error

		free, err = sum(free, sec.Balance)
		if err != nil {
			return false
		}

		blocked, err = sum(blocked, sec.Blocked)
		if err != nil {
			return false
		}

		frozen = frozen || sec.ExchangeBlocked
	}

	total, err := sum(free, blocked)
	if err != nil {
		return false
	}

	p.Free, p.Blocked, p.Observed = free, blocked, total
	if total != p.Units || free < 0 || blocked < 0 {
		p.Verification = "mismatch"
		return false
	}

	if frozen || blocked != 0 {
		p.Verification = "blocked"
		return false
	}

	p.Verification = "matched"

	return true
}

func (b Broker) mark(ctx context.Context, s *State) {
	if b.Prices == nil || s.Position.Lots == 0 {
		return
	}

	data, err := b.Prices(ctx, &pb.GetLastPricesRequest{InstrumentId: []string{s.UID}})
	if err != nil {
		return
	}

	for _, v := range data.GetLastPrices() {
		if v.GetInstrumentUid() != s.UID || !v.Time.IsValid() {
			continue
		}

		price := nanos(v.Price)
		if s.Asset == "bond" {
			q, err := bondQuote(price, s.Position.Nominal, 0)
			if err != nil {
				return
			}

			price = q.cost
		}

		if err := s.Position.revalue(price, v.Time.AsTime()); err != nil {
			return
		}
	}
}

func (b Broker) audit(ctx context.Context, s *State) bool {
	if !b.metadata(ctx, s) {
		if s.Position.Verification != "lot_changed" {
			s.Position.Verification = "unavailable"
		}

		return false
	}

	pos, err := b.Positions(ctx, &pb.PositionsRequest{AccountId: s.Account})
	if err != nil {
		s.Position.Verification = "unavailable"
		s.Reason = "positions_unavailable"

		return false
	}

	if !s.verify(pos) {
		s.Reason = "position_mismatch"
		return false
	}

	return true
}

func (s *State) needsMetadata() bool {
	return (s.Pending || s.Long) && (s.Position.LotSize == 0 || s.Long && s.Position.Units == 0)
}

// Process order and stop reports before reconciling the resulting balance.
func (b Broker) refresh(ctx context.Context, s *State, now time.Time) bool {
	if s.needsMetadata() && !b.metadata(ctx, s) {
		return false
	}

	if s.Pending {
		b.reconcile(ctx, s, now)

		if s.Pending && s.Position.Lots > 0 {
			b.audit(ctx, s)
		}

		if s.Long && !s.Pending && s.StopID == "" {
			b.protect(ctx, s)
		}

		return false
	}

	if !s.Long {
		if s.Position.Verification == "mismatch" || s.Position.Verification == "blocked" {
			return b.audit(ctx, s)
		}

		return true
	}

	if !b.protected(ctx, s) {
		if s.Position.Verification == "legacy" {
			b.audit(ctx, s)
		}

		return false
	}

	return b.audit(ctx, s)
}
