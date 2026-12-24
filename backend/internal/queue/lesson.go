package queue

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/schedule"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

// Здача (lesson_runs) — час, коли студентів викликають. Вона не змінює збереженого порядку черги.
const (
	responseSeconds = 10 * 60
	defaultRun      = 90 * time.Minute
	maxExtraMinutes = 240
)

// Дії студента під час здачі.
const (
	TurnActionPresent = "present"
	TurnActionLate    = "late"
	TurnActionAbsent  = "absent"
	TurnActionSkip    = "skip"
	TurnActionReady   = "ready"
	TurnActionExtend  = "extend"
)

func newToken() string {
	raw := make([]byte, 10)
	_, _ = rand.Read(raw) // У підтримуваних версіях Go не повертає помилки.
	return hex.EncodeToString(raw)
}

func (c *change) run(ctx context.Context) (*db.ListActiveRunsOfRow, error) {
	runs, err := c.q.ListActiveRunsOf(ctx, db.ListActiveRunsOfParams{Now: c.now.Unix(), SessionIds: []int32{c.session.ID}})
	if err != nil || len(runs) == 0 {
		return nil, err
	}
	return &runs[0], nil
}

// settle після кожної зміни перечитує чергу та вирішує, кого викликати або попередити.
func (c *change) settle(ctx context.Context, before []db.ListEntriesRow) error {
	if c.state() == Paused || c.state() == Archived {
		return nil
	}
	if err := c.reload(ctx); err != nil {
		return err
	}
	run, err := c.run(ctx)
	if err != nil {
		return err
	}
	if run != nil {
		return c.advance(ctx, run)
	}
	return c.notifyPromoted(ctx, before)
}

// startRun починає здачу, якщо її ще немає. Усім учасникам піде запитання про присутність.
func (c *change) startRun(ctx context.Context, ends time.Time) (*db.ListActiveRunsOfRow, error) {
	if c.state() == Paused {
		return nil, apperr.New(apperr.Conflict, "Чергу призупинено. Спочатку відновіть її.")
	}
	run, err := c.run(ctx)
	if err != nil || run != nil {
		return run, err
	}
	if err := c.q.StopRuns(ctx, c.session.ID); err != nil {
		return nil, err
	}
	if _, err := c.q.InsertRun(ctx, db.InsertRunParams{SessionID: c.session.ID, StartedAt: c.now.Unix(), EndsAt: ends.Unix()}); err != nil {
		return nil, err
	}
	return c.run(ctx)
}

// turns узгоджує присутність зі складом черги й повертає її за порядком місць.
func (c *change) turns(ctx context.Context, run *db.ListActiveRunsOfRow) ([]db.ListTurnsRow, error) {
	if err := c.q.DeleteStaleTurns(ctx, run.ID); err != nil {
		return nil, err
	}
	missing, err := c.q.ListEntriesWithoutTurn(ctx, db.ListEntriesWithoutTurnParams{SessionID: run.SessionID, RunID: run.ID})
	if err != nil {
		return nil, err
	}
	for _, entry := range missing {
		turn, err := c.q.InsertTurn(ctx, db.InsertTurnParams{RunID: run.ID, EntryID: entry.ID, UserID: entry.UserID, Token: newToken()})
		if err != nil {
			return nil, err
		}
		if err := c.q.QueueTurnMessage(ctx, db.QueueTurnMessageParams{AttendanceID: turn.ID, Revision: turn.Revision, Kind: "presence"}); err != nil {
			return nil, err
		}
	}
	return c.q.ListTurns(ctx, []int32{run.ID})
}

// setTurn змінює стан, анулює старі кнопки та ставить у чергу повідомлення.
func (c *change) setTurn(ctx context.Context, row *db.ListTurnsRow, state Turn, deadline, due *int64, message string) error {
	changed, err := c.q.ChangeTurn(ctx, db.ChangeTurnParams{ID: row.ID, State: string(state), Deadline: deadline, TurnDue: due, Token: newToken()})
	if err != nil {
		return err
	}
	row.State, row.Deadline, row.TurnDue, row.Revision, row.Token = changed.State, changed.Deadline, changed.TurnDue, changed.Revision, changed.Token
	if message == "" {
		return nil
	}
	return c.q.QueueTurnMessage(ctx, db.QueueTurnMessageParams{AttendanceID: row.ID, Revision: row.Revision, Kind: message})
}

// advance застосовує прострочені відповіді та викликає наступного, якщо біля викладача нікого немає.
func (c *change) advance(ctx context.Context, run *db.ListActiveRunsOfRow) error {
	turns, err := c.turns(ctx, run)
	if err != nil {
		return err
	}
	for i := range turns {
		if err := c.expire(ctx, &turns[i]); err != nil {
			return err
		}
	}
	busy := findTurn(turns, Turn.Busy)
	if busy == nil && !c.collecting(run, turns) {
		if busy = findTurn(turns, func(t Turn) bool { return t == TurnPresent }); busy != nil {
			// Десять хвилин на відповідь почнуться після доставки повідомлення.
			if err := c.setTurn(ctx, busy, TurnCalled, nil, nil, "call"); err != nil {
				return err
			}
		}
	}
	if busy == nil {
		return nil
	}
	if !run.CheckedIn {
		if err := c.q.SetState(ctx, db.SetStateParams{Key: fmt.Sprintf("lesson_checkin:%d", run.ID), Value: "done"}); err != nil {
			return err
		}
		run.CheckedIn = true
	}
	return c.warnThird(ctx, turns, busy.ID)
}

