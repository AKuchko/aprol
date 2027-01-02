package main

import (
	"context"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"

	"aprol/backend/internal/features/engine"
	"aprol/backend/internal/httpapi"
)

func stopCalls(conn grpc.ClientConnInterface, sandbox bool) engine.StopCalls {
	if !sandbox {
		client := pb.NewStopOrdersServiceClient(conn)
		return engine.StopCalls{Post: client.PostStopOrder, List: client.GetStopOrders, Cancel: client.CancelStopOrder}
	}

	return engine.StopCalls{
		Post:   sandboxStop[pb.PostStopOrderRequest, pb.PostStopOrderResponse](conn, "PostSandboxStopOrder"),
		List:   sandboxStop[pb.GetStopOrdersRequest, pb.GetStopOrdersResponse](conn, "GetSandboxStopOrders"),
		Cancel: sandboxStop[pb.CancelStopOrderRequest, pb.CancelStopOrderResponse](conn, "CancelSandboxStopOrder"),
	}
}

// SDK v1.40.1 lacks these SandboxService stubs. The wire messages match StopOrdersService.
func sandboxStop[Q, R any](conn grpc.ClientConnInterface, name string) httpapi.RPC[Q, R] {
	const service = "/tinkoff.public.invest.api.contract.v1.SandboxService/"

	return func(ctx context.Context, q *Q, opts ...grpc.CallOption) (*R, error) {
		res := new(R)
		err := conn.Invoke(ctx, service+name, q, res, opts...)

		return res, err
	}
}
