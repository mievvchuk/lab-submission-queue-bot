package grades

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/testdb"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

const alpha = "тестовиймодульальфа"

func setup(t *testing.T) (*Service, students.Student, students.Student) {
	t.Helper()
	base := testdb.New(t)
	testdb.SeedCatalog(t, base)
	s := NewService(base, catalog.NewStore(base), time.UTC)
	s.now = func() time.Time { return time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC) }
	var result [2]students.Student
	for i := range result {
		user, err := base.InsertUser(t.Context(), db.InsertUserParams{TelegramID: int64(i + 1), FullName: "Студент " + string(rune('А'+i))})
		if err != nil {
			t.Fatal(err)
		}
		result[i] = students.Student{ID: user.ID, TelegramID: user.TelegramID, Name: user.FullName}
	}
	return s, result[0], result[1]
}

func grade(value int) *int { return &value }

func subject(t *testing.T, s *Service, student students.Student, key string) Subject {
	t.Helper()
	journal, err := s.Journal(t.Context(), student, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range journal.Subjects {
		if item.Key == key {
			return item
		}
	}
	t.Fatalf("subject %s is missing", key)
	return Subject{}
}

func TestGradeLifecycle(t *testing.T) {
	s, student, other := setup(t)
	ctx := t.Context()
	change := Change{Subject: alpha, Kind: KindWork, Number: 1, Part: 1, Grade: grade(4), Note: " усно "}
	if err := s.Save(ctx, student, change); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(ctx, student, change); !apperr.Is(err, apperr.Conflict) {
		t.Fatalf("an outdated screen overwrote the grade: %v", err)
	}
	cell := subject(t, s, student, alpha).Works[0].Cells[0]
	if *cell.Grade != 4 || cell.Note != "усно" {
		t.Fatalf("unexpected cell: %+v", cell)
	}
	change.Grade, change.Revision = grade(5), cell.Revision
	if err := s.Save(ctx, student, change); err != nil {
		t.Fatal(err)
	}
	change.Grade, change.Revision = nil, subject(t, s, student, alpha).Works[0].Cells[0].Revision
	if err := s.Save(ctx, student, change); err != nil {
		t.Fatal(err)
	}
	if got := subject(t, s, student, alpha); got.Works[0].Cells[0].Grade != nil || got.Attestations[0].Average != nil {
		t.Errorf("a removed grade must not become zero: %+v", got)
	}
	change.Grade, change.Revision = grade(3), nil
	if err := s.Save(ctx, student, change); err != nil {
		t.Fatalf("a removed grade can be entered again: %v", err)
	}
	if got := subject(t, s, other, alpha); got.Works[0].Cells[0].Grade != nil {
		t.Error("another student sees a private grade")
	}
	var events int
	if err := s.base.Pool.QueryRow(ctx, "SELECT count(*) FROM journal_cell_events").Scan(&events); err != nil || events != 4 {
		t.Errorf("expected 4 history events, got %d, %v", events, err)
	}
}

func TestSaveValidation(t *testing.T) {
	s, student, _ := setup(t)
	valid := Change{Subject: alpha, Kind: KindWork, Number: 1, Part: 1, Grade: grade(4)}
	cases := map[string]func(*Change){
		"unknown subject": func(c *Change) { c.Subject = "x" },
		"unknown work":    func(c *Change) { c.Number = 9 },
		"unknown part":    func(c *Change) { c.Part = 2 },
		"above maximum":   func(c *Change) { c.Grade = grade(6) },
		"negative":        func(c *Change) { c.Grade = grade(-1) },
		"unknown kind":    func(c *Change) { c.Kind = "bonus" },
		"no control yet":  func(c *Change) { c.Kind = KindExam },
		"future semester": func(c *Change) { c.Period = "2026-2027:2" },
		"broken semester": func(c *Change) { c.Period = "2026-2029:1" },
	}
	for name, spoil := range cases {
		change := valid
		spoil(&change)
		if err := s.Save(t.Context(), student, change); !apperr.Is(err, apperr.Invalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestControlTypeIsSetByOwnerOnly(t *testing.T) {
	s, student, _ := setup(t)
	ctx := t.Context()
	if err := s.SetControl(ctx, student, "", alpha, KindCredit); !apperr.Is(err, apperr.Forbidden) {
		t.Fatalf("a student changed the control type: %v", err)
	}
	student.Owner = true
	if err := s.SetControl(ctx, student, "", alpha, KindCredit); err != nil {
		t.Fatal(err)
	}
	credit := Change{Subject: alpha, Kind: KindCredit, Number: 1, Part: 1, Grade: grade(2)}
	if err := s.Save(ctx, student, credit); !apperr.Is(err, apperr.Invalid) {
		t.Errorf("a credit has only two values: %v", err)
	}
	credit.Grade = grade(1)
	if err := s.Save(ctx, student, credit); err != nil {
		t.Fatal(err)
	}
	results := subject(t, s, student, alpha).Results
	if last := results[len(results)-1]; last.Kind != KindCredit || *last.Grade != 1 {
		t.Errorf("unexpected results: %+v", results)
	}
}

func TestHistoryKeepsOldSemesters(t *testing.T) {
	s, student, _ := setup(t)
	ctx := t.Context()
	if err := s.Save(ctx, student, Change{Period: "2025-2026:2", Subject: alpha, Kind: KindWork, Number: 1, Part: 1, Grade: grade(5)}); err != nil {
		t.Fatal(err)
	}
	journal, err := s.Journal(ctx, student, "")
	if err != nil || len(journal.Periods) != 2 || !journal.Period.Current {
		t.Fatalf("unexpected periods: %+v, %v", journal.Periods, err)
	}
	if got := subject(t, s, student, alpha); got.Attestations[0].Filled != 0 {
		t.Error("semesters are mixed")
	}
}

func TestConcurrentSaveCreatesOneGrade(t *testing.T) {
	s, student, _ := setup(t)
	var group sync.WaitGroup
	var saved atomic.Int32
	for value := range 6 {
		group.Go(func() {
			if s.Save(context.Background(), student, Change{Subject: alpha, Kind: KindWork, Number: 1, Part: 1, Grade: grade(value)}) == nil {
				saved.Add(1)
			}
		})
	}
	group.Wait()
	if saved.Load() != 1 {
		t.Errorf("%d requests won, expected one", saved.Load())
	}
}

func TestProgress(t *testing.T) {
	s, student, _ := setup(t)
	ctx := t.Context()
	beta := "тестовиймодульбета"
	for part := 1; part <= 2; part++ { // Третя оцінка необов'язкова.
		if err := s.Save(ctx, student, Change{Subject: beta, Kind: KindWork, Number: 1, Part: part, Grade: grade(4)}); err != nil {
			t.Fatal(err)
		}
	}
	progress, err := s.Progress(ctx, student)
	if err != nil || progress.Done != 1 || progress.Total != 5 || progress.Subjects[0].Total != 3 {
		t.Errorf("unexpected progress: %+v, %v", progress, err)
	}
}