// expire: мовчання ніколи не зараховує роботу і не забирає місце, лише тимчасово пропускає студента.
func (c *change) expire(ctx context.Context, row *db.ListTurnsRow) error {
	now, state := c.now.Unix(), Turn(row.State)
	expired := row.Deadline != nil && *row.Deadline <= now
	if state == TurnServing {
		due := int64(0)
		if row.TurnDue != nil {
			due = *row.TurnDue
		}
		switch {
		case row.TurnDue == nil || due > 0 && due <= now:
			// Нуль означає, що нагадування вже надсилається.
			waiting := int64(0)
			return c.setTurn(ctx, row, TurnServing, nil, &waiting, "finish_reminder")
		case expired:
			if err := c.q.BumpEntry(ctx, row.EntryID); err != nil {
				return err
			}
			return c.setTurn(ctx, row, TurnSkipped, nil, nil, "turn_timeout")
		}
		return nil
	}
	if !expired {
		return nil
	}
	switch state {
	case TurnPending, TurnCalled:
		return c.setTurn(ctx, row, TurnSkipped, nil, nil, "skipped")
	case TurnLate:
		return c.setTurn(ctx, row, TurnPending, nil, nil, "reminder")
	}
	return nil
}

// collecting: спочатку збираємо відповіді всіх, щоб перевагу мало місце в черзі, а не швидкість натискання.
func (c *change) collecting(run *db.ListActiveRunsOfRow, turns []db.ListTurnsRow) bool {
	return collecting(run, turns, c.now)
}

func collecting(run *db.ListActiveRunsOfRow, turns []db.ListTurnsRow, now time.Time) bool {
	return !run.CheckedIn && now.Unix() < run.StartedAt+responseSeconds &&
		findTurn(turns, func(t Turn) bool { return t == TurnPending }) != nil
}

func (c *change) warnThird(ctx context.Context, turns []db.ListTurnsRow, busyID int32) error {
	waiting := 0
	for _, row := range turns {
		if row.ID == busyID || !Turn(row.State).Eligible() {
			continue
		}
		if waiting++; waiting < 2 {
			continue
		}
		if row.Warned != 0 {
			return nil
		}
		if err := c.q.QueueTurnMessage(ctx, db.QueueTurnMessageParams{AttendanceID: row.ID, Revision: row.Revision, Kind: "warning"}); err != nil {
			return err
		}
		return c.q.MarkWarned(ctx, row.ID)
	}
	return nil
}

func findTurn(turns []db.ListTurnsRow, match func(Turn) bool) *db.ListTurnsRow {
	for i := range turns {
		if match(Turn(turns[i].State)) {
			return &turns[i]
		}
	}
	return nil
}

func turnOf(turns []db.ListTurnsRow, entryID int32) *db.ListTurnsRow {
	for i := range turns {
		if turns[i].EntryID == entryID {
			return &turns[i]
		}
	}
	return nil
}

// checkTurnFresh не дає старому екрану випередити завершення часу на відповідь.
func (c *change) checkTurnFresh(ctx context.Context, entryID int32) error {
	run, err := c.run(ctx)
	if err != nil || run == nil {
		return err
	}
	turns, err := c.q.ListTurns(ctx, []int32{run.ID})
	if err != nil {
		return err
	}
	row := turnOf(turns, entryID)
	if row != nil && Turn(row.State) == TurnServing && row.Deadline != nil && *row.Deadline <= c.now.Unix() {
		return apperr.New(apperr.Conflict, "Час на відповідь після нагадування минув. Оновіть чергу.")
	}
	return nil
}

// Respond обробляє відповідь студента за одноразовим token із повідомлення або екрана.
func (s *Service) Respond(ctx context.Context, student students.Student, token, action string, minutes int) (int32, error) {
	queueID, err := s.base.FindTurnSession(ctx, token)
	if database.Missing(err) {
		return 0, staleButton()
	}
	if err != nil {
		return 0, err
	}
	return queueID, s.update(ctx, queueID, func(c *change) error {
		if c.state() == Paused {
			return apperr.New(apperr.Conflict, "Чергу призупинено. Відповісти можна буде після відновлення.")
		}
		run, err := c.run(ctx)
		if err != nil {
			return err
		}
		if run == nil {
			return staleButton()
		}
		turns, err := c.turns(ctx, run)
		if err != nil {
			return err
		}
		for i := range turns {
			if turns[i].Token == token && turns[i].UserID == student.ID {
				return c.respond(ctx, &turns[i], action, minutes)
			}
		}
		return staleButton()
	})
}

func staleButton() error {
	return apperr.WithCode(apperr.Conflict, "stale", "Ця кнопка застаріла. Оновіть чергу.")
}

