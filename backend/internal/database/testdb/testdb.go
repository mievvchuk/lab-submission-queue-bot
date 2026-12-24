// Package testdb дає кожному тесту власну копію порожньої бази PostgreSQL.
package testdb

import (
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
)

var template struct {
	sync.Once
	name string
	err  error
}

// New створює базу з усіма міграціями. TEST_DATABASE_URL має вказувати на окремий тестовий сервер.
func New(t testing.TB) *database.DB {
	t.Helper()
	admin := serverURL(t)
	template.Do(func() { template.name, template.err = createTemplate(admin) })
	if template.err != nil {
		t.Fatalf("prepare the template database: %v", template.err)
	}
	return open(t, create(t, admin, " TEMPLATE "+template.name))
}

// Empty створює базу без таблиць — для перевірки самих міграцій.
func Empty(t testing.TB) *database.DB {
	t.Helper()
	return open(t, create(t, serverURL(t), ""))
}

func serverURL(t testing.TB) string {
	t.Helper()
	address := os.Getenv("TEST_DATABASE_URL")
	if address == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("TEST_DATABASE_URL is required in CI")
		}
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL tests")
	}
	return address
}

func createTemplate(admin string) (string, error) {
	name := "go_template_" + strings.ToLower(rand.Text()[:12])
	if err := execute(admin, "CREATE DATABASE "+name); err != nil {
		return "", err
	}
	base, err := database.Open(context.Background(), withDatabase(admin, name))
	if err != nil {
		return "", err
	}
	defer base.Close()
	return name, base.Migrate(context.Background())
}

// Cleanup видаляє шаблон. Викликається з TestMain пакетів, що працюють із базою.
func Cleanup() {
	if template.name != "" {
		_ = execute(os.Getenv("TEST_DATABASE_URL"), "DROP DATABASE IF EXISTS "+template.name+" WITH (FORCE)")
	}
}

func create(t testing.TB, admin, options string) string {
	t.Helper()
	name := "go_test_" + strings.ToLower(rand.Text()[:12])
	if err := execute(admin, "CREATE DATABASE "+name+options); err != nil {
		t.Fatalf("create a test database: %v", err)
	}
	t.Cleanup(func() {
		if err := execute(admin, "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Errorf("drop the test database: %v", err)
		}
	})
	return withDatabase(admin, name)
}

func open(t testing.TB, address string) *database.DB {
	t.Helper()
	base, err := database.Open(t.Context(), address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(base.Close)
	return base
}

func execute(address, statement string) error {
	ctx := context.Background()
	connection, err := pgx.Connect(ctx, address)
	if err != nil {
		return err
	}
	defer connection.Close(ctx)
	_, err = connection.Exec(ctx, statement)
	return err
}

func withDatabase(address, name string) string {
	target, err := url.Parse(address)
	if err != nil {
		return address
	}
	target.Path = "/" + name
	return target.String()
}
