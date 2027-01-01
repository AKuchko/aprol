package orderbook

import (
	"net/http"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, call httpapi.RPC[pb.GetOrderBookRequest, pb.GetOrderBookResponse]) {
	httpapi.Handle(mux, "GET /api/v1/market/orderbook", call, request, httpapi.Result[pb.GetOrderBookResponse])
}

func request(r *http.Request) (*pb.GetOrderBookRequest, error) {
	uid, err := httpapi.UID(r)
	if err != nil {
		return nil, err
	}

	depth, err := httpapi.Number(r, "depth", 10, 50)
	if err != nil {
		return nil, err
	}

	return &pb.GetOrderBookRequest{InstrumentId: uid, Depth: depth}, nil
}
