package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"google.golang.org/grpc"

	"aprol/backend/internal/auth"
	"aprol/backend/internal/database"
	"aprol/backend/internal/features/engine"
	"aprol/backend/internal/tinvest"
)

type bearer string

func (b bearer) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"authorization": "Bearer " + string(b)}, nil
}

func (bearer) RequireTransportSecurity() bool { return true }

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("cannot load .env")
	}

	pool, err := database.Open(context.Background())
	if err != nil {
		return err
	}

	if pool == nil {
		return errors.New("authentication requires PostgreSQL: run make db-up and make migrate")
	}
	defer pool.Close()

	if _, err := pool.Exec(context.Background(), "SELECT 1 FROM aprol.users, aprol.sessions LIMIT 0"); err != nil {
		return errors.New("authentication schema unavailable: run make migrate")
	}

	log.Print("PostgreSQL connected")

	env := os.Getenv("T_INVEST_ENV")
	endpoint := "sandbox-invest-public-api.tbank.ru:443"

	switch env {
	case "", "sandbox":
	case "production":
		endpoint = "invest-public-api.tbank.ru:443"
	default:
		return errors.New("T_INVEST_ENV must be sandbox or production")
	}

	var client grpc.ClientConnInterface

	if token := strings.TrimSpace(os.Getenv("T_INVEST_TOKEN")); token != "" {
		creds, err := tinvest.Credentials()
		if err != nil {
			return err
		}

		conn, err := grpc.NewClient(
			endpoint,
			grpc.WithTransportCredentials(creds),
			grpc.WithPerRPCCredentials(bearer(token)),
		)
		if err != nil {
			return err
		}

		defer func() {
			if err := conn.Close(); err != nil {
				log.Print("failed to close broker connection")
			}
		}()

		client = conn
	}

	c := brokerCalls(client, env != "production")

	bot, err := engine.New(context.Background(), pool, endpoint, engine.Broker{
		Bond: c.bond, Prices: c.prices,
		Orders: c.orders, Instrument: c.getinstrument, Positions: c.positions, Portfolio: c.portfolio,
		Status: c.tradingstatus, Candles: c.candles, Stops: c.stops,
	})
	if err != nil {
		return errors.New("engine schema unavailable: run make migrate")
	}

	server := &http.Server{
		Addr:              "127.0.0.1:8080",
		Handler:           routes(client, env != "production", auth.Store{DB: pool}, bot),
		ReadHeaderTimeout: 5 * time.Second,
	}

	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		return err
	}

	if client != nil {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		go bot.Run(ctx)
	}

	log.Printf("Successfully run: http://%s", listener.Addr())

	return server.Serve(listener)
}
