package candles

import (
	"errors"
	"net/http"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, call httpapi.RPC[pb.GetCandlesRequest, pb.GetCandlesResponse]) {
	httpapi.Handle(mux, "GET /api/v1/market/candles", call, request, httpapi.Result[pb.GetCandlesResponse])
}

func request(r *http.Request) (*pb.GetCandlesRequest, error) {
	uid, err := httpapi.UID(r)
	if err != nil {
		return nil, err
	}

	from, to, err := httpapi.Range(r)
	if err != nil {
		return nil, err
	}

	intervals := map[string]pb.CandleInterval{
		"1m":  pb.CandleInterval_CANDLE_INTERVAL_1_MIN,
		"5m":  pb.CandleInterval_CANDLE_INTERVAL_5_MIN,
		"15m": pb.CandleInterval_CANDLE_INTERVAL_15_MIN,
		"1h":  pb.CandleInterval_CANDLE_INTERVAL_HOUR,
		"1d":  pb.CandleInterval_CANDLE_INTERVAL_DAY,
	}

	interval, ok := intervals[r.URL.Query().Get("interval")]
	if !ok {
		return nil, errors.New("допустимые interval: 1m, 5m, 15m, 1h, 1d")
	}

	return &pb.GetCandlesRequest{InstrumentId: uid, From: from, To: to, Interval: interval}, nil
}
