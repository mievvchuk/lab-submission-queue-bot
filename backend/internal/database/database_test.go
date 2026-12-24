package database_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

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

// schema описує колонки, обмеження й індекси, крім службової таблиці goose.
const schema = `
	SELECT table_name || '.' || column_name || ' ' || data_type || ' ' || is_nullable || ' ' || coalesce(column_default, '') FROM information_schema.columns WHERE table_schema = 'public'
	UNION SELECT conrelid::regclass || ' ' || conname || ' ' || pg_get_constraintdef(oid) FROM pg_constraint WHERE connamespace = 'public'::regnamespace
	UNION SELECT indexdef FROM pg_indexes WHERE schemaname = 'public'`

func lines(t *testing.T, base *database.DB, query string) []string {
	t.Helper()
	rows, err := base.Pool.Query(t.Context(), query)
	if err != nil {
		t.Fatal(err)
	}
	result, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	result = slices.DeleteFunc(result, func(line string) bool { return strings.Contains(line, "goose_db_version") })
	slices.Sort(result)
	return result
}

func TestPreviousVersionSurvivesMigration(t *testing.T) {
	previous, err := os.ReadFile("testdata/previous_version.sql")
	if err != nil {
		t.Fatal(err)
	}
	base := testdb.Empty(t)
	if _, err := base.Pool.Exec(t.Context(), string(previous)); err != nil {
		t.Fatal(err)
	}
	// Кожен рядок старих таблиць як JSON. Нову колонку is_archived не порівнюємо.
	tables := lines(t, base, "SELECT tablename::text FROM pg_tables WHERE schemaname = 'public'")
	content := func() map[string][]string {
		result := map[string][]string{}
		for _, table := range tables {
			result[table] = lines(t, base, "SELECT (to_jsonb(r) - 'is_archived')::text FROM "+table+" r")
		}
		return result
	}
	before := content()
	if len(before["queue_entries"]) != 5 || len(before["users"]) != 3 || len(before["journal_cells"]) != 1 {
		t.Fatalf("the sample database is incomplete: %v", before)
	}
	for range 2 {
		if err := base.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if err := base.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	for table, rows := range content() {
		if !slices.Equal(rows, before[table]) {
			t.Errorf("%s changed:\n%v\n%v", table, before[table], rows)
		}
	}
	migrated, fresh := lines(t, base, schema), lines(t, testdb.New(t), schema)
	for _, line := range migrated {
		if !slices.Contains(fresh, line) {
			t.Errorf("only in the migrated database: %s", line)
		}
	}
	for _, line := range fresh {
		if !slices.Contains(migrated, line) {
			t.Errorf("only in a new database: %s", line)
		}
	}
}
