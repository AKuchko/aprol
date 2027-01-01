package database

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Open allows running the market API without PostgreSQL until local DB setup.
func Open(ctx context.Context) (*pgxpool.Pool, error) {
	if os.Getenv("PGPASSWORD") == "" && os.Getenv("APROL_DB_ENABLED") != "true" {
		return nil, nil
	}

	for _, key := range []string{"PGDATABASE", "PGUSER", "PGHOST", "PGPASSWORD"} {
		if os.Getenv(key) == "" {
			return nil, fmt.Errorf("missing %s", key)
		}
	}

	cfg, err := pgxpool.ParseConfig("")
	if err != nil {
		return nil, errors.New("invalid PostgreSQL configuration")
	}

	cfg.MaxConns = 10
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("PostgreSQL connection failed (run make db-up): %w", err)
	}

	return pool, nil
}
