package students

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/testdb"
)

const owner = 100

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

func service(t *testing.T) (*Service, *database.DB) {
	t.Helper()
	base := testdb.New(t)
	s := NewService(base, owner, time.UTC)
	if err := s.EnsureOwner(t.Context(), []int64{owner}); err != nil {
		t.Fatal(err)
	}
	return s, base
}

func register(t *testing.T, s *Service, id int64, name string) Student {
	t.Helper()
	student, err := s.Register(t.Context(), id, name)
	if err != nil {
		t.Fatalf("register %s: %v", name, err)
	}
	return student
}

func TestCleanName(t *testing.T) {
	cases := map[string]string{
		"петренко іван":          "Петренко Іван",
		"  Д'яченко   Анна ":     "Д'яченко Анна",
		"Нечуй-Левицький Іван":   "Нечуй-Левицький Іван",
		"Петренко":               "",
		"Петренко Іван Ігорович": "",
		"Петренко 1ван":          "",
		"Петренко <b>":           "",
		"П Іван":                 "",
	}
	for input, want := range cases {
		got, err := CleanName(input)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("CleanName(%q) = %q, %v", input, got, err)
		}
	}
}

func TestViewerRequiresRegistration(t *testing.T) {
	s, _ := service(t)
	_, err := s.Viewer(t.Context(), 7)
	var expected *apperr.Error
	if !apperr.Is(err, apperr.Forbidden) {
		t.Fatalf("got %v", err)
	}
	expected = err.(*apperr.Error)
	if expected.Code != CodeRegistration {
		t.Errorf("code = %q", expected.Code)
	}
}

func TestRegisterLinksPlaceholderAndRejectsDuplicates(t *testing.T) {
	s, base := service(t)
	ctx := t.Context()
	first, err := base.InsertPlaceholder(ctx, "Коваль Ольга")
	if err != nil {
		t.Fatal(err)
	}
	second, err := base.InsertPlaceholder(ctx, "Мельник Павло")
	if err != nil || first.TelegramID != -1 || second.TelegramID != -2 {
		t.Fatalf("placeholders: %d, %d, %v", first.TelegramID, second.TelegramID, err)
	}
	if student := register(t, s, 7, "коваль ольга"); student.ID != first.ID {
		t.Error("registration must keep the record created by the coordinator")
	}
	if _, err := s.Register(ctx, 8, "Коваль Ольга"); !apperr.Is(err, apperr.Conflict) {
		t.Errorf("a taken name must be rejected, got %v", err)
	}
	if _, err := s.Register(ctx, 7, "Інша Назва"); !apperr.Is(err, apperr.Conflict) {
		t.Errorf("a second registration must be rejected, got %v", err)
	}
}

func TestConcurrentRegistrationCreatesOneStudent(t *testing.T) {
	s, base := service(t)
	var group sync.WaitGroup
	for id := range int64(8) {
		group.Go(func() { _, _ = s.Register(t.Context(), id+1, "Коваль Ольга") })
	}
	group.Wait()
	if users, err := base.ListUsers(t.Context()); err != nil || len(users) != 1 {
		t.Fatalf("got %d students, %v", len(users), err)
	}
}

