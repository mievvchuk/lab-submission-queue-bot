package queue

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/testdb"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

// world — група з вигаданих студентів і одна відкрита черга з лабораторними.
type world struct {
	*Service
	t     *testing.T
	base  *database.DB
	admin students.Student
	users []students.Student
	queue int32
	now   time.Time
}

func newWorld(t *testing.T, count int) *world {
	t.Helper()
	base := testdb.New(t)
	testdb.SeedCatalog(t, base)
	w := &world{t: t, base: base, now: time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)}
	w.Service = NewService(base, catalog.NewStore(base), time.UTC, nil)
	w.Service.now = func() time.Time { return w.now }
	for i := range count + 1 {
		user, err := base.InsertUser(t.Context(), db.InsertUserParams{TelegramID: int64(100 + i), FullName: fmt.Sprintf("Студент №%02d", i)})
		if err != nil {
			t.Fatal(err)
		}
		student := students.Student{ID: user.ID, TelegramID: user.TelegramID, Name: user.FullName, Subgroup: 1}
		if i == 0 {
			student.Admin = true
			w.admin = student
		} else {
			w.users = append(w.users, student)
		}
	}
	id, err := w.Create(t.Context(), w.admin, 1, 1, catalog.Lesson)
	if err != nil {
		t.Fatal(err)
	}
	w.queue = id
	return w
}

func (w *world) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) refused(err error, kind apperr.Kind) {
	w.t.Helper()
	if !apperr.Is(err, kind) {
		w.t.Fatalf("expected a refusal of kind %d, got %v", kind, err)
	}
}

var oneLab = Plan{Labs: []int{1}, Minutes: 20}

func (w *world) joinAll() {
	w.t.Helper()
	for _, student := range w.users {
		w.must(w.Join(w.t.Context(), student, w.queue, oneLab))
	}
}

func (w *world) view(student students.Student) Queue {
	w.t.Helper()
	view, err := w.Get(w.t.Context(), student, w.queue)
	w.must(err)
	return view
}

func (w *world) ref(student students.Student) Ref {
	w.t.Helper()
	mine := w.view(student).Mine
	if mine == nil {
		w.t.Fatalf("%s is not in the queue", student.Name)
	}
	return Ref{mine.ID, mine.Revision}
}

// order — номери студентів за місцями; "-" позначає вільне місце.
func (w *world) order() string {
	var names []string
	for i, entry := range w.view(w.admin).Entries {
		if entry.Position != i+1 {
			w.t.Fatalf("positions are not consecutive: %+v", entry)
		}
		name := "-"
		if entry.Name != "" {
			name = strings.TrimLeft(strings.TrimPrefix(entry.Name, "Студент №"), "0")
		}
		names = append(names, name)
	}
	return strings.Join(names, " ")
}

func (w *world) expectOrder(want string) {
	w.t.Helper()
	if got := w.order(); got != want {
		w.t.Fatalf("order = %q, want %q", got, want)
	}
}

func TestFullScenario(t *testing.T) {
	w := newWorld(t, 3)
	ctx := t.Context()
	w.joinAll()
	w.expectOrder("1 2 3")
	view := w.view(w.users[1])
	if view.Count != 3 || view.Ahead != 1 || view.Mine.Position != 2 || view.Mine.Status != Waiting {
		t.Fatalf("unexpected view: %+v", view)
	}
	w.must(w.Leave(ctx, w.users[1], w.queue, w.ref(w.users[1])))
	w.expectOrder("1 - 3")
	if view := w.view(w.users[2]); view.Ahead != 1 || view.Mine.Position != 3 {
		t.Errorf("a vacant place is not a person: %+v", view)
	}
	w.must(w.Join(ctx, w.users[1], w.queue, Plan{Labs: []int{1, 2}, Minutes: 80, Position: 2}))
	w.expectOrder("1 2 3")
	past, more, err := w.History(ctx, w.users[1], 1)
	if err != nil || more || len(past) != 1 || past[0].Status != Cancelled {
		t.Errorf("history: %+v, %v, %v", past, more, err)
	}
}

func TestCreateRules(t *testing.T) {
	w := newWorld(t, 1)
	ctx := t.Context()
	_, err := w.Create(ctx, w.users[0], 1, 1, catalog.Lesson)
	w.refused(err, apperr.Conflict)
	_, err = w.Create(ctx, w.users[0], 1, 2, catalog.Lesson)
	w.refused(err, apperr.NotFound)
	_, err = w.Create(ctx, w.users[0], 1, 1, "party")
	w.refused(err, apperr.Invalid)
	_, err = w.Create(ctx, w.users[0], 2, 3, catalog.Lesson)
	w.refused(err, apperr.Forbidden) // Черга іншої підгрупи.
	id, err := w.Create(ctx, w.users[0], 7, 1, catalog.Lesson)
	w.must(err)
	view, err := w.Get(ctx, w.users[0], id)
	w.must(err)
	if view.Type != catalog.Consultation {
		t.Error("a coursework queue must be a consultation")
	}
}

