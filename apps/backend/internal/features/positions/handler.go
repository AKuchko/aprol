package positions

import (
	"net/http"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, call httpapi.RPC[pb.PositionsRequest, pb.PositionsResponse]) {
	httpapi.Handle(mux, "GET /api/v1/accounts/{id}/positions", call, request, httpapi.Result[pb.PositionsResponse])
}

func request(r *http.Request) (*pb.PositionsRequest, error) {
	id, err := httpapi.AccountID(r)
	if err != nil {
		return nil, err
	}

	return &pb.PositionsRequest{AccountId: id}, nil
}
