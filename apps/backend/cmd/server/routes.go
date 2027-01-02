package main

import (
	"context"
	"net/http"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"aprol/backend/internal/auth"
	"aprol/backend/internal/features/accounts"
	"aprol/backend/internal/features/candles"
	"aprol/backend/internal/features/closeaccount"
	"aprol/backend/internal/features/deposit"
	"aprol/backend/internal/features/engine"
	"aprol/backend/internal/features/getinstrument"
	"aprol/backend/internal/features/health"
	"aprol/backend/internal/features/listbonds"
	"aprol/backend/internal/features/listcurrencies"
	"aprol/backend/internal/features/listetfs"
	"aprol/backend/internal/features/listfutures"
	"aprol/backend/internal/features/listshares"
	"aprol/backend/internal/features/login"
	"aprol/backend/internal/features/logout"
	"aprol/backend/internal/features/me"
	"aprol/backend/internal/features/openaccount"
	"aprol/backend/internal/features/operations"
	"aprol/backend/internal/features/orderbook"
	"aprol/backend/internal/features/orders"
	"aprol/backend/internal/features/portfolio"
	"aprol/backend/internal/features/positions"
	"aprol/backend/internal/features/prices"
	"aprol/backend/internal/features/schedule"
	"aprol/backend/internal/features/searchinstruments"
	"aprol/backend/internal/features/swagger"
	"aprol/backend/internal/features/trades"
	"aprol/backend/internal/features/tradingstatus"
	"aprol/backend/internal/features/withdrawlimits"
	"aprol/backend/internal/httpapi"
)

type calls struct {
	bond              httpapi.RPC[pb.InstrumentRequest, pb.BondResponse]
	stops             engine.StopCalls
	orders            orders.Calls
	listshares        httpapi.RPC[pb.InstrumentsRequest, pb.SharesResponse]
	listbonds         httpapi.RPC[pb.InstrumentsRequest, pb.BondsResponse]
	listetfs          httpapi.RPC[pb.InstrumentsRequest, pb.EtfsResponse]
	listfutures       httpapi.RPC[pb.InstrumentsRequest, pb.FuturesResponse]
	listcurrencies    httpapi.RPC[pb.InstrumentsRequest, pb.CurrenciesResponse]
	getinstrument     httpapi.RPC[pb.InstrumentRequest, pb.InstrumentResponse]
	searchinstruments httpapi.RPC[pb.FindInstrumentRequest, pb.FindInstrumentResponse]

	candles       httpapi.RPC[pb.GetCandlesRequest, pb.GetCandlesResponse]
	prices        httpapi.RPC[pb.GetLastPricesRequest, pb.GetLastPricesResponse]
	orderbook     httpapi.RPC[pb.GetOrderBookRequest, pb.GetOrderBookResponse]
	trades        httpapi.RPC[pb.GetLastTradesRequest, pb.GetLastTradesResponse]
	tradingstatus httpapi.RPC[pb.GetTradingStatusRequest, pb.GetTradingStatusResponse]
	schedule      httpapi.RPC[pb.TradingSchedulesRequest, pb.TradingSchedulesResponse]

	accounts       httpapi.RPC[pb.GetAccountsRequest, pb.GetAccountsResponse]
	portfolio      httpapi.RPC[pb.PortfolioRequest, pb.PortfolioResponse]
	positions      httpapi.RPC[pb.PositionsRequest, pb.PositionsResponse]
	withdrawlimits httpapi.RPC[pb.WithdrawLimitsRequest, pb.WithdrawLimitsResponse]
	operations     httpapi.RPC[pb.GetOperationsByCursorRequest, pb.GetOperationsByCursorResponse]

	openaccount  httpapi.RPC[pb.OpenSandboxAccountRequest, pb.OpenSandboxAccountResponse]
	deposit      httpapi.RPC[pb.SandboxPayInRequest, pb.SandboxPayInResponse]
	closeaccount httpapi.RPC[pb.CloseSandboxAccountRequest, pb.CloseSandboxAccountResponse]
}

