package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// NewTSDBStoreWithoutMigrations opens the existing application database without
// creating tables or applying migrations. It is intended for narrowly scoped
// auxiliary services that only use already-provisioned schema.
func NewTSDBStoreWithoutMigrations(connString string) (*TSDBStore, error) {
	config, err := pgxpool.ParseConfig(connString)
	if err != nil {
		return nil, fmt.Errorf("parse database connection: %w", err)
	}

	config.MaxConns = 4
	config.MinConns = 0
	config.HealthCheckPeriod = time.Minute

	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	return &TSDBStore{pool: pool}, nil
}
