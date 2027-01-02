package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"

	"aprol/backend/internal/auth"
)

type fakeBroker struct {
	grpc.ClientConnInterface
	method  string
	request any
}

func (b *fakeBroker) Invoke(_ context.Context, method string, req, _ any, _ ...grpc.CallOption) error {
	b.method = method
	b.request = req

	return nil
}

func TestSandboxRoutes(t *testing.T) {
	for _, tc := range []struct{ method, path, rpc string }{
		{"GET", "shares", "Shares"},
		{"GET", "bonds", "Bonds"},
		{"GET", "etfs", "Etfs"},
		{"GET", "futures", "Futures"},
		{"GET", "currencies", "Currencies"},
		{"GET", "instruments/abc", "GetInstrumentBy"},
		{"GET", "instruments/search?query=abc", "FindInstrument"},
		{"GET", "market/candles?uid=abc&from=2026-03-01T10:00:00Z&to=2026-03-01T10:05:00Z&interval=1h", "GetCandles"},
		{"GET", "market/prices?uid=abc", "GetLastPrices"},
		{"GET", "market/orderbook?uid=abc&depth=10", "GetOrderBook"},
		{"GET", "market/trades?uid=abc&from=2026-03-01T10:00:00Z&to=2026-03-01T10:05:00Z", "GetLastTrades"},
		{"GET", "market/status?uid=abc", "GetTradingStatus"},
		{"GET", "market/schedule?from=2026-03-01T10:00:00Z&to=2026-03-01T10:05:00Z&exchange=MOEX", "TradingSchedules"},
		{"GET", "accounts", "GetSandboxAccounts"},
		{"GET", "accounts/acc-1/portfolio", "GetSandboxPortfolio"},
		{"GET", "accounts/acc-1/positions", "GetSandboxPositions"},
		{"GET", "accounts/acc-1/withdraw-limits", "GetSandboxWithdrawLimits"},
		{
			"GET",
			"accounts/acc-1/operations?from=2026-03-01T10:00:00Z&to=2026-03-01T10:05:00Z&limit=12&cursor=next",
			"GetSandboxOperationsByCursor",
		},
		{"POST", "accounts", "OpenSandboxAccount"},
		{"POST", "accounts/acc-1/deposit", "SandboxPayIn"},
		{"DELETE", "accounts/acc-1", "CloseSandboxAccount"},
	} {
		t.Run(tc.rpc, func(t *testing.T) {
			b := new(fakeBroker)

			body := ""
			if tc.rpc == "SandboxPayIn" {
				body = `{"amount":"123.04"}`
			}

			r := httptest.NewRequest(tc.method, "/api/v1/"+tc.path, strings.NewReader(body))
			w := httptest.NewRecorder()
			brokerRoutes(b, true).ServeHTTP(w, r)

			if w.Code != 200 || !strings.HasSuffix(b.method, "/"+tc.rpc) || !json.Valid(w.Body.Bytes()) {
				t.Fatalf("%s %d %s", b.method, w.Code, w.Body)
			}

			switch req := b.request.(type) {
			case *pb.SandboxPayInRequest:
				if req.AccountId != "acc-1" || req.Amount.Units != 123 || req.Amount.Nano != 40000000 ||
					req.Amount.Currency != "rub" {
					t.Fatal("incorrect deposit")
				}
			case *pb.GetOperationsByCursorRequest:
				if req.GetLimit() != 12 || req.GetCursor() != "next" {
					t.Fatal("incorrect pagination")
				}
			}
		})
	}
}

func TestInvalidRequests(t *testing.T) {
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "market/candles?uid=x", ""},
		{"GET", "market/orderbook?uid=x&depth=0", ""},
		{"GET", "market/prices", ""},
		{"GET", "instruments/search?query=%20", ""},
		{"POST", "accounts/1/deposit", `{"amount":"-1"}`},
		{"POST", "accounts/1/deposit", `{"amount":"0.00"}`},
		{"POST", "accounts/1/deposit", `{"amount":"12.345"}`},
		{"POST", "accounts/1/deposit", `{"amount":1.5}`},
		{"POST", "accounts", `{"unknown":true}`},
		{"POST", "accounts", "null"},
	} {
		b := new(fakeBroker)
		w := httptest.NewRecorder()
		brokerRoutes(
			b,
			true,
		).ServeHTTP(w, httptest.NewRequest(tc.method, "/api/v1/"+tc.path, strings.NewReader(tc.body)))

		if w.Code != 400 || b.method != "" || !json.Valid(w.Body.Bytes()) {
			t.Errorf("%s %d %s", tc.path, w.Code, w.Body)
		}
	}
}

func TestProduction(t *testing.T) {
	b := new(fakeBroker)
	h := brokerRoutes(b, false)

	for _, path := range []string{"accounts", "accounts/1/deposit", "accounts/1"} {
		w := httptest.NewRecorder()

		method := http.MethodPost
		if path == "accounts/1" {
			method = http.MethodDelete
		}

		var body string
		if path == "accounts/1/deposit" {
			body = `{"amount":"1"}`
		}

		h.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body)))

		if w.Code != 403 || b.method != "" {
			t.Fatalf("unsupported operation enabled: %s", path)
		}
	}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/accounts", nil))

	if !strings.HasSuffix(b.method, "/GetAccounts") {
		t.Fatal(b.method)
	}
}

func TestSwaggerWithoutToken(t *testing.T) {
	h := routes(nil, true, auth.Store{}, nil)

	for _, tc := range []struct{ path, mime string }{
		{"/swagger/", "text/html"},
		{"/swagger/openapi.json", "application/json"},
		{"/swagger/swagger-ui.css", "text/css"},
		{"/swagger/swagger-ui-bundle.js", "javascript"},
		{"/swagger/favicon-32x32.png", "image/png"},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))

		if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Type"), tc.mime) || w.Body.Len() == 0 {
			t.Fatalf("%s: %d %v", tc.path, w.Code, w.Header())
		}

		if tc.mime == "application/json" {
			var spec struct{ Paths map[string]json.RawMessage }
			if err := json.Unmarshal(w.Body.Bytes(), &spec); err != nil || spec.Paths["/api/v1/shares"] == nil {
				t.Fatalf("invalid OpenAPI document: %v", err)
			}
		}
	}
}
