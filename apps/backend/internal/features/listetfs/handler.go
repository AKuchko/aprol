package listetfs

import (
	"net/http"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, call httpapi.RPC[pb.InstrumentsRequest, pb.EtfsResponse]) {
	httpapi.Catalog(mux, "etfs", call, (*pb.EtfsResponse).GetInstruments)
}
