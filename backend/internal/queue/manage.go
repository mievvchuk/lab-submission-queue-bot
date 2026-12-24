package queue

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const maxDescription = 300

// Команди координатора щодо одного студента.
const (
	CommandCall     = "call"     // Викликати або повторити виклик.
	CommandSkip     = "skip"     // Пропустити зі збереженням місця.
	CommandReturn   = "return"   // Повернути до виклику.
	CommandEnd      = "end"      // Перемістити в кінець.
	CommandComplete = "complete" // Зарахувати всі обрані роботи.
	CommandRemove   = "remove"   // Вилучити з черги.
	CommandMove     = "move"     // Поставити на вказане місце.
)

// manage перевіряє права координатора та записує дію в журнал у тій самій транзакції.
func (s *Service) manage(ctx context.Context, actor students.Student, queueID int32, action, details string, act func(c *change) error) error {
	if err := actor.RequireAdmin(); err != nil {
		return err
	}
	return s.update(ctx, queueID, func(c *change) error {
		if err := act(c); err != nil {
			return err
		}
		return students.Audit(ctx, c.q, actor.TelegramID, action, strings.TrimSuffix(fmt.Sprintf("%d: %s", queueID, details), ": "))
	})
}

// Next викликає наступного: спершу серед присутніх, потім серед тих, хто ще не відповів.
func (s *Service) Next(ctx context.Context, actor students.Student, queueID int32) error {
	return s.manage(ctx, actor, queueID, "call_next", "", func(c *change) error {
		run, err := c.startRun(ctx, c.now.Add(defaultRun))
		if err != nil {
			return err
		}
		turns, err := c.turns(ctx, run)
		if err != nil {
			return err
		}
		if busy := findTurn(turns, Turn.Busy); busy != nil {
			return busyError(busy)
		}
		next := findTurn(turns, func(t Turn) bool { return t == TurnPresent })
		if next == nil {
			next = findTurn(turns, func(t Turn) bool { return t == TurnPending })
		}
		if next == nil {
			return apperr.New(apperr.Conflict, "Немає кого викликати: усі відсутні або пропущені.")
		}
		return c.setTurn(ctx, next, TurnCalled, nil, nil, "call")
	})
}

func busyError(row *db.ListTurnsRow) error {
	return apperr.New(apperr.Conflict, "Зараз черга: %s. Спочатку завершіть або пропустіть цей підхід.", row.FullName)
}

// Command виконує дію координатора над записом студента. position потрібна лише для CommandMove.
func (s *Service) Command(ctx context.Context, actor students.Student, queueID int32, ref Ref, command string, position int) error {
	return s.manage(ctx, actor, queueID, command+"_entry", fmt.Sprint(ref.ID), func(c *change) error {
		entry, err := c.entry(ref)
		if err != nil {
			return err
		}
		switch command {
		case CommandCall, CommandSkip, CommandReturn:
			return c.correct(ctx, entry.ID, command)
		case CommandEnd:
			return c.moveToEnd(ctx, entry.ID)
		case CommandComplete:
			return c.complete(ctx, entry, readLabs(entry.SelectedLabs))
		case CommandRemove:
			return c.remove(ctx, entry)
		case CommandMove:
			return c.move(ctx, entry.ID, position)
		default:
			return apperr.New(apperr.Invalid, "Невідома дія.")
		}
	})
}

func (c *change) correct(ctx context.Context, entryID int32, command string) error {
	run, err := c.run(ctx)
	if err != nil {
		return err
	}
	if run == nil {
		if command != CommandCall {
			return apperr.New(apperr.Conflict, "Здачу ще не розпочато.")
		}
		if run, err = c.startRun(ctx, c.now.Add(defaultRun)); err != nil {
			return err
		}
	}
	if c.state() == Paused {
		return apperr.New(apperr.Conflict, "Чергу призупинено. Спочатку відновіть її.")
	}
	turns, err := c.turns(ctx, run)
	if err != nil {
		return err
	}
	row := turnOf(turns, entryID)
	if row == nil {
		return stale()
	}
	if command == CommandCall {
		if busy := findTurn(turns, Turn.Busy); busy != nil && (busy.EntryID != entryID || Turn(busy.State) == TurnServing) {
			return busyError(busy)
		}
		return c.setTurn(ctx, row, TurnCalled, nil, nil, "call")
	}
	state := TurnSkipped
	if command == CommandReturn {
		state = TurnPresent
		if Turn(row.State).Busy() {
			return apperr.New(apperr.Conflict, "Студента вже викликано.")
		}
	}
	return c.setTurn(ctx, row, state, nil, nil, "confirmed")
}