func TestJoinValidation(t *testing.T) {
	w := newWorld(t, 2)
	ctx, student := t.Context(), w.users[0]
	for name, plan := range map[string]Plan{
		"no labs":       {Minutes: 20},
		"unknown lab":   {Labs: []int{9}, Minutes: 20},
		"repeated lab":  {Labs: []int{1, 1}, Minutes: 20},
		"too short":     {Labs: []int{1}, Minutes: 4},
		"too long":      {Labs: []int{1}, Minutes: 41},
		"bad position":  {Labs: []int{1}, Minutes: 20, Position: 101},
		"negative seat": {Labs: []int{1}, Minutes: 20, Position: -1},
	} {
		if err := w.Join(ctx, student, w.queue, plan); !apperr.Is(err, apperr.Invalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	w.expectOrder("")
	w.refused(w.Join(ctx, student, 999, oneLab), apperr.NotFound)
	w.must(w.Join(ctx, student, w.queue, oneLab))
	w.refused(w.Join(ctx, student, w.queue, oneLab), apperr.Conflict)
	w.refused(w.Join(ctx, w.users[1], w.queue, Plan{Labs: []int{1}, Minutes: 20, Position: 1}), apperr.Conflict)
	w.must(w.ChangeSettings(ctx, w.admin, w.queue, "Аудиторія 101", 1))
	w.refused(w.Join(ctx, w.users[1], w.queue, oneLab), apperr.Conflict)
}

func TestConcurrentJoinKeepsOrderAndUniqueness(t *testing.T) {
	w := newWorld(t, 20)
	var group sync.WaitGroup
	var joined atomic.Int32
	// Кожен студент двічі натискає «Записатися» одночасно з усіма.
	for _, student := range w.users {
		for range 2 {
			group.Go(func() {
				err := w.Join(context.Background(), student, w.queue, oneLab)
				if err == nil {
					joined.Add(1)
				} else if !apperr.Is(err, apperr.Conflict) {
					t.Errorf("unexpected error: %v", err)
				}
			})
		}
	}
	group.Wait()
	seen := map[string]bool{}
	for i, entry := range w.view(w.admin).Entries {
		if entry.Position != i+1 || seen[entry.Name] {
			t.Fatalf("broken queue: %+v", entry)
		}
		seen[entry.Name] = true
	}
	if joined.Load() != 20 || len(seen) != 20 {
		t.Fatalf("joined %d times, %d students in the queue", joined.Load(), len(seen))
	}
}

func TestConcurrentCapacity(t *testing.T) {
	w := newWorld(t, 12)
	w.must(w.ChangeSettings(t.Context(), w.admin, w.queue, "", 5))
	var group sync.WaitGroup
	for _, student := range w.users {
		group.Go(func() { _ = w.Join(context.Background(), student, w.queue, oneLab) })
	}
	group.Wait()
	if count := w.view(w.admin).Count; count != 5 {
		t.Fatalf("the limit is 5, but %d students joined", count)
	}
}

func TestPartialCompletion(t *testing.T) {
	w := newWorld(t, 2)
	ctx, student := t.Context(), w.users[0]
	w.must(w.Join(ctx, student, w.queue, Plan{Labs: []int{1, 2}, Minutes: 80}))
	w.must(w.Join(ctx, w.users[1], w.queue, oneLab))
	w.refused(w.Complete(ctx, student, w.queue, w.ref(student), []int{3}), apperr.Invalid)
	old := w.ref(student)
	w.must(w.Complete(ctx, student, w.queue, old, []int{1}))
	view := w.view(student)
	if !slices.Equal(view.Mine.Labs, []int{2}) || view.Mine.Minutes != 40 || !view.Labs[0].Done {
		t.Fatalf("unexpected remainder: %+v", view.Mine)
	}
	w.refused(w.Complete(ctx, student, w.queue, old, []int{2}), apperr.Conflict) // Застарілий екран.
	w.must(w.Complete(ctx, student, w.queue, w.ref(student), []int{2}))
	w.expectOrder("2")
	done, err := w.PassedLabs(ctx, student.ID, w.now.AddDate(0, -1, 0))
	if err != nil || !slices.Equal(done[1], []int{1, 2}) {
		t.Errorf("passed labs: %v, %v", done, err)
	}
	w.must(w.FinishAttempt(ctx, w.users[1], w.queue, w.ref(w.users[1])))
}

func TestStudentCannotTouchOthers(t *testing.T) {
	w := newWorld(t, 2)
	ctx := t.Context()
	w.joinAll()
	first, second := w.users[0], w.users[1]
	w.refused(w.Leave(ctx, second, w.queue, w.ref(first)), apperr.Conflict)
	w.refused(w.Command(ctx, second, w.queue, w.ref(first), CommandRemove, 0), apperr.Forbidden)
	w.refused(w.Next(ctx, second, w.queue), apperr.Forbidden)
	w.refused(w.SetState(ctx, second, w.queue, Close), apperr.Forbidden)
	w.refused(w.ChangeSettings(ctx, second, w.queue, "x", 1), apperr.Forbidden)
	w.refused(w.AddStudent(ctx, second, w.queue, w.admin.ID, 0), apperr.Forbidden)
	_, err := w.Restart(ctx, second, w.queue)
	w.refused(err, apperr.Forbidden)
	w.expectOrder("1 2")
}

func TestCoordinatorCommands(t *testing.T) {
	w := newWorld(t, 4)
	ctx := t.Context()
	w.joinAll()
	command := func(student students.Student, name string, position int) {
		t.Helper()
		w.must(w.Command(ctx, w.admin, w.queue, w.ref(student), name, position))
	}
	command(w.users[3], CommandMove, 1)
	w.expectOrder("4 1 2 3")
	command(w.users[0], CommandEnd, 0)
	w.expectOrder("4 2 3 1")
	command(w.users[2], CommandMove, 6)
	w.expectOrder("4 2 1 - - 3")
	command(w.users[1], CommandRemove, 0)
	w.expectOrder("4 - 1 - - 3")
	command(w.users[3], CommandComplete, 0)
	w.expectOrder("- 1 - - 3")
	w.must(w.AddStudent(ctx, w.admin, w.queue, w.users[1].ID, 1))
	w.expectOrder("2 1 - - 3")
	id, err := w.Restart(ctx, w.admin, w.queue)
	w.must(err)
	w.refused(w.Join(ctx, w.users[3], w.queue, oneLab), apperr.NotFound)
	w.queue = id
	w.expectOrder("2 1 3")
}

func TestStateChanges(t *testing.T) {
	w := newWorld(t, 2)
	ctx := t.Context()
	w.must(w.Join(ctx, w.users[0], w.queue, oneLab))
	w.must(w.SetState(ctx, w.admin, w.queue, Pause))
	w.must(w.SetState(ctx, w.admin, w.queue, Pause)) // Повторне натискання нічого не ламає.
	w.refused(w.Join(ctx, w.users[1], w.queue, oneLab), apperr.Conflict)
	w.refused(w.Next(ctx, w.admin, w.queue), apperr.Conflict)
	w.must(w.SetState(ctx, w.admin, w.queue, Resume))
	w.must(w.SetState(ctx, w.admin, w.queue, Close))
	w.refused(w.Join(ctx, w.users[1], w.queue, oneLab), apperr.Conflict)
	w.must(w.Next(ctx, w.admin, w.queue)) // Закритий запис не зупиняє здачу.
	w.must(w.SetState(ctx, w.admin, w.queue, Archive))
	_, err := w.Get(ctx, w.users[0], w.queue)
	w.refused(err, apperr.NotFound)
}

// outbox збирає повідомлення замість Telegram.
type outbox struct {
	sent []notifications.Message
	err  error
}

func (o *outbox) Send(_ context.Context, message notifications.Message) error {
	if o.err == nil {
		o.sent = append(o.sent, message)
	}
	return o.err
}

func (w *world) deliver(o *outbox) {
	w.t.Helper()
	w.must(w.DeliverTurns(w.t.Context(), o))
}

func (w *world) respond(student students.Student, action string, minutes int) {
	w.t.Helper()
	_, err := w.Respond(w.t.Context(), student, w.view(student).Lesson.Token, action, minutes)
	w.must(err)
}

func (w *world) expectTurns(want ...Turn) {
	w.t.Helper()
	for i, turn := range want {
		if got := w.view(w.users[i]).Lesson.Turn; got != turn {
			w.t.Fatalf("student %d: turn %q, want %q", i+1, got, turn)
		}
	}
}

func TestLessonCallsByPriorityNotSpeed(t *testing.T) {
	w := newWorld(t, 3)
	ctx := t.Context()
	w.joinAll()
	w.must(w.StartLesson(ctx, w.admin, w.queue, 90))
	telegram := &outbox{}
	w.deliver(telegram)
	if len(telegram.sent) != 3 {
		t.Fatalf("everyone must be asked, sent %d", len(telegram.sent))
	}
	w.respond(w.users[2], TurnActionPresent, 0)
	w.expectTurns(TurnPending, TurnPending, TurnPresent)
	w.respond(w.users[1], TurnActionPresent, 0)
	w.respond(w.users[0], TurnActionPresent, 0)
	w.expectTurns(TurnCalled, TurnPresent, TurnPresent)
	w.respond(w.users[0], TurnActionReady, 0)
	w.expectTurns(TurnServing, TurnPresent, TurnPresent)
	if view := w.view(w.users[1]); view.Ahead != 1 || view.Lesson.Current != w.users[0].Name {
		t.Errorf("unexpected live view: %+v", view.Lesson)
	}
	w.must(w.Complete(ctx, w.users[0], w.queue, w.ref(w.users[0]), []int{1}))
	if got := w.view(w.users[1]).Mine.Status; got != Called {
		t.Errorf("the next student must be called automatically, got %s", got)
	}
}

func TestSilenceSkipsButKeepsPlace(t *testing.T) {
	w := newWorld(t, 2)
	ctx := t.Context()
	w.joinAll()
	w.must(w.StartLesson(ctx, w.admin, w.queue, 90))
	telegram := &outbox{}
	w.deliver(telegram)
	w.respond(w.users[1], TurnActionPresent, 0)
	w.now = w.now.Add(11 * time.Minute)
	w.must(w.Tick(ctx))
	w.expectTurns(TurnSkipped, TurnCalled)
	w.expectOrder("1 2")
	w.deliver(telegram)
	w.now = w.now.Add(11 * time.Minute)
	w.must(w.Tick(ctx))
	w.expectTurns(TurnSkipped, TurnSkipped)
	w.respond(w.users[0], TurnActionPresent, 0)
	w.expectTurns(TurnCalled)
}

func TestServingTimeout(t *testing.T) {
	w := newWorld(t, 1)
	ctx, student := t.Context(), w.users[0]
	w.joinAll()
	w.must(w.Next(ctx, w.admin, w.queue))
	telegram := &outbox{}
	w.deliver(telegram)
	w.respond(student, TurnActionReady, 0)
	w.now = w.now.Add(21 * time.Minute)
	w.must(w.Tick(ctx))
	w.deliver(telegram)
	if last := telegram.sent[len(telegram.sent)-1]; !strings.Contains(last.Body, "Запланований час минув") {
		t.Fatalf("expected a reminder, got %q", last.Body)
	}
	w.respond(student, TurnActionExtend, 10)
	w.now = w.now.Add(11 * time.Minute)
	w.must(w.Tick(ctx))
	w.deliver(telegram)
	stale := w.ref(student)
	w.now = w.now.Add(11 * time.Minute)
	w.refused(w.Complete(ctx, student, w.queue, stale, []int{1}), apperr.Conflict)
	w.must(w.Tick(ctx))
	w.expectTurns(TurnSkipped)
	w.expectOrder("1")
}

func TestNextRecallSkipReturn(t *testing.T) {
	w := newWorld(t, 2)
	ctx := t.Context()
	w.refused(w.Next(ctx, w.admin, w.queue), apperr.Conflict) // Порожня черга.
	w.joinAll()
	w.must(w.Next(ctx, w.admin, w.queue))
	w.expectTurns(TurnCalled, TurnPending)
	w.refused(w.Next(ctx, w.admin, w.queue), apperr.Conflict)
	w.refused(w.Command(ctx, w.admin, w.queue, w.ref(w.users[1]), CommandCall, 0), apperr.Conflict)
	w.must(w.Command(ctx, w.admin, w.queue, w.ref(w.users[0]), CommandCall, 0))
	w.must(w.Command(ctx, w.admin, w.queue, w.ref(w.users[0]), CommandSkip, 0))
	w.expectTurns(TurnSkipped, TurnPending)
	w.must(w.Next(ctx, w.admin, w.queue))
	w.expectTurns(TurnSkipped, TurnCalled)
	w.must(w.Command(ctx, w.admin, w.queue, w.ref(w.users[0]), CommandReturn, 0))
	w.expectTurns(TurnPresent, TurnCalled)
	w.must(w.StopLesson(ctx, w.admin, w.queue))
	if w.view(w.users[0]).Lesson != nil {
		t.Error("the lesson must stop")
	}
}

func TestConcurrentNextCallsOnlyOne(t *testing.T) {
	w := newWorld(t, 6)
	w.joinAll()
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() { _ = w.Next(context.Background(), w.admin, w.queue) })
	}
	group.Wait()
	called := 0
	for _, entry := range w.view(w.admin).Entries {
		if entry.Status == Called {
			called++
		}
	}
	if called != 1 {
		t.Fatalf("%d students were called at once", called)
	}
}

