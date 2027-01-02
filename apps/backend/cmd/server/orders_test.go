package main

import (
	"net/http/httptest"
	"strings"
	"testing"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/proto"
)

const (
	requestID = "093429a0-1223-4412-9f13-ccdecb277ee6"
	orderBody = `{"requestId":"` + requestID + `","uid":"e6123145-9665-43e0-8413-cd61b8aa9b13",` +
		`"quantity":"2","direction":"buy","type":"limit","price":"123.000000001"}`
)

func TestOrderRoutes(t *testing.T) {
	marketBody := strings.Replace(orderBody, "buy", "sell", 1)
	marketBody = strings.Replace(marketBody, `"limit","price":"123.000000001"`, `"market"`, 1)

	for _, sandbox := range []bool{false, true} {
		b := new(fakeBroker)
		h := brokerRoutes(b, sandbox)

		for _, tc := range []struct{ method, path, body, rpc string }{
			{"POST", "", orderBody, "PostOrder"},
			{"POST", "", marketBody, "PostOrder"},
			{"GET", "", "", "GetOrders"},
			{"GET", "/" + requestID + "?accountId=acc&idType=request", "", "GetOrderState"},
			{"DELETE", "/123", "", "CancelOrder"},
		} {
			path := "/api/v1/orders" + tc.path
			if !strings.Contains(path, "?") {
				path += "?accountId=acc"
			}

			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(tc.method, path, strings.NewReader(tc.body)))

			rpc := tc.rpc
			if sandbox {
				rpc = strings.Replace(rpc, "Order", "SandboxOrder", 1)
			}

			if w.Code != 200 || !strings.HasSuffix(b.method, "/"+rpc) {
				t.Fatalf("%s %d %s", rpc, w.Code, b.method)
			}

			checkOrder(t, b.request, tc.body)
		}
	}
}

func checkOrder(t *testing.T, request any, body string) {
	t.Helper()

	var want proto.Message

	switch request.(type) {
	case *pb.PostOrderRequest:
		req := &pb.PostOrderRequest{
			AccountId: "acc", InstrumentId: "e6123145-9665-43e0-8413-cd61b8aa9b13",
			OrderId: requestID, Quantity: 2,
			Direction: pb.OrderDirection_ORDER_DIRECTION_SELL,
			OrderType: pb.OrderType_ORDER_TYPE_MARKET,
		}
		if body == orderBody {
			req.Direction = pb.OrderDirection_ORDER_DIRECTION_BUY
			req.OrderType = pb.OrderType_ORDER_TYPE_LIMIT
			req.Price = &pb.Quotation{Units: 123, Nano: 1}
		}

		want = req
	case *pb.GetOrdersRequest:
		want = &pb.GetOrdersRequest{AccountId: "acc"}
	case *pb.GetOrderStateRequest:
		want = &pb.GetOrderStateRequest{
			AccountId:   "acc",
			OrderId:     requestID,
			OrderIdType: pb.OrderIdType_ORDER_ID_TYPE_REQUEST.Enum(),
		}
	case *pb.CancelOrderRequest:
		want = &pb.CancelOrderRequest{
			AccountId:   "acc",
			OrderId:     "123",
			OrderIdType: pb.OrderIdType_ORDER_ID_TYPE_EXCHANGE.Enum(),
		}
	default:
		t.Fatalf("unexpected %T", request)
	}

	if !proto.Equal(want, request.(proto.Message)) {
		t.Fatalf("got %v, want %v", request, want)
	}
}

func TestInvalidOrders(t *testing.T) {
	b := new(fakeBroker)
	h := brokerRoutes(b, false)

	for _, tc := range []struct{ method, path, body string }{
		{"GET", "", ""},
		{"DELETE", "/123?accountId=a&accountId=b", ""},
		{"GET", "/123?accountId=a&idType=request", ""},
		{"POST", "?accountId=a", strings.Replace(orderBody, requestID, "", 1)},
		{"POST", "?accountId=a", strings.Replace(orderBody, `"2"`, `"0"`, 1)},
		{"POST", "?accountId=a", strings.Replace(orderBody, "buy", "other", 1)},
		{"POST", "?accountId=a", strings.Replace(orderBody, "limit", "market", 1)},
		{"POST", "?accountId=a", strings.Replace(orderBody, "123.000000001", "0", 1)},
		{"POST", "?accountId=a", strings.Replace(orderBody, "123.000000001", "0.0000000001", 1)},
		{"POST", "?accountId=a", strings.Replace(orderBody, `,"price":"123.000000001"`, "", 1)},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, "/api/v1/orders"+tc.path, strings.NewReader(tc.body)))

		if w.Code != 400 || b.method != "" {
			t.Errorf("%+v: %d", tc, w.Code)
		}
	}
}
