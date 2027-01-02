package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"regexp"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"aprol/backend/internal/apierror"
)

type RPC[Q, R any] func(context.Context, *Q, ...grpc.CallOption) (*R, error)

func Handle[Q, R any](
	mux *http.ServeMux,
	pattern string,
	call RPC[Q, R],
	parse func(*http.Request) (*Q, error),
	format func(*R) any,
) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")

		if call == nil {
			failure := apierror.Error{
				Status:  503,
				Code:    "BROKER_NOT_CONFIGURED",
				Message: "На сервере не задан T_INVEST_TOKEN.",
			}
			failure.Write(w)

			return
		}

		req, err := parse(r)
		if err != nil {
			apierror.Error{Status: 400, Code: "INVALID_REQUEST", Message: err.Error()}.Write(w)
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()

		res, err := call(ctx, req)
		if err != nil {
			failure := apierror.Broker(err)
			log.Printf("%s grpc=%s code=%s", pattern, status.Code(err), failure.Code)
			failure.Write(w)

			return
		}

		var body []byte

		switch v := format(res).(type) {
		case proto.Message:
			body, err = protojson.MarshalOptions{EmitDefaultValues: true}.Marshal(v)
		default:
			body, err = json.Marshal(v)
		}

		if err != nil {
			apierror.Error{Status: 500, Code: "ENCODING_ERROR", Message: "Ошибка формирования ответа."}.Write(w)
			return
		}

		w.Header().Set("Content-Type", "application/json")

		if _, err = w.Write(body); err != nil {
			log.Print("failed to write response")
		}
	})
}

func Result[T any](v *T) any { return v }

var accountPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func AccountID(r *http.Request) (string, error) {
	return ValidateAccountID(r.PathValue("id"))
}

func ValidateAccountID(id string) (string, error) {
	if !accountPattern.MatchString(id) {
		return "", errors.New("некорректный id счёта")
	}

	return id, nil
}

func Decode[T any](r *http.Request, target *T) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4096))
	dec.DisallowUnknownFields()

	if dec.Decode(&target) != nil || target == nil || dec.Decode(new(any)) != io.EOF {
		return errors.New("ожидается один корректный объект JSON до 4096 байт")
	}

	return nil
}
