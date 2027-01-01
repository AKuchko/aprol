package main

import (
	"context"
	"errors"
	"log"
	"os"

	"github.com/joho/godotenv"

	"aprol/backend/internal/database"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	if len(os.Args) != 2 || (os.Args[1] != "status" && os.Args[1] != "up" && os.Args[1] != "down") {
		return errors.New("usage: migrate up|down|status")
	}

	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("cannot load .env")
	}

	ctx := context.Background()

	pool, err := database.Open(ctx)
	if err != nil {
		return err
	}

	if pool == nil {
		return errors.New("database not configured: run make db-up")
	}
	defer pool.Close()

	return database.Migrate(ctx, pool, os.Args[1])
}
