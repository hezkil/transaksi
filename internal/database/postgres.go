package database

import (
	"context"
	"fmt"
	"log"
	"time"

	"transaksi-service/internal/config"

	"github.com/jackc/pgx/v5/pgxpool"
)

func NewPostgresPool(cfg *config.Config) (*pgxpool.Pool, error) {
	dsn := cfg.DatabaseURL()

	var pool *pgxpool.Pool
	var err error

	// Retry up to 10 times to handle container startup ordering cleanly
	for attempt := 1; attempt <= 10; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		pool, err = pgxpool.New(ctx, dsn)
		if err == nil {
			err = pool.Ping(ctx)
		}
		cancel()

		if err == nil {
			log.Printf("Connected to PostgreSQL (%s:%s/%s)", cfg.DBHost, cfg.DBPort, cfg.DBName)
			return pool, nil
		}

		if pool != nil {
			pool.Close()
		}
		log.Printf("Waiting for PostgreSQL (%s:%s/%s) attempt %d/10: %v", cfg.DBHost, cfg.DBPort, cfg.DBName, attempt, err)
		time.Sleep(2 * time.Second)
	}

	return nil, fmt.Errorf("failed to connect to PostgreSQL after retries: %w", err)
}
