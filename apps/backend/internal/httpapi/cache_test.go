package httpapi

import (
	"context"
	"errors"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
)

func TestCatalogTTL(t *testing.T) {
	now := time.Now()
	calls := 0

	fetch := func(context.Context, *pb.InstrumentsRequest, ...grpc.CallOption) (*pb.SharesResponse, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("offline")
		}

		return &pb.SharesResponse{}, nil
	}

	cached := cachedCatalog(fetch, time.Minute, func() time.Time { return now })
	req := &pb.InstrumentsRequest{}

	if _, err := cached(t.Context(), req); err == nil {
		t.Fatal("expected upstream failure")
	}

	for range 2 {
		if _, err := cached(t.Context(), req); err != nil {
			t.Fatal(err)
		}
	}

	if calls != 2 {
		t.Fatalf("expected retry and cache hit, got %d calls", calls)
	}

	now = now.Add(time.Minute)

	if _, err := cached(t.Context(), req); err != nil || calls != 3 {
		t.Fatal("expired catalog not refreshed")
	}
}
