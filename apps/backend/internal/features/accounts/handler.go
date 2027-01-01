package accounts

import (
	"net/http"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, call httpapi.RPC[pb.GetAccountsRequest, pb.GetAccountsResponse]) {
	httpapi.Handle(mux, "GET /api/v1/accounts", call, request, httpapi.Result[pb.GetAccountsResponse])
}

func request(r *http.Request) (*pb.GetAccountsRequest, error) {
	return &pb.GetAccountsRequest{}, nil
}
