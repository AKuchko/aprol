package orders

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

type Calls struct {
	Post   httpapi.RPC[pb.PostOrderRequest, pb.PostOrderResponse]
	List   httpapi.RPC[pb.GetOrdersRequest, pb.GetOrdersResponse]
	State  httpapi.RPC[pb.GetOrderStateRequest, pb.OrderState]
	Cancel httpapi.RPC[pb.CancelOrderRequest, pb.CancelOrderResponse]
}

func Register(mux *http.ServeMux, c Calls) {
	httpapi.Handle(mux, "POST /api/v1/orders", c.Post, post, httpapi.Result[pb.PostOrderResponse])
	httpapi.Handle(mux, "GET /api/v1/orders", c.List, list, httpapi.Result[pb.GetOrdersResponse])
	httpapi.Handle(mux, "GET /api/v1/orders/{id}", c.State, state, httpapi.Result[pb.OrderState])
	httpapi.Handle(mux, "DELETE /api/v1/orders/{id}", c.Cancel, cancel, httpapi.Result[pb.CancelOrderResponse])
}

var (
	uuid         = regexp.MustCompile("(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
	orderID      = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")
	pricePattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,18})(\.[0-9]{1,9})?$`)
)

func account(r *http.Request) (string, error) {
	values := r.URL.Query()["accountId"]
	if len(values) != 1 {
		return "", errors.New("укажите один accountId")
	}

	return httpapi.ValidateAccountID(values[0])
}

func list(r *http.Request) (*pb.GetOrdersRequest, error) {
	id, err := account(r)
	if err != nil {
		return nil, err
	}

	return &pb.GetOrdersRequest{AccountId: id}, nil
}

func state(r *http.Request) (*pb.GetOrderStateRequest, error) {
	id, err := account(r)
	if err != nil {
		return nil, err
	}

	key := r.PathValue("id")
	if !orderID.MatchString(key) {
		return nil, errors.New("некорректный id заявки")
	}

	kind := pb.OrderIdType_ORDER_ID_TYPE_EXCHANGE

	switch r.URL.Query().Get("idType") {
	case "", "exchange":
	case "request":
		if !uuid.MatchString(key) {
			return nil, errors.New("ожидается UUID запроса")
		}

		kind = pb.OrderIdType_ORDER_ID_TYPE_REQUEST
	default:
		return nil, errors.New("укажите exchange или request")
	}

	return &pb.GetOrderStateRequest{AccountId: id, OrderId: key, OrderIdType: &kind}, nil
}

func cancel(r *http.Request) (*pb.CancelOrderRequest, error) {
	req, err := state(r)
	if err != nil {
		return nil, err
	}

	return &pb.CancelOrderRequest{AccountId: req.AccountId, OrderId: req.OrderId, OrderIdType: req.OrderIdType}, nil
}

type input struct {
	RequestID string  `json:"requestId"`
	UID       string  `json:"uid"`
	Quantity  string  `json:"quantity"`
	Direction string  `json:"direction"`
	Type      string  `json:"type"`
	Price     *string `json:"price"`
}

func post(r *http.Request) (*pb.PostOrderRequest, error) {
	id, err := account(r)
	if err != nil {
		return nil, err
	}

	var body input
	if err := httpapi.Decode(r, &body); err != nil {
		return nil, err
	}

	if !uuid.MatchString(body.RequestID) || !uuid.MatchString(body.UID) {
		return nil, errors.New("requestId и uid должны быть UUID")
	}

	lots, err := strconv.ParseInt(body.Quantity, 10, 64)
	if err != nil || lots <= 0 || strconv.FormatInt(lots, 10) != body.Quantity {
		return nil, errors.New("укажите целое положительное число лотов")
	}

	req := &pb.PostOrderRequest{AccountId: id, InstrumentId: body.UID, OrderId: body.RequestID, Quantity: lots}
	switch body.Direction {
	case "buy":
		req.Direction = pb.OrderDirection_ORDER_DIRECTION_BUY
	case "sell":
		req.Direction = pb.OrderDirection_ORDER_DIRECTION_SELL
	default:
		return nil, errors.New("укажите buy или sell")
	}

	switch body.Type {
	case "market":
		if body.Price != nil {
			return nil, errors.New("для рыночной заявки цена не задаётся")
		}

		req.OrderType = pb.OrderType_ORDER_TYPE_MARKET
	case "limit":
		if body.Price == nil {
			return nil, errors.New("укажите цену лимитной заявки")
		}

		req.OrderType = pb.OrderType_ORDER_TYPE_LIMIT

		req.Price, err = price(*body.Price)
		if err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("укажите market или limit")
	}

	return req, nil
}

func price(value string) (*pb.Quotation, error) {
	if !pricePattern.MatchString(value) {
		return nil, errors.New("ожидается цена с точностью до 9 знаков")
	}

	whole, fraction, _ := strings.Cut(value, ".")
	nano, _ := strconv.ParseInt((fraction + "000000000")[:9], 10, 32)

	units, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || units == 0 && nano == 0 {
		return nil, errors.New("некорректная цена")
	}

	return &pb.Quotation{Units: units, Nano: int32(nano)}, nil
}
