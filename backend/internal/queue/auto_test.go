package queue

import (
	"testing"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/schedule"
)

func TestScheduledLessonStartsOnce(t *testing.T) {
	w := newWorld(t, 1)
	ctx := t.Context()
	w.joinAll()
	begins := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	lesson := schedule.Lesson{Pair: 2, Subject: "ТМА", Teachers: []string{"Макетний В. С."}, Begins: begins, Ends: begins.Add(80 * time.Minute)}
	running := func() bool { return w.view(w.users[0]).Lesson != nil }
	start := func(lessons ...schedule.Lesson) {
		t.Helper()
		w.must(w.StartScheduled(ctx, lessons))
	}

	w.now = begins.Add(4 * time.Minute)
	start(lesson)
	if running() {
		t.Fatal("students need five minutes to arrive")
	}
	w.now = begins.Add(5 * time.Minute)
	other, cancelled := lesson, lesson
	other.Teachers, cancelled.Cancelled = []string{"Зразковий Д.С."}, true
	start(other, cancelled)
	if running() {
		t.Fatal("another teacher's or a cancelled lesson started the queue")
	}
	start(lesson)
	if !running() {
		t.Fatal("the lesson did not start")
	}
	w.must(w.StopLesson(ctx, w.admin, w.queue))
	start(lesson)
	if running() {
		t.Error("a stopped lesson started again")
	}
}

func TestReplacementMatchesBySurname(t *testing.T) {
	w := newWorld(t, 1)
	begins := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	w.now = begins.Add(10 * time.Minute)
	w.must(w.StartScheduled(t.Context(), []schedule.Lesson{{Pair: 2, Subject: "Тестовий модуль Альфа", Replacement: true,
		Teachers: []string{"Макетний"}, Begins: begins, Ends: begins.Add(time.Hour)}}))
	if w.view(w.users[0]).Lesson == nil {
		t.Error("the replacement did not start the queue")
	}
}
