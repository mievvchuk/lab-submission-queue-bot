package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/schedule"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const (
	planPrefix = "consultation_start:"
	maxAhead   = 60 * 24 * time.Hour
)

// Консультація не має пари в розкладі, тому її початок координатор призначає сам.
type consultation struct {
	StartsAt int64  `json:"starts_at"`
	Minutes  int    `json:"minutes"`
	Actor    int64  `json:"actor"`
	Status   string `json:"status"`
}

const planPending = "pending"

func planKey(queueID int32) string { return fmt.Sprint(planPrefix, queueID) }

// planQueue повертає 0 для пошкодженого ключа: такої черги немає.
func planQueue(key string) int32 {
	id, _ := strconv.ParseInt(strings.TrimPrefix(key, planPrefix), 10, 32)
	return int32(id)
}

func checkDuration(minutes int) error {
	if minutes < 10 || minutes > 240 {
		return apperr.New(apperr.Invalid, "Тривалість здачі має бути від 10 до 240 хвилин.")
	}
	return nil
}

// StartLesson одразу починає здачу на вказану тривалість.
func (s *Service) StartLesson(ctx context.Context, actor students.Student, queueID int32, minutes int) error {
	if err := checkDuration(minutes); err != nil {
		return err
	}
	return s.manage(ctx, actor, queueID, "start_lesson", fmt.Sprint(minutes), func(c *change) error {
		if _, err := c.q.DeleteState(ctx, planKey(queueID)); err != nil {
			return err
		}
		_, err := c.startRun(ctx, c.now.Add(time.Duration(minutes)*time.Minute))
		return err
	})
}

// PlanLesson призначає початок консультації. Новий час замінює попередній.
func (s *Service) PlanLesson(ctx context.Context, actor students.Student, queueID int32, startsAt time.Time, minutes int) error {
	if err := checkDuration(minutes); err != nil {
		return err
	}
	details := fmt.Sprintf("%s, %d хв", startsAt.In(s.location).Format("02.01.2006 15:04"), minutes)
	return s.manage(ctx, actor, queueID, "schedule_consultation", details, func(c *change) error {
		if c.session.QueueType != catalog.Consultation {
			return apperr.New(apperr.Invalid, "Здача на парі починається за розкладом. Призначити час можна лише для консультації.")
		}
		if !startsAt.After(c.now) || startsAt.After(c.now.Add(maxAhead)) {
			return apperr.New(apperr.Invalid, "Оберіть час у найближчі два місяці.")
		}
		run, err := c.run(ctx)
		if err != nil {
			return err
		}
		if run != nil {
			return apperr.New(apperr.Conflict, "Здача вже триває. Спочатку завершіть її.")
		}
		raw, err := json.Marshal(consultation{startsAt.Unix(), minutes, actor.TelegramID, planPending})
		if err != nil {
			return err
		}
		return c.q.SetState(ctx, db.SetStateParams{Key: planKey(queueID), Value: string(raw)})
	})
}

// StopLesson завершує здачу та скасовує призначений час. Розклад не почне її вдруге на тій самій парі.
func (s *Service) StopLesson(ctx context.Context, actor students.Student, queueID int32) error {
	return s.manage(ctx, actor, queueID, "stop_lesson", "", func(c *change) error {
		if pair := schedule.Current(c.now); pair != 0 {
			if err := c.q.SetState(ctx, db.SetStateParams{Key: lessonKey(queueID, c.now, pair), Value: "stopped"}); err != nil {
				return err
			}
		}
		if _, err := c.q.DeleteState(ctx, planKey(queueID)); err != nil {
			return err
		}
		return c.q.StopRuns(ctx, queueID)
	})
}

// planned читає призначені початки, лише якщо серед черг є консультації.
func (s *Service) planned(ctx context.Context, sessions []db.QueueSession) (map[int32]*Start, error) {
	plans := map[int32]*Start{}
	if !slices.ContainsFunc(sessions, func(session db.QueueSession) bool { return session.QueueType == catalog.Consultation }) {
		return plans, nil
	}
	rows, err := s.base.ListStates(ctx, planPrefix)
	for _, row := range rows {
		if plan, ok := readPlan(row.Value); ok {
			plans[planQueue(row.Key)] = &Start{StartsAt: time.Unix(plan.StartsAt, 0).UTC(), Minutes: plan.Minutes}
		}
	}
	return plans, err
}

// StartPlanned починає консультації, час яких настав.
func (s *Service) StartPlanned(ctx context.Context) error {
	rows, err := s.base.ListStates(ctx, planPrefix)
	if err != nil {
		return err
	}
	for _, row := range rows {
		plan, ok := readPlan(row.Value)
		if !ok || plan.StartsAt > s.now().Unix() {
			continue
		}
		if err := s.startPlanned(ctx, planQueue(row.Key)); err != nil {
			return err
		}
	}
	return nil
}

// readPlan пропускає й плани, які попередня версія вже виконала або скасувала.
func readPlan(raw string) (consultation, bool) {
	var plan consultation
	err := json.Unmarshal([]byte(raw), &plan)
	return plan, err == nil && plan.Status == planPending
}

func (s *Service) startPlanned(ctx context.Context, queueID int32) error {
	err := s.update(ctx, queueID, func(c *change) error {
		raw, err := c.q.GetState(ctx, planKey(queueID))
		if database.Missing(err) {
			return nil // Координатор щойно скасував.
		}
		if err != nil {
			return err
		}
		plan, ok := readPlan(raw)
		ends := time.Unix(plan.StartsAt, 0).Add(time.Duration(plan.Minutes) * time.Minute)
		if !ok || plan.StartsAt > c.now.Unix() || c.state() == Paused && ends.After(c.now) {
			return nil // Призупинена черга почне після відновлення, якщо час ще не мине.
		}
		if _, err := c.q.DeleteState(ctx, planKey(queueID)); err != nil {
			return err
		}
		if !ends.After(c.now) {
			return nil
		}
		_, err = c.startRun(ctx, ends)
		return err
	})
	if apperr.Is(err, apperr.Conflict) || apperr.Is(err, apperr.NotFound) {
		_, err = s.base.DeleteState(ctx, planKey(queueID)) // Чергу вже архівовано.
	}
	return err
}