func (c *change) respond(ctx context.Context, row *db.ListTurnsRow, action string, minutes int) error {
	now, state := c.now.Unix(), Turn(row.State)
	expired := row.Deadline != nil && *row.Deadline <= now
	if state == TurnServing && action != TurnActionExtend {
		return apperr.New(apperr.Conflict, "Спочатку завершіть поточний підхід.")
	}
	switch action {
	case TurnActionReady:
		if state != TurnCalled || expired {
			return apperr.New(apperr.Conflict, "Виклик уже неактуальний. Оновіть чергу.")
		}
		if minutes == 0 {
			minutes = int(value(row.PlannedMinutes))
		}
		due, err := c.after(minutes)
		if err != nil {
			return err
		}
		return c.setTurn(ctx, row, TurnServing, nil, due, "")
	case TurnActionExtend:
		if state != TurnServing || expired {
			return apperr.New(apperr.Conflict, "Підхід уже завершено. Оновіть чергу.")
		}
		due, err := c.after(minutes)
		if err != nil {
			return err
		}
		return c.setTurn(ctx, row, TurnServing, nil, due, "turn_extended")
	case TurnActionPresent:
		if state == TurnCalled {
			return apperr.New(apperr.Conflict, "Вас уже викликано. Підтвердьте, що готові здавати.")
		}
		return c.setTurn(ctx, row, TurnPresent, nil, nil, "confirmed")
	case TurnActionLate:
		deadline, err := c.after(minutes)
		if err != nil {
			return err
		}
		return c.setTurn(ctx, row, TurnLate, deadline, nil, "confirmed")
	case TurnActionAbsent:
		return c.setTurn(ctx, row, TurnAbsent, nil, nil, "confirmed")
	case TurnActionSkip:
		return c.setTurn(ctx, row, TurnNotReady, nil, nil, "confirmed")
	default:
		return apperr.New(apperr.Invalid, "Невідома дія.")
	}
}

func (c *change) after(minutes int) (*int64, error) {
	if minutes < 1 || minutes > maxExtraMinutes {
		return nil, apperr.WithCode(apperr.Invalid, "minutes_required", fmt.Sprintf("Вкажіть від 1 до %d хвилин.", maxExtraMinutes))
	}
	moment := c.now.Unix() + int64(minutes)*60
	return &moment, nil
}

// StartLesson починає здачу до вказаної тривалості.
func (s *Service) StartLesson(ctx context.Context, actor students.Student, queueID int32, minutes int) error {
	if minutes < 10 || minutes > 240 {
		return apperr.New(apperr.Invalid, "Тривалість здачі має бути від 10 до 240 хвилин.")
	}
	return s.manage(ctx, actor, queueID, "start_lesson", fmt.Sprint(minutes), func(c *change) error {
		_, err := c.startRun(ctx, c.now.Add(time.Duration(minutes)*time.Minute))
		return err
	})
}

// StopLesson завершує здачу. Автоматичний запуск за розкладом не повторить її на тій самій парі.
func (s *Service) StopLesson(ctx context.Context, actor students.Student, queueID int32) error {
	return s.manage(ctx, actor, queueID, "stop_lesson", "", func(c *change) error {
		if pair := schedule.Current(c.now); pair != 0 {
			if err := c.q.SetState(ctx, db.SetStateParams{Key: lessonKey(queueID, c.now, pair), Value: "stopped"}); err != nil {
				return err
			}
		}
		return c.q.StopRuns(ctx, queueID)
	})
}

func lessonKey(queueID int32, day time.Time, pair int) string {
	return fmt.Sprintf("lesson_schedule:%d:%s:%d", queueID, day.Format(time.DateOnly), pair)
}

// Tick застосовує прострочені відповіді в усіх поточних здачах.
func (s *Service) Tick(ctx context.Context) error {
	runs, err := s.base.ListActiveRuns(ctx)
	if err != nil {
		return err
	}
	for _, run := range runs {
		if err := s.tick(ctx, run); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) tick(ctx context.Context, run db.LessonRun) error {
	if run.EndsAt <= s.now().Unix() {
		return s.update(ctx, run.SessionID, func(c *change) error { return c.q.StopRuns(ctx, run.SessionID) })
	}
	turns, err := s.base.ListTurns(ctx, []int32{run.ID})
	if err != nil {
		return err
	}
	if !needsTick(run, turns, s.now().Unix()) {
		return nil
	}
	return s.update(ctx, run.SessionID, func(*change) error { return nil })
}

// needsTick дозволяє не блокувати чергу щоразу, коли час нічого не змінив.
func needsTick(run db.LessonRun, turns []db.ListTurnsRow, now int64) bool {
	busy := false
	for _, row := range turns {
		state := Turn(row.State)
		busy = busy || state.Busy()
		if row.Deadline != nil && *row.Deadline <= now {
			return true
		}
		if state == TurnServing && (row.TurnDue == nil || *row.TurnDue > 0 && *row.TurnDue <= now) {
			return true
		}
	}
	return !busy && now >= run.StartedAt+responseSeconds && findTurn(turns, func(t Turn) bool { return t == TurnPresent }) != nil
}
