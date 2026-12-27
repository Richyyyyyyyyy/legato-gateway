// Package database owns connection lifetimes and the schema upgrade boundary.
// Domain packages receive a transaction, never another module's repository.
package database

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Pools struct {
	Admission *pgxpool.Pool
	Finish    *pgxpool.Pool
}

func Open(ctx context.Context, dsn string) (*Pools, error) {
	if dsn == "" {
		return nil, errors.New("set LEGATO_DATABASE_URL")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid LEGATO_DATABASE_URL")
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = "legato,pg_catalog"
	cfg.ConnConfig.RuntimeParams["application_name"] = "legato"
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = "10000"
	cfg.ConnConfig.RuntimeParams["lock_timeout"] = "3000"
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second
	cfg.MaxConns = 12
	cfg.MinConns = 0
	admission, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("initialize database pool")
	}
	// Keep terminal evidence and recovery schedulable even at the admission cap.
	cfg = cfg.Copy()
	cfg.MaxConns = 4
	finish, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		admission.Close()
		return nil, errors.New("initialize completion pool")
	}
	pools := &Pools{admission, finish}
	if err = admission.Ping(ctx); err != nil {
		pools.Close()
		return nil, errors.New("database unavailable")
	}
	return pools, nil
}

func (p *Pools) Close() {
	p.Admission.Close()
	p.Finish.Close()
}

func Tx(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	// Admission takes a fresh snapshot after waiting for a scope lock.
	// Do not inherit a deployment's repeatable-read default here.
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, fn)
}

// TxBatch sends BEGIN and the first statements together. Close must finish
// before fn can use the transaction. Even a failed batch owns a transaction
// handle that must be released.
func TxBatch(ctx context.Context, pool *pgxpool.Pool, first func(*pgx.Batch), fn func(pgx.Tx) error) error {
	var b pgx.Batch
	b.BeginTx(pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	first(&b)
	results := pool.SendBatch(ctx, &b)
	tx := results.Tx()
	defer func() { _ = tx.Rollback(ctx) }()
	if err := results.Close(); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
