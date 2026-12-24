// Package jobs запускає роботу за розкладом: виклики на здачу, сповіщення, нагадування та прибирання.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/alerts"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/grades"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/imports"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/polls"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/queue"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/schedule"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const (
	scheduleHour = 17 // Розклад на завтра — від 17:00 до 22:00.
	labsHour     = 18 // Незакриті роботи — у неділю від 18:00 до 22:00.
	quietHour    = 22
)

type Jobs struct {
	Base     *database.DB
	Queues   *queue.Service
	Schedule *schedule.Service
	Grades   *grades.Service
	Worker   *notifications.Worker
	Sender   notifications.Sender
	Location *time.Location
	Imports  *imports.Service
	Files    imports.Files
	// ChannelInterval — як часто перевіряти канал замін; 0 — не перевіряти.
	ChannelInterval time.Duration
	Polls           *polls.Service
	Alerts          *alerts.Service // nil — тривогу не перевіряти.
}

// Run працює до скасування контексту й чекає, доки завершаться всі розпочаті кроки.
func (j *Jobs) Run(ctx context.Context) {
	var group sync.WaitGroup
	type step struct {
		name  string
		every time.Duration
		run   func(ctx context.Context) error
	}
	steps := []step{
		{"turns", 3 * time.Second, j.turns},
		{"notifications", 2 * time.Second, j.Worker.Deliver},
		{"lessons", 30 * time.Second, j.lessons},
		{"reminders", 10 * time.Minute, func(ctx context.Context) error { return j.Remind(ctx, time.Now()) }},
		{"cleanup", 6 * time.Hour, func(ctx context.Context) error { return errors.Join(j.Worker.Clean(ctx), j.Imports.Clean(ctx)) }},
		{"remaining lessons", 5 * time.Minute, j.Schedule.NoticeRemaining},
		{"polls", 15 * time.Second, j.Polls.CloseExpired},
		{"photos", 2 * time.Second, func(ctx context.Context) error { return j.Imports.ReadPhotos(ctx, j.Files) }},
	}
	if j.ChannelInterval > 0 {
		steps = append(steps, step{"channel", j.ChannelInterval, j.Imports.Watch})
	}
	if j.Alerts != nil {
		steps = append(steps, step{"alerts", 5 * time.Second, j.Alerts.Watch})
	}
	for _, job := range steps {
		group.Go(func() {
			ticker := time.NewTicker(job.every)
			defer ticker.Stop()
			for {
				if err := job.run(ctx); err != nil && ctx.Err() == nil {
					slog.ErrorContext(ctx, "background job failed", "job", job.name, "error", err)
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		})
	}
	group.Wait()
}

func (j *Jobs) turns(ctx context.Context) error {
	if err := j.Queues.Tick(ctx); err != nil {
		return err
	}
	return j.Queues.DeliverTurns(ctx, j.Sender)
}

func (j *Jobs) lessons(ctx context.Context) error {
	if err := j.Queues.StartPlanned(ctx); err != nil {
		return err
	}
	if err := j.Queues.PromoteCoursework(ctx); err != nil {
		return err
	}
	today, err := j.Schedule.Today(ctx)
	if err != nil {
		return err
	}
	return j.Queues.StartScheduled(ctx, today.Lessons)
}

// Remind ставить у чергу щоденні та щотижневі сповіщення. Ключ не дає надіслати їх двічі.
func (j *Jobs) Remind(ctx context.Context, now time.Time) error {
	now = now.In(j.Location)
	sunday := now.Weekday() == time.Sunday && now.Hour() >= labsHour
	if now.Hour() < scheduleHour || now.Hour() >= quietHour {
		return nil
	}
	users, err := j.Base.ListUsers(ctx)
	if err != nil {
		return err
	}
	days, err := j.Schedule.Days(ctx, now.AddDate(0, 0, 1), 1)
	if err != nil {
		return err
	}
	for _, user := range users {
		if user.IsBlocked {
			continue
		}
		if user.NotifySchedule && len(days[0].Lessons) > 0 {
			if err := j.queue(ctx, user, "schedule:"+days[0].Date, "📅 <b>Завтра</b>\n\n"+days[0].HTML()); err != nil {
				return err
			}
		}
		if !sunday || !user.NotifyLabs {
			continue
		}
		progress, err := j.Grades.Progress(ctx, students.Student{ID: user.ID, TelegramID: user.TelegramID})
		if err != nil {
			return err
		}
		if text := missing(progress); text != "" {
			if err := j.queue(ctx, user, "labs:"+now.Format(time.DateOnly), text); err != nil {
				return err
			}
		}
	}
	return nil
}

func (j *Jobs) queue(ctx context.Context, user db.User, event, body string) error {
	return notifications.Queue(ctx, j.Base.Queries, notifications.Message{
		TelegramID: user.TelegramID, Key: fmt.Sprintf("%s:%d", event, user.TelegramID), Body: body,
	})
}

func missing(progress grades.Progress) string {
	var lines []string
	for _, subject := range progress.Subjects {
		var labs []string
		for _, lab := range subject.Labs {
			if !lab.Done {
				labs = append(labs, fmt.Sprint(lab.Number))
			}
		}
		if len(labs) > 0 {
			lines = append(lines, "• <b>"+html.EscapeString(subject.Name)+"</b>: ЛР "+strings.Join(labs, ", "))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "🧪 <b>Ще не здано</b>\n\n" + strings.Join(lines, "\n") + "\n\n<i>Вимкнути: «👤 Мій профіль» → «🔔 Сповіщення».</i>"
}
