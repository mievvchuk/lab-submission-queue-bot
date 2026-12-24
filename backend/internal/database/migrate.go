package database

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/migrations"
)

// Migration описує одну міграцію та чи її вже застосовано.
type Migration struct {
	Name    string `json:"name"`
	Applied bool   `json:"applied"`
}

func (d *DB) Migrate(ctx context.Context) error {
	return d.withProvider(func(provider *goose.Provider) error {
		_, err := provider.Up(ctx)
		return err
	})
}

// MigrationStatus лише читає стан: нічого в базі не змінює, окрім службової таблиці goose.
func (d *DB) MigrationStatus(ctx context.Context) ([]Migration, error) {
	var result []Migration
	err := d.withProvider(func(provider *goose.Provider) error {
		status, err := provider.Status(ctx)
		for _, item := range status {
			result = append(result, Migration{Name: item.Source.Path, Applied: item.State == goose.StateApplied})
		}
		return err
	})
	return result, err
}

func (d *DB) withProvider(use func(*goose.Provider) error) error {
	connection := stdlib.OpenDBFromPool(d.Pool)
	defer connection.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, connection, migrations.Files)
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	return use(provider)
}
