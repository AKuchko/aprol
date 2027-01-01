package listcurrencies

import (
	"net/http"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, call httpapi.RPC[pb.InstrumentsRequest, pb.CurrenciesResponse]) {
	httpapi.Catalog(mux, "currencies", call, (*pb.CurrenciesResponse).GetInstruments)
}