func TestPauseKeepsRemainingTime(t *testing.T) {
	w := newWorld(t, 1)
	ctx := t.Context()
	w.joinAll()
	w.must(w.Next(ctx, w.admin, w.queue))
	w.deliver(&outbox{})
	w.must(w.SetState(ctx, w.admin, w.queue, Pause))
	w.now = w.now.Add(30 * time.Minute)
	w.must(w.Tick(ctx))
	w.must(w.SetState(ctx, w.admin, w.queue, Resume))
	w.expectTurns(TurnCalled)
}

func TestTurnTokenBelongsToOneStudent(t *testing.T) {
	w := newWorld(t, 2)
	ctx := t.Context()
	w.joinAll()
	w.must(w.Next(ctx, w.admin, w.queue))
	token := w.view(w.users[0]).Lesson.Token
	_, err := w.Respond(ctx, w.users[1], token, TurnActionReady, 5)
	w.refused(err, apperr.Conflict)
	w.respond(w.users[0], TurnActionReady, 0)
	_, err = w.Respond(ctx, w.users[0], token, TurnActionReady, 5) // Стара кнопка.
	w.refused(err, apperr.Conflict)
}

func TestDeliveryFailures(t *testing.T) {
	w := newWorld(t, 1)
	ctx := t.Context()
	w.joinAll()
	w.must(w.Next(ctx, w.admin, w.queue))
	telegram := &outbox{err: notifications.Delay{After: 2 * time.Minute}}
	w.deliver(telegram)
	telegram.err = nil
	w.now = w.now.Add(time.Minute)
	w.deliver(telegram)
	if len(telegram.sent) != 0 {
		t.Fatal("retry_after was ignored")
	}
	w.now = w.now.Add(2 * time.Minute)
	telegram.err = notifications.ErrUnreachable
	w.deliver(telegram)
	w.must(w.Tick(ctx))
	w.expectTurns(TurnSkipped)
}

