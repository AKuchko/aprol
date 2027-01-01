package schedule

import (
	"net/http"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, call httpapi.RPC[pb.TradingSchedulesRequest, pb.TradingSchedulesResponse]) {
	httpapi.Handle(mux, "GET /api/v1/market/schedule", call, request, httpapi.Result[pb.TradingSchedulesResponse])
}

func request(r *http.Request) (*pb.TradingSchedulesRequest, error) {
	from, to, err := httpapi.Range(r)
	if err != nil {
		return nil, err
	}

	exchange := r.URL.Query().Get("exchange")
	if exchange == "" {
		exchange = "MOEX"
	}

	return &pb.TradingSchedulesRequest{From: from, To: to, Exchange: &exchange}, nil
}
