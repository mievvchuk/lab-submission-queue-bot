package queue

import (
	"testing"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
)

func TestCourseworkIsPromotedOnceADay(t *testing.T) {
	w := newWorld(t, 4)
	w.joinAll()
	w.expectOrder("1 2 3 4")
	_, err := w.base.Pool.Exec(t.Context(), `INSERT INTO catalog_priority_window (id, starts, ends) VALUES (1, '2026-12-24', '2026-12-26');
		INSERT INTO catalog_supervisors (ordinal, teacher_id) VALUES (1, 1);
		INSERT INTO catalog_supervisees (supervisor, ordinal, student) VALUES (1, 1, 'Студент №03'), (1, 2, 'Студент №04')`)
	w.must(err)
	w.catalog = catalog.NewStore(w.base) // Каталог уже прочитано під час створення черги.
	w.must(w.PromoteCoursework(t.Context()))
	w.expectOrder("3 4 1 2")

	// Координатор переставив студента: до завтра порядок лишається.
	w.must(w.Command(t.Context(), w.admin, w.queue, w.ref(w.users[0]), CommandMove, 1))
	w.must(w.PromoteCoursework(t.Context()))
	w.expectOrder("1 3 4 2")
	w.now = w.now.AddDate(0, 0, 1)
	w.must(w.PromoteCoursework(t.Context()))
	w.expectOrder("1 3 4 2") // Усіх курсових уже позначено.
}
