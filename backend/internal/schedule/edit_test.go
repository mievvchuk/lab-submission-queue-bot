package schedule

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/testdb"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

var boss = students.Student{TelegramID: 100, Admin: true}

const monday = "2026-12-28" // Чисельник: 53-й тиждень.

func newEditor(t *testing.T) (*Service, *database.DB) {
	t.Helper()
	base := testdb.New(t)
	testdb.SeedCatalog(t, base)
	if _, err := base.Pool.Exec(t.Context(), lessonsSQL+`
		INSERT INTO users (telegram_id, full_name, is_blocked) VALUES (100, 'Власник Бота', FALSE), (7, 'Коваль Ольга', FALSE), (8, 'Мельник Павло', TRUE)`); err != nil {
		t.Fatal(err)
	}
	s := NewService(base, catalog.NewStore(base), "ТЕСТ-1", time.UTC)
	s.now = func() time.Time { return time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC) }
	return s, base
}

func (s *Service) must(t *testing.T, date string) Changes {
	t.Helper()
	changes, err := s.Changes(t.Context(), boss, date)
	if err != nil {
		t.Fatal(err)
	}
	return changes
}

func (s *Service) lessons(t *testing.T, date string) []Lesson {
	t.Helper()
	day, _ := time.ParseInLocation(time.DateOnly, date, time.UTC)
	days, err := s.Days(t.Context(), day, 1)
	if err != nil {
		t.Fatal(err)
	}
	return days[0].Lessons
}

func TestSaveSlot(t *testing.T) {
	s, _ := newEditor(t)
	before, err := s.Timetable(t.Context(), boss)
	if err != nil || len(before.Lessons) != 4 {
		t.Fatalf("unexpected timetable: %+v, %v", before, err)
	}
	slot := Slot{Revision: before.Revision, Day: "monday", Weeks: []string{numerator, denominator}, Pair: 1, Lessons: []BaseLesson{
		{Subject: " Новий предмет ", Teachers: []Teacher{{"Макетний В.С.", "201"}, {"Умовний Є.С.", ""}}},
		{Subject: "Друга підгрупа", Note: "Онлайн", Teachers: []Teacher{{"", "305"}}},
	}}
	if err := s.SaveSlot(t.Context(), boss, slot); err != nil {
		t.Fatal(err)
	}
	lessons := s.lessons(t, monday)
	if len(lessons) != 2 || lessons[0].Subject != "Новий предмет" || lessons[0].Teacher != "Макетний В.С. (201), Умовний Є.С." ||
		lessons[1].Room != "305" || lessons[1].Note != "Онлайн" || lessons[0].Start != "08:30" {
		t.Errorf("unexpected lessons: %+v", lessons)
	}
	if err := s.SaveSlot(t.Context(), boss, slot); apperr.CodeOf(err) != "stale" {
		t.Errorf("an old screen overwrote the timetable: %v", err)
	}
	after, _ := s.Timetable(t.Context(), boss)
	if err := s.SaveSlot(t.Context(), boss, Slot{Revision: after.Revision, Day: "monday", Weeks: []string{numerator}, Pair: 1}); err != nil {
		t.Fatal(err)
	}
	if left := s.lessons(t, monday); len(left) != 0 {
		t.Errorf("the slot is not empty: %+v", left)
	}
	if other := s.lessons(t, "2027-01-11"); len(other) == 0 {
		t.Error("the other week must keep its lessons")
	}
}