func TestDeletedStudentReturnsWithHistory(t *testing.T) {
	s, base := service(t)
	student := register(t, s, 7, "Коваль Ольга")
	if err := base.DeleteUser(t.Context(), student.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Viewer(t.Context(), 7); err == nil {
		t.Fatal("a deleted student must register again")
	}
	if again := register(t, s, 7, "Коваль Олена"); again.ID != student.ID || again.Name != "Коваль Олена" {
		t.Errorf("the old record must be restored: %+v", again)
	}
}

func TestRestrictions(t *testing.T) {
	s, base := service(t)
	ctx := t.Context()
	student := register(t, s, 7, "Коваль Ольга")
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	block := func(until *string) {
		t.Helper()
		if err := base.BlockUser(ctx, db.BlockUserParams{ID: student.ID, BannedUntil: until}); err != nil {
			t.Fatal(err)
		}
	}
	future, past := "2026-12-25T12:00:00.123456+00:00", "2026-12-24T11:59:59+00:00"

	block(nil)
	if _, err := s.Viewer(ctx, 7); !apperr.Is(err, apperr.Forbidden) {
		t.Errorf("a blocked student has access: %v", err)
	}
	block(&future)
	if _, err := s.Viewer(ctx, 7); err == nil || !strings.Contains(err.Error(), "25.12.2026 12:00") {
		t.Errorf("the message must contain the end of the ban: %v", err)
	}
	block(&past)
	if _, err := s.Viewer(ctx, 7); err != nil {
		t.Errorf("an expired ban must be lifted: %v", err)
	}
	if user, _ := base.GetUser(ctx, 7); user.IsBlocked {
		t.Error("the expired ban is still stored")
	}
}

func TestOwnerCannotLoseAccess(t *testing.T) {
	s, base := service(t)
	ctx := t.Context()
	boss := register(t, s, owner, "Власник Бота")
	if err := base.BlockUser(ctx, db.BlockUserParams{ID: boss.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := base.DeleteAdmin(ctx, owner); err != nil {
		t.Fatal(err)
	}
	viewer, err := s.Viewer(ctx, owner)
	if err != nil || !viewer.Owner || !viewer.Admin {
		t.Fatalf("the owner lost access: %+v, %v", viewer, err)
	}
	if err := s.SetCoordinator(ctx, viewer, boss.ID, false, ""); !apperr.Is(err, apperr.Forbidden) {
		t.Errorf("the owner's rights were removed: %v", err)
	}
	if err := s.EnsureOwner(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if user, _ := base.GetUser(ctx, owner); user.IsBlocked {
		t.Error("startup must lift the mistaken block")
	}
}

func TestOnlyOwnerManagesCoordinators(t *testing.T) {
	s, _ := service(t)
	ctx := t.Context()
	boss, student, other := register(t, s, owner, "Власник Бота"), register(t, s, 7, "Коваль Ольга"), register(t, s, 8, "Мельник Павло")
	if err := s.SetCoordinator(ctx, student, student.ID, true, ""); !apperr.Is(err, apperr.Forbidden) {
		t.Fatalf("a student promoted themselves: %v", err)
	}
	if err := s.SetCoordinator(ctx, boss, student.ID, true, "headman"); err != nil {
		t.Fatal(err)
	}
	headman, err := s.Viewer(ctx, 7)
	if err != nil || !headman.Admin || headman.Owner || headman.Title != "Староста" {
		t.Fatalf("unexpected rights: %+v, %v", headman, err)
	}
	if err := s.SetCoordinator(ctx, headman, other.ID, true, ""); !apperr.Is(err, apperr.Forbidden) {
		t.Errorf("a coordinator promoted another student: %v", err)
	}
	if err := s.SetCoordinator(ctx, boss, student.ID, false, ""); err != nil {
		t.Fatal(err)
	}
	if viewer, _ := s.Viewer(ctx, 7); viewer.Admin {
		t.Error("rights were not removed")
	}
}

func TestMaintenanceStopsStudentsOnly(t *testing.T) {
	s, base := service(t)
	ctx := t.Context()
	register(t, s, owner, "Власник Бота")
	register(t, s, 7, "Коваль Ольга")
	if err := base.SetState(ctx, db.SetStateParams{Key: "maintenance_mode", Value: "1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Viewer(ctx, 7); !apperr.Is(err, apperr.Unavailable) {
		t.Errorf("student: %v", err)
	}
	if _, err := s.Viewer(ctx, owner); err != nil {
		t.Errorf("owner: %v", err)
	}
	if _, err := s.Register(ctx, 9, "Нова Студентка"); !apperr.Is(err, apperr.Unavailable) {
		t.Errorf("registration: %v", err)
	}
}

func TestProfileChanges(t *testing.T) {
	s, _ := service(t)
	ctx := t.Context()
	student := register(t, s, 7, "Коваль Ольга")
	register(t, s, 8, "Мельник Павло")
	if err := s.SetSubgroup(ctx, student, 3); err == nil {
		t.Error("subgroup 3 does not exist")
	}
	if err := s.SetSubgroup(ctx, student, 2); err != nil {
		t.Fatal(err)
	}
	off, on := false, true
	if _, err := s.ChangeSettings(ctx, student, SettingsChange{Schedule: &off, Labs: &on}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Rename(ctx, student, "Мельник Павло"); !apperr.Is(err, apperr.Conflict) {
		t.Errorf("a taken name was accepted: %v", err)
	}
	if _, err := s.Rename(ctx, student, "Коваль Олена"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Viewer(ctx, 7)
	if err != nil || got.Subgroup != 2 || got.Name != "Коваль Олена" || got.Settings != (Settings{Swaps: true, Labs: true}) {
		t.Errorf("unexpected profile: %+v, %v", got, err)
	}
	members, err := s.Group(ctx, got)
	if err != nil || len(members) != 2 || !members[0].Me || members[1].Name != "Мельник Павло" {
		t.Errorf("unexpected group: %+v, %v", members, err)
	}
}
