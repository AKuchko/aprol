package listshares

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"aprol/backend/internal/apierror"
	"aprol/backend/internal/httpapi"
)

type stub struct {
	rows []*pb.Share
	err  error
}

func (s stub) Shares(
	ctx context.Context,
	req *pb.InstrumentsRequest,
	_ ...grpc.CallOption,
) (*pb.SharesResponse, error) {
	if _, ok := ctx.Deadline(); !ok || req.GetInstrumentStatus() != pb.InstrumentStatus_INSTRUMENT_STATUS_BASE {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	return &pb.SharesResponse{Instruments: s.rows}, s.err
}

func TestListShares(t *testing.T) {
	for _, tc := range []struct {
		name   string
		client httpapi.RPC[pb.InstrumentsRequest, pb.SharesResponse]
		code   int
		body   string
	}{
		{
			"moex",
			stub{rows: []*pb.Share{
				{Ticker: "OTHER"},
				{RealExchange: pb.RealExchange_REAL_EXCHANGE_MOEX, Ticker: "SBER", Lot: 10},
			}}.Shares,
			200,
			`[{"uid":"","ticker":"SBER","classCode":"","name":"","currency":"","lot":10}]`,
		},
		{"tls", stub{err: status.Error(codes.Unavailable, "x509: private")}.Shares, 503, "BROKER_TLS_ERROR"},
		{"empty", stub{}.Shares, 200, "[]"},
		{"missing token", nil, 503, "BROKER_NOT_CONFIGURED"},
		{"timeout", stub{err: status.Error(codes.DeadlineExceeded, "private")}.Shares, 504, "BROKER_TIMEOUT"},
		{"auth", stub{err: status.Error(codes.Unauthenticated, "private")}.Shares, 502, "BROKER_UNAUTHENTICATED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			Register(mux, tc.client)

			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/shares", nil))

			if w.Header().Get("Content-Type") != "application/json" || w.Code != tc.code {
				t.Fatalf("unexpected response: %v", w)
			}

			if tc.code >= 400 {
				var result struct{ Error apierror.Error }
				if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
					t.Fatal(err)
				}

				e := result.Error
				if e.Status != tc.code || e.Code != tc.body || e.Message == "" ||
					strings.Contains(w.Body.String(), "private") {
					t.Fatalf("unexpected error: %s", w.Body)
				}

				return
			}

			if strings.TrimSpace(w.Body.String()) != tc.body {
				t.Fatalf("got %d %s", w.Code, w.Body.String())
			}
		})
	}
}
