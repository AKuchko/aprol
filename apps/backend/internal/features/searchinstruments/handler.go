package searchinstruments

import (
	"errors"
	"net/http"
	"strings"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, call httpapi.RPC[pb.FindInstrumentRequest, pb.FindInstrumentResponse]) {
	httpapi.Handle(mux, "GET /api/v1/instruments/search", call, request, httpapi.Result[pb.FindInstrumentResponse])
}

func request(r *http.Request) (*pb.FindInstrumentRequest, error) {
	q := strings.TrimSpace(r.URL.Query().Get("query"))
	if q == "" || len(q) > 256 {
		return nil, errors.New("укажите поисковый запрос query")
	}

	return &pb.FindInstrumentRequest{Query: q}, nil
}
