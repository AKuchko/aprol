package apierror

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Error struct {
	Status  int    `json:"status"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e Error) Write(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(e.Status)

	if err := json.NewEncoder(w).Encode(map[string]Error{"error": e}); err != nil {
		log.Print("failed to write error response")
	}
}

func Broker(err error) Error {
	s := status.Convert(err)
	switch s.Code() {
	case codes.InvalidArgument, codes.OutOfRange:
		return Error{400, "BROKER_INVALID_ARGUMENT", "Брокер отклонил параметры запроса."}
	case codes.Unimplemented:
		return Error{403, "OPERATION_UNAVAILABLE", "Операция недоступна для данного подключения."}
	case codes.NotFound:
		return Error{404, "BROKER_NOT_FOUND", "Объект не найден у брокера."}
	case codes.FailedPrecondition, codes.AlreadyExists:
		return Error{409, "BROKER_CONFLICT", "Операция недоступна в текущем состоянии."}
	case codes.Unauthenticated:
		return Error{502, "BROKER_UNAUTHENTICATED", "Брокер отклонил токен. Проверьте токен и выбранное окружение."}
	case codes.PermissionDenied:
		return Error{502, "BROKER_PERMISSION_DENIED", "У токена недостаточно прав для этого запроса."}
	case codes.DeadlineExceeded:
		return Error{504, "BROKER_TIMEOUT", "Брокер не ответил вовремя."}
	case codes.ResourceExhausted:
		return Error{503, "BROKER_RATE_LIMIT", "Превышен лимит запросов к брокеру."}
	case codes.Unavailable:
		// gRPC wraps TLS handshake failures in an Unavailable status.
		if strings.Contains(s.Message(), "x509:") {
			return Error{503, "BROKER_TLS_ERROR", "Не удалось проверить TLS-сертификат брокера."}
		}

		return Error{503, "BROKER_UNAVAILABLE", "Нет соединения с брокером."}
	default:
		return Error{502, "BROKER_REQUEST_FAILED", "Не удалось выполнить запрос к брокеру."}
	}
}
