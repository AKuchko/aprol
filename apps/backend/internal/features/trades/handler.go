package trades

import (
	"net/http"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, call httpapi.RPC[pb.GetLastTradesRequest, pb.GetLastTradesResponse]) {
	httpapi.Handle(mux, "GET /api/v1/market/trades", call, request, httpapi.Result[pb.GetLastTradesResponse])
}

func request(r *http.Request) (*pb.GetLastTradesRequest, error) {
	uid, err := httpapi.UID(r)
	if err != nil {
		return nil, err
	}

	from, to, err := httpapi.Range(r)
	if err != nil {
		return nil, err
	}

	return &pb.GetLastTradesRequest{InstrumentId: uid, From: from, To: to}, nil
}
