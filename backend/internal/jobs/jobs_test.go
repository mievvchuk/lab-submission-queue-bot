package jobs

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/testdb"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/grades"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/schedule"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

func TestWeeklyLabReminder(t *testing.T) {
	base := testdb.New(t)
	testdb.SeedCatalog(t, base)
	store := catalog.NewStore(base)
	roster := students.NewService(base, 100, time.UTC)
	for id, name := range map[int64]string{7: "Коваль Ольга", 8: "Мельник Павло"} {
		if _, err := roster.Register(t.Context(), id, name); err != nil {
			t.Fatal(err)
		}
	}
	olha, _ := roster.Viewer(t.Context(), 7)
	enabled := true
	if _, err := roster.ChangeSettings(t.Context(), olha, students.SettingsChange{Labs: &enabled}); err != nil {
		t.Fatal(err)
	}
	j := Jobs{Base: base, Schedule: schedule.NewService(base, store, "ТЕСТ-1", time.UTC), Grades: grades.NewService(base, store, time.UTC), Location: time.UTC}
	// 4 жовтня 2026 — неділя.
	for _, moment := range []string{"2026-10-04T12:00:00Z", "2026-10-03T18:30:00Z", "2026-10-04T18:10:00Z", "2026-10-04T18:20:00Z", "2026-10-04T23:00:00Z"} {
		now, _ := time.Parse(time.RFC3339, moment)
		if err := j.Remind(t.Context(), now); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := base.Pool.Query(t.Context(), "SELECT telegram_id, body FROM notifications WHERE dedupe_key LIKE 'labs:%'")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var id int64
		var body string
		if err := rows.Scan(&id, &body); err != nil {
			t.Fatal(err)
		}
		count++
		if id != 7 || !strings.Contains(body, "ЛР 1") {
			t.Errorf("unexpected reminder to %d: %s", id, body)
		}
	}
	if count != 1 {
		t.Errorf("%d reminders, want one to the only subscriber", count)
	}
}
