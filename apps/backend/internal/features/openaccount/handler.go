package openaccount

import (
	"net/http"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, call httpapi.RPC[pb.OpenSandboxAccountRequest, pb.OpenSandboxAccountResponse]) {
	httpapi.Handle(mux, "POST /api/v1/sandbox/accounts", call, request, httpapi.Result[pb.OpenSandboxAccountResponse])
}

func request(r *http.Request) (*pb.OpenSandboxAccountRequest, error) {
	var body struct {
		Name string `json:"name"`
	}
	if r.ContentLength != 0 {
		if err := httpapi.Decode(r, &body); err != nil {
			return nil, err
		}
	}

	req := &pb.OpenSandboxAccountRequest{}
	if body.Name != "" {
		req.Name = &body.Name
	}

	return req, nil
}
