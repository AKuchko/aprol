package httpapi

import (
	"context"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
)

// Each catalog route has one fixed request. Published responses are read-only.
func cachedCatalog[R any](
	call RPC[pb.InstrumentsRequest, R],
	ttl time.Duration,
	now func() time.Time,
) RPC[pb.InstrumentsRequest, R] {
	if call == nil {
		return nil
	}

	var (
		value   *R
		expires time.Time
	)

	gate := make(chan struct{}, 1)

	return func(ctx context.Context, req *pb.InstrumentsRequest, opts ...grpc.CallOption) (*R, error) {
		select {
		case gate <- struct{}{}:
			defer func() { <-gate }()
		case <-ctx.Done():
			return nil, status.FromContextError(ctx.Err()).Err()
		}

		if value != nil && now().Before(expires) {
			return value, nil
		}

		result, err := call(ctx, req, opts...)
		if err == nil {
			value = result
			expires = now().Add(ttl)
		}

		return result, err
	}
}