func TestSaveSlotRejectsBadInput(t *testing.T) {
	s, _ := newEditor(t)
	good := []BaseLesson{{Subject: "Предмет"}}
	for name, slot := range map[string]Slot{
		"day":     {Day: "someday", Weeks: []string{numerator}, Pair: 1, Lessons: good},
		"week":    {Day: "monday", Weeks: []string{"both"}, Pair: 1, Lessons: good},
		"no week": {Day: "monday", Pair: 1, Lessons: good},
		"pair":    {Day: "monday", Weeks: []string{numerator}, Pair: 6, Lessons: good},
		"subject": {Day: "monday", Weeks: []string{numerator}, Pair: 1, Lessons: []BaseLesson{{Subject: "  "}}},
		"long":    {Day: "monday", Weeks: []string{numerator}, Pair: 1, Lessons: []BaseLesson{{Subject: strings.Repeat("я", 201)}}},
		"teacher": {Day: "monday", Weeks: []string{numerator}, Pair: 1, Lessons: []BaseLesson{{Subject: "Предмет", Teachers: []Teacher{{"А", ""}, {"", "1"}}}}},
	} {
		if err := s.SaveSlot(t.Context(), boss, slot); !apperr.Is(err, apperr.Invalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSaveChanges(t *testing.T) {
	s, base := newEditor(t)
	start := s.must(t, monday)
	if len(start.Planned) != 1 || len(start.Replacements) != 0 {
		t.Fatalf("unexpected day: %+v", start)
	}
	save := func(changes ...Replacement) Changes {
		t.Helper()
		if err := s.SaveChanges(t.Context(), boss, monday, s.must(t, monday).Revision, changes); err != nil {
			t.Fatal(err)
		}
		return s.must(t, monday)
	}
	save(Replacement{Pair: 1, Subject: "Немає пари"}, Replacement{Pair: 2, Subject: "Заміна", Room: "404"}, Replacement{Subject: "Екзамен: Бета", Time: "9:15"})
	lessons := s.lessons(t, monday)
	if len(lessons) != 3 || !lessons[0].Cancelled || lessons[0].Subject != "Тестовий модуль Гама" ||
		lessons[1].Start != "09:15" || lessons[1].End != "" || lessons[2].Room != "404" {
		t.Errorf("unexpected lessons: %+v", lessons)
	}
	if err := s.SaveChanges(t.Context(), boss, monday, start.Revision, nil); apperr.CodeOf(err) != "stale" {
		t.Errorf("an old screen erased the changes: %v", err)
	}
	if left := save(Replacement{Pair: 2, Subject: "Заміна"}); len(left.Replacements) != 1 || left.Replacements[0].Room != "" {
		t.Errorf("unexpected replacements: %+v", left.Replacements)
	}
	var archived int
	var old string
	if err := base.Pool.QueryRow(t.Context(), "SELECT count(*), min(old_subject) FROM replacements WHERE date = $1 AND is_archived", monday).Scan(&archived, &old); err != nil {
		t.Fatal(err)
	}
	if archived != 2 || old != "Тестовий модуль Гама" {
		t.Errorf("removed changes must stay archived: %d, %q", archived, old)
	}
	if other := s.must(t, "2027-01-04"); len(other.Replacements) != 0 {
		t.Error("another day was changed")
	}
	days, err := s.ChangedDays(t.Context(), boss)
	if err != nil || !slices.Equal(days, []ChangedDay{{monday, 1}}) {
		t.Errorf("unexpected days: %+v, %v", days, err)
	}
}

func TestSaveChangesRejectsBadInput(t *testing.T) {
	s, _ := newEditor(t)
	known := s.must(t, monday).Revision
	for name, changes := range map[string][]Replacement{
		"pair":      {{Pair: 0, Subject: "Предмет"}},
		"subject":   {{Pair: 1}},
		"exam time": {{Pair: 1, Subject: "Іспит", Time: "25:00"}},
		"repeated":  {{Pair: 1, Subject: "Предмет"}, {Pair: 1, Subject: "предмет "}},
	} {
		if err := s.SaveChanges(t.Context(), boss, monday, known, changes); !apperr.Is(err, apperr.Invalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for date, kind := range map[string]apperr.Kind{"2026-12-23": apperr.Conflict, "28.12.2026": apperr.Invalid, "2028-12-28": apperr.Invalid} {
		if err := s.SaveChanges(t.Context(), boss, date, known, nil); !apperr.Is(err, kind) {
			t.Errorf("%s: %v", date, err)
		}
	}
}

// Два координатори зберігають той самий день одночасно: перемагає один, другий бачить попередження.
func TestConcurrentChanges(t *testing.T) {
	s, _ := newEditor(t)
	known := s.must(t, monday).Revision
	results := make([]error, 8)
	var group sync.WaitGroup
	for i := range results {
		group.Go(func() {
			results[i] = s.SaveChanges(t.Context(), boss, monday, known, []Replacement{{Pair: i%5 + 1, Subject: "Предмет"}})
		})
	}
	group.Wait()
	saved := 0
	for _, err := range results {
		if err == nil {
			saved++
		} else if apperr.CodeOf(err) != "stale" {
			t.Error(err)
		}
	}
	if saved != 1 || len(s.must(t, monday).Replacements) != 1 {
		t.Errorf("%d saves won", saved)
	}
}

func TestSaturdays(t *testing.T) {
	s, _ := newEditor(t)
	list, err := s.Saturdays(t.Context(), boss)
	if err != nil || len(list) != saturdays || list[0] != (Saturday{"2026-12-26", "monday", denominator, 2}) || list[1].Day != "" {
		t.Fatalf("unexpected Saturdays: %+v, %v", list, err)
	}
	if err := s.SaveSaturday(t.Context(), boss, Saturday{Date: "2027-01-02", Day: "monday", Week: numerator}); err != nil {
		t.Fatal(err)
	}
	if lessons := s.lessons(t, "2027-01-02"); len(lessons) != 1 {
		t.Errorf("unexpected lessons: %+v", lessons)
	}
	if err := s.SaveSaturday(t.Context(), boss, Saturday{Date: "2027-01-02"}); err != nil || len(s.lessons(t, "2027-01-02")) != 0 {
		t.Errorf("the Saturday is still working: %v", err)
	}
	for _, bad := range []Saturday{{Date: monday, Day: "monday"}, {Date: "2027-01-02", Day: "sunday"}, {Date: "2027-01-02", Day: "monday", Pairs: 6}, {Date: "2027-01-02", Day: "monday", Week: "x"}} {
		if err := s.SaveSaturday(t.Context(), boss, bad); !apperr.Is(err, apperr.Invalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	s.now = func() time.Time { return time.Date(2026, 12, 26, 13, 30, 0, 0, time.UTC) }
	if err := s.SaveSaturday(t.Context(), boss, Saturday{Date: "2026-12-26"}); !apperr.Is(err, apperr.Conflict) {
		t.Errorf("a finished Saturday was changed: %v", err)
	}
	if list, _ := s.Saturdays(t.Context(), boss); list[0].Date != "2027-01-02" {
		t.Errorf("a finished Saturday is still listed: %+v", list[0])
	}
}

func TestAnnounce(t *testing.T) {
	s, base := newEditor(t)
	count := func() (total int) {
		t.Helper()
		if err := base.Pool.QueryRow(t.Context(), "SELECT count(*) FROM notifications").Scan(&total); err != nil {
			t.Fatal(err)
		}
		return total
	}
	save := func(changes ...Replacement) {
		t.Helper()
		if err := s.SaveChanges(t.Context(), boss, monday, s.must(t, monday).Revision, changes); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Announce(t.Context(), boss, monday); !apperr.Is(err, apperr.Conflict) {
		t.Errorf("an ordinary day was announced: %v", err)
	}
	save(Replacement{Pair: 1, Subject: "<Заміна>"})
	if count() != 0 {
		t.Error("saving alone must not notify the group")
	}
	if err := s.Announce(t.Context(), boss, monday); err != nil || count() != 2 {
		t.Fatalf("everyone except the blocked student gets one message: %d, %v", count(), err)
	}
	var body string
	if err := base.Pool.QueryRow(t.Context(), "SELECT body FROM notifications LIMIT 1").Scan(&body); err != nil || !strings.Contains(body, "&lt;Заміна&gt; · заміна") {
		t.Errorf("unexpected message: %q, %v", body, err)
	}
	if err := s.Announce(t.Context(), boss, monday); !apperr.Is(err, apperr.Conflict) || count() != 2 {
		t.Errorf("the same change was announced twice: %v", err)
	}
	// Скасування вже оголошеної заміни теж треба оголосити, а потім і її повернення.
	s.now = func() time.Time { return time.Date(2026, 12, 24, 13, 0, 0, 0, time.UTC) }
	save()
	if err := s.Announce(t.Context(), boss, monday); err != nil || count() != 4 {
		t.Errorf("the cancelled change was not announced: %d, %v", count(), err)
	}
	s.now = func() time.Time { return time.Date(2026, 12, 24, 14, 0, 0, 0, time.UTC) }
	save(Replacement{Pair: 1, Subject: "<Заміна>"})
	if err := s.Announce(t.Context(), boss, monday); err != nil || count() != 6 {
		t.Errorf("the returned change was not announced: %d, %v", count(), err)
	}
}

func TestOnlyCoordinatorsEdit(t *testing.T) {
	s, _ := newEditor(t)
	student := students.Student{TelegramID: 7}
	_, timetable := s.Timetable(t.Context(), student)
	_, days := s.ChangedDays(t.Context(), student)
	_, changes := s.Changes(t.Context(), student, monday)
	_, list := s.Saturdays(t.Context(), student)
	for name, err := range map[string]error{
		"timetable": timetable, "days": days, "changes": changes, "saturdays": list,
		"slot":     s.SaveSlot(t.Context(), student, Slot{Day: "monday", Weeks: []string{numerator}, Pair: 1}),
		"save":     s.SaveChanges(t.Context(), student, monday, "", nil),
		"saturday": s.SaveSaturday(t.Context(), student, Saturday{Date: "2027-01-02"}),
		"announce": s.Announce(t.Context(), student, monday),
	} {
		if !apperr.Is(err, apperr.Forbidden) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