// remove лишає вільне місце на тому самому номері, як і добровільний вихід.
func (c *change) remove(ctx context.Context, entry db.ListEntriesRow) error {
	if err := c.endTurn(ctx, entry.ID); err != nil {
		return err
	}
	if err := c.q.CloseEntry(ctx, db.CloseEntryParams{ID: entry.ID, Status: "removed"}); err != nil {
		return err
	}
	_, err := c.q.InsertEntry(ctx, db.InsertEntryParams{SessionID: c.session.ID, Position: entry.Position})
	return err
}

// move ставить студента на місце; якщо черга коротша, проміжні місця лишаються вільними.
func (c *change) move(ctx context.Context, id int32, position int) error {
	if err := validPosition(position); err != nil {
		return err
	}
	if length := len(c.entries); position > length {
		// Студент звільняє власне місце, тому вільних потрібно на одне більше.
		err := c.q.InsertVacantEntries(ctx, db.InsertVacantEntriesParams{
			SessionID: c.session.ID, First: int32(length + 1), Last: int32(position)})
		if err != nil {
			return err
		}
		if err := c.reload(ctx); err != nil {
			return err
		}
	}
	ids, err := Move(c.ids(), id, position)
	if err != nil {
		return err
	}
	return c.reorder(ctx, ids)
}

// AddStudent записує студента від імені координатора: стан черги, підгрупа та перелік робіт не перевіряються.
func (s *Service) AddStudent(ctx context.Context, actor students.Student, queueID, userID int32, position int) error {
	return s.manage(ctx, actor, queueID, "admin_add_student", fmt.Sprint(userID), func(c *change) error {
		user, err := c.q.LockUser(ctx, userID)
		if database.Missing(err) {
			return apperr.New(apperr.NotFound, "Студента не знайдено.")
		}
		if err != nil {
			return err
		}
		if user.IsBlocked {
			return apperr.New(apperr.Conflict, "Доступ цього студента обмежено.")
		}
		_, err = c.place(ctx, user.ID, user.FullName, position)
		return err
	})
}

var announcements = map[Action]string{
	Pause:  "⏸ Чергу призупинено. Ваше місце збережено.",
	Resume: "▶️ Чергу відновлено. Запис і виклики знову працюють.",
	Close:  "🔒 Запис у чергу закрито. Ваше місце збережено.",
}

// SetState призупиняє, відновлює, закриває або архівує чергу.
func (s *Service) SetState(ctx context.Context, actor students.Student, queueID int32, action Action) error {
	return s.manage(ctx, actor, queueID, string(action)+"_session", "", func(c *change) error {
		next, err := c.state().Next(action)
		if err != nil || next == c.state() {
			return err
		}
		if next == Archived {
			return c.archive(ctx)
		}
		if c.state() == Paused {
			if err := c.shiftTimers(ctx); err != nil {
				return err
			}
		}
		change := db.SetSessionStateParams{ID: queueID, Status: string(next)}
		if next == Paused {
			moment := c.now.Unix()
			change.PausedAt = &moment
		}
		if err := c.q.SetSessionState(ctx, change); err != nil {
			return err
		}
		c.session.Status, c.session.PausedAt = change.Status, change.PausedAt
		return c.notifyAll(ctx, string(action), announcements[action])
	})
}

// shiftTimers: час паузи не забирає хвилин ні у викликаного студента, ні в того, хто здає.
func (c *change) shiftTimers(ctx context.Context) error {
	run, err := c.run(ctx)
	if err != nil || run == nil || c.session.PausedAt == nil {
		return err
	}
	delta := max(0, c.now.Unix()-max(*c.session.PausedAt, run.StartedAt))
	return errors.Join(
		c.q.ShiftTurns(ctx, db.ShiftTurnsParams{Delta: delta, RunID: run.ID}),
		c.q.ShiftRun(ctx, db.ShiftRunParams{Delta: delta, ID: run.ID}),
	)
}

