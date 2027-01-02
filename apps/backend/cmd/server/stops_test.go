package main

import (
	"testing"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

func TestStopRoutes(t *testing.T) {
	for _, sandbox := range []bool{false, true} {
		b := new(fakeBroker)
		c := brokerCalls(b, sandbox).stops
		service := "/tinkoff.public.invest.api.contract.v1.StopOrdersService/"
		prefix := ""

		if sandbox {
			service = "/tinkoff.public.invest.api.contract.v1.SandboxService/"
			prefix = "Sandbox"
		}

		if _, err := c.Post(
			t.Context(),
			&pb.PostStopOrderRequest{},
		); err != nil ||
			b.method != service+"Post"+prefix+"StopOrder" {
			t.Fatal(b.method)
		}

		if _, err := c.List(
			t.Context(),
			&pb.GetStopOrdersRequest{},
		); err != nil ||
			b.method != service+"Get"+prefix+"StopOrders" {
			t.Fatal(b.method)
		}

		if _, err := c.Cancel(
			t.Context(),
			&pb.CancelStopOrderRequest{},
		); err != nil ||
			b.method != service+"Cancel"+prefix+"StopOrder" {
			t.Fatal(b.method)
		}
	}
}
