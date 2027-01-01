package prices

import (
	"errors"
	"net/http"
	"strings"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, call httpapi.RPC[pb.GetLastPricesRequest, pb.GetLastPricesResponse]) {
	httpapi.Handle(mux, "GET /api/v1/market/prices", call, request, httpapi.Result[pb.GetLastPricesResponse])
}

func request(r *http.Request) (*pb.GetLastPricesRequest, error) {
	ids := r.URL.Query()["uid"]
	if len(ids) == 0 || len(ids) > 100 {
		return nil, errors.New("передайте от 1 до 100 параметров uid")
	}

	for _, id := range ids {
		if strings.TrimSpace(id) == "" || len(id) > 64 {
			return nil, errors.New("некорректный uid")
		}
	}

	return &pb.GetLastPricesRequest{InstrumentId: ids}, nil
}