func (c *change) archive(ctx context.Context) error {
	steps := []func(context.Context, int32) error{
		c.q.StopRuns, c.q.CancelSwaps, c.q.ArchiveEntries, c.q.DeleteVacantEntries, c.q.ArchiveSession,
	}
	for _, step := range steps {
		if err := step(ctx, c.session.ID); err != nil {
			return err
		}
	}
	c.session.Status = string(Archived)
	return nil
}

// ChangeSettings змінює опис та ліміт учасників. capacity 0 знімає ліміт.
func (s *Service) ChangeSettings(ctx context.Context, actor students.Student, queueID int32, description string, capacity int) error {
	description = strings.TrimSpace(description)
	if utf8.RuneCountInString(description) > maxDescription {
		return apperr.New(apperr.Invalid, "Опис має містити не більше %d символів.", maxDescription)
	}
	if capacity < 0 || capacity > MaxPosition {
		return apperr.New(apperr.Invalid, "Ліміт учасників — від 1 до %d.", MaxPosition)
	}
	return s.manage(ctx, actor, queueID, "update_session", fmt.Sprintf("capacity=%d", capacity), func(c *change) error {
		return c.q.UpdateSessionSettings(ctx, db.UpdateSessionSettingsParams{ID: queueID, Description: description, Capacity: positive(capacity)})
	})
}

// storedTime — час у тому форматі, який уже зберігає та порівнює попередня версія.
func storedTime(moment time.Time) string {
	return moment.UTC().Format("2006-01-02T15:04:05.000000-07:00")
}

// Restart архівує чергу й одразу відкриває нову з тими, хто не встиг здати, у тому самому порядку.
func (s *Service) Restart(ctx context.Context, actor students.Student, queueID int32) (int32, error) {
	var created db.QueueSession
	err := s.manage(ctx, actor, queueID, "restart_session", "", func(c *change) error {
		remaining := people(c.entries)
		for _, entry := range remaining {
			if err := c.q.CloseEntry(ctx, db.CloseEntryParams{ID: entry.ID, Status: "transferred"}); err != nil {
				return err
			}
		}
		if err := c.archive(ctx); err != nil {
			return err
		}
		var err error
		created, err = c.q.InsertSession(ctx, db.InsertSessionParams{
			SubjectID: c.session.SubjectID, TeacherID: c.session.TeacherID, LessonTitle: c.session.LessonTitle,
			QueueType: c.session.QueueType, Description: c.session.Description, Capacity: c.session.Capacity,
		})
		if err != nil {
			return err
		}
		for i, old := range remaining {
			place := int32(i + 1)
			entry, err := c.q.InsertEntry(ctx, db.InsertEntryParams{
				SessionID: created.ID, UserID: old.UserID, Position: &place, CourseworkPriority: old.CourseworkPriority})
			if err != nil {
				return err
			}
			err = c.q.SetEntryPlan(ctx, db.SetEntryPlanParams{
				ID: entry.ID, SelectedLabs: old.SelectedLabs, LabCount: old.LabCount, PlannedMinutes: old.PlannedMinutes})
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		s.changed(created.ID)
	}
	return created.ID, err
}

// RemoveUser вилучає студента з усіх черг, наприклад після блокування.
func (s *Service) RemoveUser(ctx context.Context, actor students.Student, userID int32) error {
	entries, err := s.base.ListActiveEntriesOfUser(ctx, userID)
	if err != nil {
		return err
	}
	for _, item := range entries {
		err := s.manage(ctx, actor, item.SessionID, "remove_entry", fmt.Sprint(item.ID), func(c *change) error {
			for _, entry := range c.entries {
				if value(entry.UserID) == userID {
					return c.remove(ctx, entry)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// ArchiveSubject архівує всі відкриті черги предмета.
func (s *Service) ArchiveSubject(ctx context.Context, actor students.Student, subjectID int32) error {
	sessions, err := s.base.ListSessions(ctx)
	if err != nil {
		return err
	}
	for _, session := range sessions {
		if session.SubjectID != subjectID {
			continue
		}
		if err := s.SetState(ctx, actor, session.ID, Archive); err != nil {
			return err
		}
	}
	return nil
}
