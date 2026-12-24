package database_test

import (
	"os"
	"strings"
	"testing"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/testdb"
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

func TestInvalidURLDoesNotLeakPassword(t *testing.T) {
	_, err := database.Open(t.Context(), "postgresql://user:very-private@host:port/db")
	if err == nil || strings.Contains(err.Error(), "very-private") {
		t.Fatalf("expected an error without the password, got %v", err)
	}
}

func TestMigrationsAreRepeatableAndReported(t *testing.T) {
	base := testdb.Empty(t)
	if err := base.Ready(t.Context()); err == nil {
		t.Fatal("an empty database must not be ready")
	}
	for range 2 {
		if err := base.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if err := base.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	status, err := base.MigrationStatus(t.Context())
	if err != nil || len(status) < 2 {
		t.Fatalf("status = %v, %v", status, err)
	}
	for _, item := range status {
		if !item.Applied {
			t.Errorf("%s is not applied", item.Name)
		}
	}
}

func TestVerifyFindsBrokenRows(t *testing.T) {
	base := testdb.New(t)
	ctx := t.Context()
	report, err := base.Verify(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for name, count := range report.Problems {
		if count != 0 {
			t.Errorf("a clean database reports %q", name)
		}
	}
	if _, err := base.Pool.Exec(ctx, `INSERT INTO queue_sessions (subject_id, teacher_id) VALUES (404, 1);
		INSERT INTO queue_entries (session_id, position) SELECT id, 3 FROM queue_sessions`); err != nil {
		t.Fatal(err)
	}
	if report, err = base.Verify(ctx); err != nil {
		t.Fatal(err)
	}
	if report.Rows["queue_entries"] != 1 || report.Problems["queue_sessions without subject"] != 1 || report.Problems["positions with gaps"] != 1 {
		t.Errorf("unexpected report: %+v", report)
	}
}

func TestTxRollsBackOnError(t *testing.T) {
	base := testdb.New(t)
	ctx := t.Context()
	err := base.Tx(ctx, func(q *db.Queries) error {
		if _, err := q.InsertUser(ctx, db.InsertUserParams{TelegramID: 1, FullName: "Тестовий Студент"}); err != nil {
			return err
		}
		return os.ErrInvalid
	})
	if err == nil {
		t.Fatal("expected the original error")
	}
	if _, err := base.GetUser(ctx, 1); !database.Missing(err) {
		t.Fatalf("the user must be rolled back, got %v", err)
	}
}
