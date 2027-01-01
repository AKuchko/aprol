package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"
)

func UID(r *http.Request) (*string, error) {
	uid := strings.TrimSpace(r.URL.Query().Get("uid"))
	if uid == "" || len(uid) > 64 {
		return nil, errors.New("укажите uid инструмента")
	}

	return &uid, nil
}

func Range(r *http.Request) (*timestamppb.Timestamp, *timestamppb.Timestamp, error) {
	q := r.URL.Query()
	from, a := time.Parse(time.RFC3339, q.Get("from"))

	to, b := time.Parse(time.RFC3339, q.Get("to"))
	if a != nil || b != nil || !from.Before(to) || !timestamppb.New(from).IsValid() || !timestamppb.New(to).IsValid() {
		return nil, nil, errors.New("нужны from и to в RFC3339, from должен быть раньше to")
	}

	return timestamppb.New(from), timestamppb.New(to), nil
}

func Number(r *http.Request, key string, fallback, maxValue int32) (int32, error) {
	q := r.URL.Query()
	if !q.Has(key) {
		return fallback, nil
	}

	n, err := strconv.ParseInt(q.Get(key), 10, 32)
	if err != nil || n < 1 || n > int64(maxValue) {
		return 0, errors.New("недопустимое значение " + key + "")
	}

	return int32(n), nil
}
