package withdrawlimits

import (
	"net/http"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, call httpapi.RPC[pb.WithdrawLimitsRequest, pb.WithdrawLimitsResponse]) {
	httpapi.Handle(
		mux,
		"GET /api/v1/accounts/{id}/withdraw-limits",
		call,
		request,
		httpapi.Result[pb.WithdrawLimitsResponse],
	)
}

func request(r *http.Request) (*pb.WithdrawLimitsRequest, error) {
	id, err := httpapi.AccountID(r)
	if err != nil {
		return nil, err
	}

	return &pb.WithdrawLimitsRequest{AccountId: id}, nil
}
