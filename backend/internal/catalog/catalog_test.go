package catalog

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/testdb"
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

func loaded(t *testing.T) (*Store, *Catalog) {
	t.Helper()
	base := testdb.New(t)
	testdb.SeedCatalog(t, base)
	store := NewStore(base)
	c, err := store.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return store, c
}

func TestKeyJoinsSpellings(t *testing.T) {
	_, c := loaded(t)
	want := "тестовиймодульальфа"
	for _, name := range []string{"Тестовий модуль Альфа", "ТМА", "тестовий  МОДУЛЬ-альфа", "Тестовий модуль Альфа (ТМА)"} {
		if got := c.Key(name); got != want {
			t.Errorf("Key(%q) = %q", name, got)
		}
	}
	if c.Key("Тестовий модуль Альфа (ТЕХ)") == want {
		t.Error("a different acronym must not be treated as the same subject")
	}
	if c.Key("Проектування") != c.Key("Проєктування") {
		t.Error("both spellings of «проєкт» are the same subject")
	}
}

func TestSelectLabsAndTime(t *testing.T) {
	_, c := loaded(t)
	got, err := c.SelectLabs(1, []int{3, 1})
	if err != nil || !slices.Equal(got, []int{1, 3}) {
		t.Fatalf("got %v, %v", got, err)
	}
	for name, numbers := range map[string][]int{"empty": nil, "repeated": {1, 1}, "unknown": {9}} {
		if _, err := c.SelectLabs(1, numbers); err == nil {
			t.Errorf("%s selection must be rejected", name)
		}
	}
	if _, err := c.SelectLabs(3, []int{1}); err == nil {
		t.Error("a subject without labs must reject a selection")
	}
	for minutes, allowed := range map[int]bool{4: false, 5: true, 80: true, 81: false} {
		if got := c.CheckMinutes(1, []int{1, 3}, minutes) == nil; got != allowed {
			t.Errorf("%d minutes: allowed = %v", minutes, got)
		}
	}
}

func TestGradeSubjects(t *testing.T) {
	_, c := loaded(t)
	alpha := c.GradeSubject("ТМА")
	if len(alpha.Works) != 3 || alpha.Works[1].Attestation != 1 || alpha.Works[2].Attestation != 2 {
		t.Errorf("unexpected split between attestations: %+v", alpha.Works)
	}
	beta := c.GradeSubject("Тестовий модуль Бета")
	if len(beta.Works) != 4 || beta.Works[2] != (Work{Number: 51, Title: "Тест 1", Parts: 1, Attestation: 1}) || !beta.Works[0].OptionalLast {
		t.Errorf("unexpected tests or optional part: %+v", beta.Works)
	}
	if work := c.GradeSubject("Курсова робота з ТЕХ"); work.CourseworkFor != alpha.Key || work.Works[0].Attestation != 0 {
		t.Errorf("coursework must be linked to its subject: %+v", work)
	}
	if found := c.Find("фв"); len(found) != 1 || found[0].Works[0].Title != "Норматив 1" {
		t.Errorf("shortcut search: %+v", found)
	}
	if found := c.Find("тестовий"); len(found) != 4 {
		t.Errorf("prefix search found %d subjects", len(found))
	}
}

func TestCompareUkrainian(t *testing.T) {
	names := []string{"Яременко Ігор", "Їжак Олег", "Іваненко Марія", "Гнатюк Ян", "Ґудзь Петро", "Єва Анна", "Д'яченко Іван", "Дячук Ніна"}
	slices.SortFunc(names, CompareUkrainian)
	want := []string{"Гнатюк Ян", "Ґудзь Петро", "Д'яченко Іван", "Дячук Ніна", "Єва Анна", "Іваненко Марія", "Їжак Олег", "Яременко Ігор"}
	if !slices.Equal(names, want) {
		t.Errorf("got %v", names)
	}
}

