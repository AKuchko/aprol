package tradingstatus

import (
	"net/http"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, call httpapi.RPC[pb.GetTradingStatusRequest, pb.GetTradingStatusResponse]) {
	httpapi.Handle(mux, "GET /api/v1/market/status", call, request, httpapi.Result[pb.GetTradingStatusResponse])
}

func request(r *http.Request) (*pb.GetTradingStatusRequest, error) {
	uid, err := httpapi.UID(r)
	if err != nil {
		return nil, err
	}

	return &pb.GetTradingStatusRequest{InstrumentId: uid}, nil
}
