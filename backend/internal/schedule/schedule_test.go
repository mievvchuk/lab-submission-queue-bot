package schedule

import (
	"os"
	"testing"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/testdb"
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

const lessonsSQL = `
INSERT INTO schedule_lessons (id, day_key, week_type, pair, position, subject, teacher, room, lessons, start_time, end_time, note) VALUES
	(1, 'monday', 'denominator', 1, 0, 'Тестовий модуль Альфа', '', '', '', '', '', ''),
	(2, 'monday', 'denominator', 2, 0, 'Тестовий модуль Бета', 'Умовний Є.С.', '101', '', '', '', ''),
	(3, 'monday', 'denominator', 3, 0, 'Тестовий модуль Гама', 'Зразковий Д.С.', '102', '', '', '', ''),
	(4, 'monday', 'numerator', 1, 0, 'Тестовий модуль Гама', 'Зразковий Д.С.', '102', '', '', '', '');
INSERT INTO schedule_teachers (lesson_id, position, name, room) VALUES (1, 0, 'Макетний В.С.', '201'), (1, 1, 'Зразковий Д.С.', NULL);
INSERT INTO replacements (date, group_name, lesson_number, new_subject, teacher, room) VALUES
	('2026-12-21', 'ТЕСТ-1', 2, 'Тестовий модуль Бета', NULL, '305'),
	('2026-12-21', 'ТЕСТ-2', 1, 'Чужа група', NULL, NULL),
	('2026-12-21', 'ТЕСТ-1', 3, 'Скасовано', NULL, NULL);
INSERT INTO working_saturdays (date, replaces_day, week_type, pairs_count) VALUES ('2026-12-26', 'monday', 'denominator', 2);
SELECT setval('schedule_lessons_id_seq', 10);`

func TestWeek(t *testing.T) {
	base := testdb.New(t)
	testdb.SeedCatalog(t, base)
	if _, err := base.Pool.Exec(t.Context(), lessonsSQL); err != nil {
		t.Fatal(err)
	}
	s := NewService(base, catalog.NewStore(base), "ТЕСТ-1", time.UTC)
	s.now = func() time.Time { return time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC) } // Четвер, 52-й тиждень.
	days, err := s.Week(t.Context(), 0)
	if err != nil || len(days) != 6 {
		t.Fatalf("expected five days and a working Saturday, got %d, %v", len(days), err)
	}
	monday, saturday := days[0], days[5]
	if monday.Date != "2026-12-21" || monday.Week != "Знаменник" || !days[3].Today || len(monday.Lessons) != 3 {
		t.Fatalf("unexpected Monday: %+v", monday)
	}
	if first := monday.Lessons[0]; first.Teacher != "Макетний В.С. (201), Зразковий Д.С." || len(first.Teachers) != 2 || first.Start != "08:30" {
		t.Errorf("unexpected teachers: %+v", first)
	}
	if changed := monday.Lessons[1]; !changed.Replacement || changed.Room != "305" || changed.Teacher != "Умовний Є.С." {
		t.Errorf("the replacement must keep the known teacher: %+v", changed)
	}
	if !monday.Lessons[2].Cancelled {
		t.Error("the third lesson is cancelled")
	}
	if saturday.Instead != "Понеділок" || len(saturday.Lessons) != 2 {
		t.Errorf("unexpected Saturday: %+v", saturday)
	}
	next, err := s.Week(t.Context(), 1)
	if err != nil || next[0].Week != "Чисельник" || len(next[0].Lessons) != 1 {
		t.Errorf("unexpected next week: %+v, %v", next[0], err)
	}
}

func TestFinishedSubjectIsHidden(t *testing.T) {
	base := testdb.New(t)
	testdb.SeedCatalog(t, base)
	last := time.Date(2026, 12, 21, 11, 50, 0, 0, time.UTC)
	if _, err := base.Pool.Exec(t.Context(), lessonsSQL+` DELETE FROM replacements;
		INSERT INTO subject_pair_plans (subject_key, subject_name, base_count, end_date, saved_at, completed_at)
		VALUES ('тестовиймодульгама', 'Тестовий модуль Гама', 1, '', 0, 1798372200)`); err != nil {
		t.Fatal(err)
	}
	if _, err := base.Pool.Exec(t.Context(), "UPDATE subject_pair_plans SET completed_at = $1", last.Unix()); err != nil {
		t.Fatal(err)
	}
	s := NewService(base, catalog.NewStore(base), "ТЕСТ-1", time.UTC)
	s.now = func() time.Time { return last.Add(time.Minute) }
	today, err := s.Today(t.Context())
	if err != nil || len(today.Lessons) != 3 {
		t.Fatalf("the last lesson must stay visible until it ends: %+v, %v", today, err)
	}
	if next, _ := s.Week(t.Context(), 1); len(next[0].Lessons) != 0 {
		t.Errorf("a finished subject is still planned: %+v", next[0])
	}
}

func TestCurrent(t *testing.T) {
	for clock, want := range map[string]int{"08:29": 0, "08:30": 1, "09:49": 1, "09:50": 0, "16:09": 5, "20:00": 0} {
		moment, _ := time.Parse("15:04", clock)
		if got := Current(moment); got != want {
			t.Errorf("%s: pair %d, want %d", clock, got, want)
		}
	}
}
