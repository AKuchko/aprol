package getinstrument

import (
	"net/http"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, call httpapi.RPC[pb.InstrumentRequest, pb.InstrumentResponse]) {
	httpapi.Handle(mux, "GET /api/v1/instruments/{uid}", call, request, httpapi.Result[pb.InstrumentResponse])
}

func request(r *http.Request) (*pb.InstrumentRequest, error) {
	return &pb.InstrumentRequest{IdType: pb.InstrumentIdType_INSTRUMENT_ID_TYPE_UID, Id: r.PathValue("uid")}, nil
}