func TestSwap(t *testing.T) {
	w := newWorld(t, 3)
	ctx := t.Context()
	w.joinAll()
	first, third := w.users[0], w.users[2]
	offer := func() string {
		t.Helper()
		w.must(w.OfferSwap(ctx, third, w.queue, w.ref(third), w.ref(first)))
		swaps, err := w.Swaps(ctx, first)
		w.must(err)
		if len(swaps) != 1 || swaps[0].Outgoing || swaps[0].Mine != 1 || swaps[0].Theirs != 3 {
			t.Fatalf("unexpected offers: %+v", swaps)
		}
		return swaps[0].Token
	}
	token := offer()
	w.refused(w.OfferSwap(ctx, first, w.queue, w.ref(first), w.ref(third)), apperr.Conflict)
	_, err := w.AnswerSwap(ctx, third, token, true) // Відправник не може погодитися за іншого.
	w.refused(err, apperr.NotFound)
	_, err = w.AnswerSwap(ctx, first, token, true)
	w.must(err)
	w.expectOrder("3 2 1")
	_, err = w.AnswerSwap(ctx, first, token, true)
	w.refused(err, apperr.Conflict)

	w.must(w.OfferSwap(ctx, third, w.queue, w.ref(third), w.ref(first)))
	swaps, _ := w.Swaps(ctx, first)
	w.must(w.FinishAttempt(ctx, third, w.queue, w.ref(third)))
	_, err = w.AnswerSwap(ctx, first, swaps[0].Token, true)
	w.refused(err, apperr.Conflict)
	w.expectOrder("2 1 3")
	if row, err := w.base.GetSwap(ctx, swaps[0].Token); err != nil || row.Status != "cancelled" {
		t.Errorf("the outdated offer must stay closed: %+v, %v", row, err)
	}
}

func TestOneTapSuggestion(t *testing.T) {
	w := newWorld(t, 1)
	view := w.view(w.users[0])
	w.must(w.Join(t.Context(), w.users[0], w.queue, Plan{Labs: view.Suggested.Labs, Minutes: view.Suggested.Minutes}))
	queues, err := w.List(t.Context(), w.users[0])
	if err != nil || len(queues) != 1 || queues[0].Mine == nil {
		t.Errorf("unexpected list: %+v, %v", queues, err)
	}
}
