// Команда migrate готує базу: status і verify лише читають, up застосовує міграції.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
)

const usage = "usage: migrate status | verify | up"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("%s", usage)
	}
	base, err := database.Open(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer base.Close()
	switch args[0] {
	case "status":
		return show(base.MigrationStatus(ctx))
	case "verify":
		return show(base.Verify(ctx))
	case "up":
		if err := base.Migrate(ctx); err != nil {
			return err
		}
		return show(base.MigrationStatus(ctx))
	default:
		return fmt.Errorf("%s", usage)
	}
}

func show[T any](result T, err error) error {
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(result)
}
