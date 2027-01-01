package listshares

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/status"

	"aprol/backend/internal/apierror"
)

type Client interface {
	Shares(context.Context, *pb.InstrumentsRequest, ...grpc.CallOption) (*pb.SharesResponse, error)
}

type share struct {
	UID       string `json:"uid"`
	Ticker    string `json:"ticker"`
	ClassCode string `json:"classCode"`
	Name      string `json:"name"`
	Currency  string `json:"currency"`
	Lot       int32  `json:"lot"`
}

func Register(mux *http.ServeMux, client Client) {
	mux.HandleFunc("GET /api/v1/shares", func(w http.ResponseWriter, r *http.Request) {
		if client == nil {
			apierror.Error{
				Status:  http.StatusServiceUnavailable,
				Code:    "BROKER_NOT_CONFIGURED",
				Message: "На сервере не задан T_INVEST_TOKEN.",
			}.Write(w)
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()

		res, err := client.Shares(
			ctx,
			&pb.InstrumentsRequest{InstrumentStatus: pb.InstrumentStatus_INSTRUMENT_STATUS_BASE.Enum()},
		)
		if err != nil {
			failure := apierror.Broker(err)
			log.Printf("InstrumentsService.Shares grpc=%s code=%s", status.Code(err), failure.Code)
			failure.Write(w)
			return
		}

		rows := make([]share, 0)
		for _, s := range res.GetInstruments() {
			if s.GetRealExchange() != pb.RealExchange_REAL_EXCHANGE_MOEX {
				continue
			}
			rows = append(
				rows,
				share{
					UID:       s.Uid,
					Ticker:    s.Ticker,
					ClassCode: s.ClassCode,
					Name:      s.Name,
					Currency:  s.Currency,
					Lot:       s.Lot,
				},
			)
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(rows); err != nil {
			log.Print("failed to write shares response")
		}
	})
}
