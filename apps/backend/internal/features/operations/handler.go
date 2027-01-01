package operations

import (
	"net/http"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, call httpapi.RPC[pb.GetOperationsByCursorRequest, pb.GetOperationsByCursorResponse]) {
	httpapi.Handle(
		mux,
		"GET /api/v1/accounts/{id}/operations",
		call,
		request,
		httpapi.Result[pb.GetOperationsByCursorResponse],
	)
}

func request(r *http.Request) (*pb.GetOperationsByCursorRequest, error) {
	id, err := httpapi.AccountID(r)
	if err != nil {
		return nil, err
	}

	from, to, err := httpapi.Range(r)
	if err != nil {
		return nil, err
	}

	limit, err := httpapi.Number(r, "limit", 50, 100)
	if err != nil {
		return nil, err
	}

	req := &pb.GetOperationsByCursorRequest{AccountId: id, From: from, To: to, Limit: &limit}
	if cursor := r.URL.Query().Get("cursor"); cursor != "" {
		req.Cursor = &cursor
	}

	return req, nil
}