func TestCourseworkFirstOnlyInsideWindow(t *testing.T) {
	c := &Catalog{priority: &priority{from: "2026-12-01", to: "2026-12-07", skip: []int32{9}, students: map[int32][]string{4: {"Д’яченко  Іван"}}}}
	day := func(d int) time.Time { return time.Date(2026, 12, d, 12, 0, 0, 0, time.UTC) }
	cases := []struct {
		name             string
		subject, teacher int32
		student          string
		day              int
		want             bool
	}{
		{"first day", 1, 4, "Д'яченко Іван", 1, true},
		{"last day", 1, 4, "Д'яченко Іван", 7, true},
		{"after the window", 1, 4, "Д'яченко Іван", 8, false},
		{"another teacher", 1, 5, "Д'яченко Іван", 3, false},
		{"another student", 1, 4, "Коваль Ольга", 3, false},
		{"excluded subject", 9, 4, "Д'яченко Іван", 3, false},
	}
	for _, tc := range cases {
		if got := c.CourseworkFirst(tc.subject, tc.teacher, tc.student, day(tc.day)); got != tc.want {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
}

func TestSaveLabValidatesAndInvalidates(t *testing.T) {
	store, _ := loaded(t)
	ctx := t.Context()
	save := func(subject int32, lab Lab) error {
		return edit(t, store, func(e *Editor) error { return e.SaveLab(ctx, subject, lab) })
	}
	if err := save(3, Lab{Number: 1, Title: "Нова", MaxMinutes: 30}); err != nil {
		t.Fatal(err)
	}
	updated, err := store.Get(ctx)
	if err != nil || len(updated.Labs(3)) != 1 {
		t.Fatalf("the new lab is not visible: %v, %v", updated.Labs(3), err)
	}
	for name, lab := range map[string]Lab{
		"number": {Number: 0, MaxMinutes: 30}, "too short": {Number: 1, MaxMinutes: 1},
		"minimum above maximum": {Number: 1, MinMinutes: 40, MaxMinutes: 30},
	} {
		if save(3, lab) == nil {
			t.Errorf("%s must be rejected", name)
		}
	}
	if save(404, Lab{Number: 1, MaxMinutes: 30}) == nil {
		t.Error("an unknown subject must be rejected")
	}
}

func edit(t *testing.T, store *Store, act func(e *Editor) error) error {
	t.Helper()
	defer store.Invalidate()
	return store.base.Tx(t.Context(), func(q *db.Queries) error {
		editor, err := Edit(t.Context(), q)
		if err != nil {
			return err
		}
		return act(editor)
	})
}

func TestSubjectChanges(t *testing.T) {
	store, before := loaded(t)
	ctx := t.Context()
	must := func(act func(e *Editor) error) *Catalog {
		t.Helper()
		if err := edit(t, store, act); err != nil {
			t.Fatal(err)
		}
		c, err := store.Get(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	first := before.Subjects[0]
	c := must(func(e *Editor) error { return e.AddSubject(ctx, " Новий предмет ", first.Teachers[0].Name) })
	added := c.Subjects[len(c.Subjects)-1]
	if added.Name != "Новий предмет" || added.Teachers[0].ID != first.Teachers[0].ID {
		t.Fatalf("unexpected subject: %+v", added)
	}
	c = must(func(e *Editor) error { return e.AddTeacher(ctx, added.ID, "Вигаданий А.Б.") })
	if added, _ = c.Subject(added.ID); len(added.Teachers) != 2 {
		t.Fatalf("unexpected teachers: %+v", added.Teachers)
	}

	key := before.Key(first.Name)
	c = must(func(e *Editor) error { return e.RenameSubject(ctx, first.ID, "Інша назва") })
	if c.Key("Інша назва") != key || c.Key(first.Name) != key {
		t.Error("grades and the timetable lost the renamed subject")
	}
	if len(c.GradeSubject("Інша назва").Works) != len(before.GradeSubject(first.Name).Works) {
		t.Error("the journal layout was lost")
	}
	c = must(func(e *Editor) error { return e.RenameSubject(ctx, first.ID, first.Name) })
	if c.Key(first.Name) != key {
		t.Error("the old name does not work any more")
	}

	for name, act := range map[string]func(e *Editor) error{
		"same name": func(e *Editor) error {
			return e.AddSubject(ctx, "новий ПРЕДМЕТ", "Вигаданий А.Б.")
		},
		"taken name":          func(e *Editor) error { return e.RenameSubject(ctx, added.ID, first.Name) },
		"short name":          func(e *Editor) error { return e.AddSubject(ctx, "А", "Вигаданий А.Б.") },
		"no teacher":          func(e *Editor) error { return e.AddSubject(ctx, "Ще один", " ") },
		"same teacher":        func(e *Editor) error { return e.AddTeacher(ctx, added.ID, "вигаданий а.б.") },
		"unknown subject":     func(e *Editor) error { return e.AddTeacher(ctx, 404, "Вигаданий А.Б.") },
		"delete not archived": func(e *Editor) error { return e.DeleteSubject(ctx, added.ID) },
	} {
		if edit(t, store, act) == nil {
			t.Errorf("%s must be rejected", name)
		}
	}
	must(func(e *Editor) error { return e.RemoveTeacher(ctx, added.ID, added.Teachers[0].ID) })
	if edit(t, store, func(e *Editor) error { return e.RemoveTeacher(ctx, added.ID, added.Teachers[1].ID) }) == nil {
		t.Error("the last teacher was removed")
	}
	c = must(func(e *Editor) error { return e.SetArchived(ctx, added.ID, true) })
	if len(c.Active()) != len(c.Subjects)-1 {
		t.Error("an archived subject is still active")
	}
	c = must(func(e *Editor) error { return e.DeleteSubject(ctx, added.ID) })
	if _, ok := c.Subject(added.ID); ok {
		t.Error("the subject was not deleted")
	}
}
