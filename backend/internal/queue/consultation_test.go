package queue

import (
	"testing"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
)

func TestPlannedConsultation(t *testing.T) {
	w := newWorld(t, 1)
	ctx := t.Context()
	soon := w.now.Add(time.Hour)
	w.refused(w.PlanLesson(ctx, w.admin, w.queue, soon, 60), apperr.Invalid) // Пара починається за розкладом.
	id, err := w.Create(ctx, w.admin, 1, 1, catalog.Consultation)
	w.must(err)
	w.queue = id
	w.joinAll()
	w.refused(w.PlanLesson(ctx, w.users[0], id, soon, 60), apperr.Forbidden)
	w.refused(w.PlanLesson(ctx, w.admin, id, w.now, 60), apperr.Invalid)
	w.refused(w.PlanLesson(ctx, w.admin, id, soon, 5), apperr.Invalid)
	w.must(w.PlanLesson(ctx, w.admin, id, soon, 60))
	if plan := w.view(w.users[0]).Planned; plan == nil || !plan.StartsAt.Equal(soon) || plan.Minutes != 60 {
		t.Fatalf("students do not see the plan: %+v", plan)
	}

	w.must(w.StartPlanned(ctx))
	if w.view(w.admin).Lesson != nil {
		t.Fatal("the consultation started too early")
	}
	w.now = soon.Add(10 * time.Minute)
	w.must(w.StartPlanned(ctx))
	view := w.view(w.admin)
	if view.Lesson == nil || view.Planned != nil || !view.Lesson.EndsAt.Equal(soon.Add(time.Hour)) {
		t.Fatalf("a late start must keep the announced end: %+v", view.Lesson)
	}
	w.refused(w.PlanLesson(ctx, w.admin, id, w.now.Add(time.Hour), 60), apperr.Conflict)
	w.must(w.StopLesson(ctx, w.admin, id))

	// Скасований або прострочений план нічого не починає.
	w.must(w.PlanLesson(ctx, w.admin, id, w.now.Add(time.Hour), 60))
	w.must(w.StopLesson(ctx, w.admin, id))
	if w.view(w.admin).Planned != nil {
		t.Error("the plan was not cancelled")
	}
	w.must(w.PlanLesson(ctx, w.admin, id, w.now.Add(time.Hour), 60))
	w.now = w.now.Add(3 * time.Hour)
	w.must(w.StartPlanned(ctx))
	if view := w.view(w.admin); view.Lesson != nil || view.Planned != nil {
		t.Error("an expired plan is still active")
	}
	w.must(w.PlanLesson(ctx, w.admin, id, w.now.Add(time.Hour), 60))
	w.must(w.SetState(ctx, w.admin, id, Archive))
	w.now = w.now.Add(time.Hour)
	w.must(w.StartPlanned(ctx))
	if states, err := w.base.ListStates(ctx, planPrefix); err != nil || len(states) != 0 {
		t.Errorf("the plan of an archived queue remains: %v %v", states, err)
	}
}

func TestAlarmStopsCalls(t *testing.T) {
	w := newWorld(t, 2)
	ctx := t.Context()
	alarm := false
	w.Paused = func() bool { return alarm }
	w.joinAll()
	w.must(w.StartLesson(ctx, w.admin, w.queue, 90))
	telegram := &outbox{}
	w.deliver(telegram)
	alarm = true
	w.now = w.now.Add(20 * time.Minute)
	w.must(w.Tick(ctx))
	w.respond(w.users[1], TurnActionPresent, 0)
	w.expectTurns(TurnPending, TurnPresent)
	sent := len(telegram.sent)
	w.deliver(telegram)
	if len(telegram.sent) != sent {
		t.Error("a message was sent during the alert")
	}
	alarm = false
	w.must(w.Tick(ctx))
	w.expectTurns(TurnSkipped, TurnCalled)
}
