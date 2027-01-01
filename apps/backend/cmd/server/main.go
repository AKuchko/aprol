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
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"

	"aprol/backend/internal/features/health"
	"aprol/backend/internal/features/listshares"
	"aprol/backend/internal/tinvest"
)

type bearer string

func (b bearer) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"authorization": "Bearer " + string(b)}, nil
}

func (bearer) RequireTransportSecurity() bool { return true }

func routes(client listshares.Client) http.Handler {
	mux := http.NewServeMux()
	health.Register(mux)
	listshares.Register(mux, client)
	return mux
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("cannot load .env")
	}

	endpoint := "sandbox-invest-public-api.tbank.ru:443"
	switch os.Getenv("T_INVEST_ENV") {
	case "", "sandbox":
	case "production":
		endpoint = "invest-public-api.tbank.ru:443"
	default:
		return errors.New("T_INVEST_ENV must be sandbox or production")
	}

	var client listshares.Client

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
		client = pb.NewInstrumentsServiceClient(conn)
	}

	server := &http.Server{
		Addr:              "127.0.0.1:8080",
		Handler:           routes(client),
		ReadHeaderTimeout: 5 * time.Second,
	}

	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		return err
	}

	log.Printf("Successfully run: http://%s", listener.Addr())

	return server.Serve(listener)
}
