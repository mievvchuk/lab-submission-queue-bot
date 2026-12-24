package schedule

import (
	"testing"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

func TestRemaining(t *testing.T) {
	s, base := newEditor(t)
	ctx := t.Context()
	const beta, gamma = "Тестовий модуль Бета", "Тестовий модуль Гама"
	save := func(subject string, count int) {
		t.Helper()
		if err := s.SaveRemaining(ctx, boss, subject, &count); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(subject string, count int, last string) {
		t.Helper()
		rows, err := s.Remaining(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.Subject == subject {
				if row.Count == nil || *row.Count != count || row.LastDate != last || row.SubjectID == 0 {
					t.Errorf("%s: unexpected %+v, count %v", subject, row, row.Count)
				}
				return
			}
		}
		t.Errorf("%s is missing", subject)
	}
	if rows, err := s.Remaining(ctx); err != nil || len(rows) != 3 || rows[0].Count != nil {
		t.Fatalf("unexpected subjects: %+v, %v", rows, err)
	}
	save(gamma, 3)
	save(beta, 1)
	expect(gamma, 3, "2027-01-11")
	expect(beta, 1, "2026-12-26") // Робоча субота.

	// Скасована пара не рахується, навіть якщо попередня версія вже архівувала заміну.
	cancel := func(date string, archived bool) {
		t.Helper()
		_, err := base.Pool.Exec(ctx, "INSERT INTO replacements (date, group_name, lesson_number, new_subject, is_archived) VALUES ($1, 'ТЕСТ-1', 1, 'Немає пари', $2)", date, archived)
		if err != nil {
			t.Fatal(err)
		}
	}
	cancel("2027-01-04", false)
	expect(gamma, 3, "2027-01-18")
	s.now = func() time.Time { return time.Date(2026, 12, 28, 8, 30, 0, 0, time.UTC) }
	expect(gamma, 2, "2027-01-18")
	expect(beta, 0, "2026-12-26")
	s.now = func() time.Time { return time.Date(2027, 1, 5, 9, 0, 0, 0, time.UTC) }
	expect(gamma, 2, "2027-01-18")

	// Сповіщення про кожне число надходить один раз.
	for range 2 {
		if err := s.NoticeRemaining(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var sent int
	if err := base.Pool.QueryRow(ctx, "SELECT count(*) FROM notifications WHERE dedupe_key LIKE 'subject_pairs_notice:%'").Scan(&sent); err != nil || sent != 2 {
		t.Errorf("sent %d notices, %v", sent, err)
	}

	// Після кінця семестру пар немає.
	s.SemesterEnd = time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC)
	expect(gamma, 2, "")
	if err := s.SaveRemaining(ctx, boss, gamma, nil); err != nil {
		t.Fatal(err)
	}
	if rows, _ := s.Remaining(ctx); rows[2].Count != nil {
		t.Errorf("counting is still on: %+v", rows[2])
	}
	zero := 0
	if err := s.SaveRemaining(ctx, boss, gamma, &zero); !apperr.Is(err, apperr.Invalid) {
		t.Errorf("zero was accepted: %v", err)
	}
	if err := s.SaveRemaining(ctx, students.Student{TelegramID: 7}, gamma, nil); !apperr.Is(err, apperr.Forbidden) {
		t.Errorf("a student changed the count: %v", err)
	}
}
