package httpapi

import (
	"net/http"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

type instrument interface {
	GetRealExchange() pb.RealExchange
	GetUid() string
	GetTicker() string
	GetClassCode() string
	GetName() string
	GetCurrency() string
	GetLot() int32
}

type summary struct {
	UID       string `json:"uid"`
	Ticker    string `json:"ticker"`
	ClassCode string `json:"classCode"`
	Name      string `json:"name"`
	Currency  string `json:"currency"`
	Lot       int32  `json:"lot"`
}

func Catalog[R any, T instrument](
	mux *http.ServeMux,
	path string,
	call RPC[pb.InstrumentsRequest, R],
	items func(*R) []T,
) {
	call = cachedCatalog(call, 15*time.Minute, time.Now)
	Handle(mux, "GET /api/v1/"+path, call, func(*http.Request) (*pb.InstrumentsRequest, error) {
		return &pb.InstrumentsRequest{InstrumentStatus: pb.InstrumentStatus_INSTRUMENT_STATUS_BASE.Enum()}, nil
	}, func(res *R) any {
		rows := make([]summary, 0)

		for _, s := range items(res) {
			if s.GetRealExchange() == pb.RealExchange_REAL_EXCHANGE_MOEX {
				rows = append(
					rows,
					summary{s.GetUid(), s.GetTicker(), s.GetClassCode(), s.GetName(), s.GetCurrency(), s.GetLot()},
				)
			}
		}

		return rows
	})
}
