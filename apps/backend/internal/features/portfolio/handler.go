package portfolio

import (
	"net/http"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, call httpapi.RPC[pb.PortfolioRequest, pb.PortfolioResponse]) {
	httpapi.Handle(mux, "GET /api/v1/accounts/{id}/portfolio", call, request, httpapi.Result[pb.PortfolioResponse])
}

func request(r *http.Request) (*pb.PortfolioRequest, error) {
	id, err := httpapi.AccountID(r)
	if err != nil {
		return nil, err
	}

	return &pb.PortfolioRequest{AccountId: id}, nil
}
