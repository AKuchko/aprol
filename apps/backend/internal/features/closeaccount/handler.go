package closeaccount

import (
	"net/http"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, call httpapi.RPC[pb.CloseSandboxAccountRequest, pb.CloseSandboxAccountResponse]) {
	httpapi.Handle(
		mux,
		"DELETE /api/v1/sandbox/accounts/{id}",
		call,
		request,
		httpapi.Result[pb.CloseSandboxAccountResponse],
	)
}

func request(r *http.Request) (*pb.CloseSandboxAccountRequest, error) {
	id, err := httpapi.AccountID(r)
	if err != nil {
		return nil, err
	}

	return &pb.CloseSandboxAccountRequest{AccountId: id}, nil
}