func brokerCalls(conn grpc.ClientConnInterface, sandbox bool) calls {
	if conn == nil {
		return calls{}
	}

	i := pb.NewInstrumentsServiceClient(conn)
	m := pb.NewMarketDataServiceClient(conn)
	u := pb.NewUsersServiceClient(conn)
	o := pb.NewOperationsServiceClient(conn)
	s := pb.NewSandboxServiceClient(conn)

	var c calls

	c.stops = stopCalls(conn, sandbox)

	c.listshares = i.Shares
	c.listbonds = i.Bonds
	c.listetfs = i.Etfs
	c.listfutures = i.Futures
	c.listcurrencies = i.Currencies
	c.getinstrument = i.GetInstrumentBy
	c.bond = i.BondBy
	c.searchinstruments = i.FindInstrument

	c.candles = m.GetCandles
	c.prices = m.GetLastPrices
	c.orderbook = m.GetOrderBook
	c.trades = m.GetLastTrades
	c.tradingstatus = m.GetTradingStatus
	c.schedule = i.TradingSchedules

	if sandbox {
		c.orders = orders.Calls{
			Post:   s.PostSandboxOrder,
			List:   s.GetSandboxOrders,
			State:  s.GetSandboxOrderState,
			Cancel: s.CancelSandboxOrder,
		}
		c.openaccount = s.OpenSandboxAccount
		c.deposit = s.SandboxPayIn
		c.closeaccount = s.CloseSandboxAccount

		c.accounts = s.GetSandboxAccounts
		c.portfolio = s.GetSandboxPortfolio
		c.positions = s.GetSandboxPositions
		c.withdrawlimits = s.GetSandboxWithdrawLimits
		c.operations = s.GetSandboxOperationsByCursor
	} else {
		c.openaccount = unsupported[pb.OpenSandboxAccountRequest, pb.OpenSandboxAccountResponse]
		c.deposit = unsupported[pb.SandboxPayInRequest, pb.SandboxPayInResponse]
		c.closeaccount = unsupported[pb.CloseSandboxAccountRequest, pb.CloseSandboxAccountResponse]

		client := pb.NewOrdersServiceClient(conn)
		c.orders = orders.Calls{
			Post:   client.PostOrder,
			List:   client.GetOrders,
			State:  client.GetOrderState,
			Cancel: client.CancelOrder,
		}
		c.accounts = u.GetAccounts
		c.portfolio = o.GetPortfolio
		c.positions = o.GetPositions
		c.withdrawlimits = o.GetWithdrawLimits
		c.operations = o.GetOperationsByCursor
	}

	return c
}

func routes(conn grpc.ClientConnInterface, sandbox bool, store auth.Store, bot *engine.Engine) http.Handler {
	public := http.NewServeMux()
	health.Register(public)
	swagger.Register(public)
	login.Register(public, store)

	protected := brokerRoutes(conn, sandbox)
	if bot != nil {
		bot.Register(protected)
	}

	me.Register(protected)
	logout.Register(protected, store)
	public.Handle("/", store.Require(protected))

	return http.NewCrossOriginProtection().Handler(public)
}

func brokerRoutes(conn grpc.ClientConnInterface, sandbox bool) *http.ServeMux {
	c := brokerCalls(conn, sandbox)
	mux := http.NewServeMux()

	listshares.Register(mux, c.listshares)
	listbonds.Register(mux, c.listbonds)
	listetfs.Register(mux, c.listetfs)
	listfutures.Register(mux, c.listfutures)
	listcurrencies.Register(mux, c.listcurrencies)
	getinstrument.Register(mux, c.getinstrument)
	searchinstruments.Register(mux, c.searchinstruments)

	candles.Register(mux, c.candles)
	prices.Register(mux, c.prices)
	orderbook.Register(mux, c.orderbook)
	trades.Register(mux, c.trades)
	tradingstatus.Register(mux, c.tradingstatus)
	schedule.Register(mux, c.schedule)

	orders.Register(mux, c.orders)
	accounts.Register(mux, c.accounts)
	portfolio.Register(mux, c.portfolio)
	positions.Register(mux, c.positions)
	withdrawlimits.Register(mux, c.withdrawlimits)
	operations.Register(mux, c.operations)

	openaccount.Register(mux, c.openaccount)
	deposit.Register(mux, c.deposit)
	closeaccount.Register(mux, c.closeaccount)

	return mux
}

func unsupported[Q, R any](context.Context, *Q, ...grpc.CallOption) (*R, error) {
	return nil, status.Error(codes.Unimplemented, "unsupported broker operation")
}
