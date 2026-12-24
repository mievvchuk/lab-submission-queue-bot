// Package database відкриває PostgreSQL, виконує міграції та транзакції.
// Запити описано в sql/queries, код у підпакеті db згенеровано sqlc.
package database

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
)

const maxConnections = 6 // Пулер Supabase дозволяє 15 з'єднань, а під час випуску працюють дві копії сервера.

// DB поєднує пул із типізованими запитами поза транзакцією.
type DB struct {
	*db.Queries
	Pool *pgxpool.Pool
}

func Open(ctx context.Context, url string) (*DB, error) {
	config, err := parse(url)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	return &DB{Queries: db.New(pool), Pool: pool}, nil
}

func parse(url string) (*pgxpool.Config, error) {
	// Пулер Supabase не підтримує channel_binding.
	url = strings.Replace(url, "&channel_binding=require", "", 1)
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		// Текст помилки pgx може містити частину рядка з'єднання.
		return nil, errors.New("DATABASE_URL is not a valid PostgreSQL connection string")
	}
	config.MaxConns = maxConnections
	config.MaxConnIdleTime = 5 * time.Minute
	config.ConnConfig.ConnectTimeout = 10 * time.Second
	// Пулер у режимі транзакцій не зберігає іменовані підготовлені запити.
	config.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeCacheDescribe
	return config, nil
}

func (d *DB) Close() { d.Pool.Close() }

// Ready перевіряє з'єднання і те, що міграції Go-версії застосовано.
func (d *DB) Ready(ctx context.Context) error {
	var migrated bool
	// Остання колонка, без якої запити не працюють.
	const check = `SELECT to_regclass('notifications') IS NOT NULL AND EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'catalog_subjects' AND column_name = 'is_archived')`
	if err := d.Pool.QueryRow(ctx, check).Scan(&migrated); err != nil {
		return err
	}
	if !migrated {
		return errors.New("database schema is outdated: run the migrate command")
	}
	return nil
}

// Tx виконує зміни атомарно: будь-яка помилка скасовує їх усі.
func (d *DB) Tx(ctx context.Context, change func(q *db.Queries) error) error {
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error { return change(d.WithTx(tx)) })
}

// Missing — запит не знайшов рядка.
func Missing(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// Duplicate — порушено унікальний індекс.
func Duplicate(err error) bool {
	var failure *pgconn.PgError
	return errors.As(err, &failure) && failure.Code == "23505"
}
