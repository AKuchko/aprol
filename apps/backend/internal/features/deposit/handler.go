package deposit

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"

	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, call httpapi.RPC[pb.SandboxPayInRequest, pb.SandboxPayInResponse]) {
	httpapi.Handle(
		mux,
		"POST /api/v1/sandbox/accounts/{id}/deposit",
		call,
		request,
		httpapi.Result[pb.SandboxPayInResponse],
	)
}

func request(r *http.Request) (*pb.SandboxPayInRequest, error) {
	id, err := httpapi.AccountID(r)
	if err != nil {
		return nil, err
	}

	var body struct {
		Amount string `json:"amount"`
	}
	if err := httpapi.Decode(r, &body); err != nil {
		return nil, err
	}

	if !amountPattern.MatchString(body.Amount) {
		return nil, errors.New("укажите сумму в рублях с точностью до копейки")
	}

	whole, frac, _ := strings.Cut(body.Amount, ".")
	units, _ := strconv.ParseInt(whole, 10, 64)
	cents, _ := strconv.ParseInt((frac + "00")[:2], 10, 32)

	if units == 0 && cents == 0 {
		return nil, errors.New("сумма должна быть положительной")
	}

	amount := &pb.MoneyValue{Currency: "rub", Units: units, Nano: int32(cents) * 10000000}

	return &pb.SandboxPayInRequest{AccountId: id, Amount: amount}, nil
}

var amountPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,11})(\.[0-9]{1,2})?$`)
