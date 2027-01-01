package main

import (
	"log"
	"net/http"
	"time"

	"aprol/backend/internal/features/health"
)

func routes() http.Handler {
	mux := http.NewServeMux()
	health.Register(mux)
	return mux
}

func main() {
	server := &http.Server{
		Addr:              "127.0.0.1:8080",
		Handler:           routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Fatal(server.ListenAndServe())
}
