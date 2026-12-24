package admin

import (
	"context"
	"crypto/rand"
	"fmt"
	"html"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const maxAnnouncement = 3500 // Разом із розміткою має вміститися в одне повідомлення Telegram.

// Maintenance закриває доступ студентам на час технічних робіт. Місця в чергах зберігаються.
// until — орієнтовний час завершення «20:15» або порожньо; notify — чи повідомити групу.
func (s *Service) Maintenance(ctx context.Context, actor students.Student, enabled bool, until string, notify bool) error {
	if err := actor.RequireOwner(); err != nil {
		return err
	}
	if _, err := time.Parse("15:04", until); until != "" && err != nil {
		return apperr.New(apperr.Invalid, "Вкажіть час завершення, наприклад 20:15.")
	}
	value, body := "0", "🟢 <b>Технічні роботи завершено.</b> Бот знову працює, усі місця в чергах збережено."
	if enabled {
		value, body = "1", "🛠 <b>Технічні роботи.</b> Бот тимчасово недоступний, але ваші місця в чергах збережено."
		if until != "" {
			body += "\nОрієнтовно до <b>" + until + "</b>."
		}
	}
	return s.change(ctx, actor, "maintenance", value, func(q *db.Queries) error {
		if err := q.SetState(ctx, db.SetStateParams{Key: "maintenance_mode", Value: value}); err != nil {
			return err
		}
		if err := q.SetState(ctx, db.SetStateParams{Key: "maintenance_end_time", Value: until}); err != nil {
			return err
		}
		if !notify {
			return nil
		}
		return broadcast(ctx, q, body)
	})
}

// Announce надсилає повідомлення власника всій групі.
func (s *Service) Announce(ctx context.Context, actor students.Student, text string) error {
	if err := actor.RequireOwner(); err != nil {
		return err
	}
	text = strings.TrimSpace(text)
	if length := utf8.RuneCountInString(text); length == 0 || length > maxAnnouncement {
		return apperr.New(apperr.Invalid, "Повідомлення має містити від 1 до %d символів.", maxAnnouncement)
	}
	return s.change(ctx, actor, "manual_broadcast", "", func(q *db.Queries) error {
		return broadcast(ctx, q, "📢 "+html.EscapeString(text))
	})
}

func broadcast(ctx context.Context, q *db.Queries, body string) error {
	users, err := q.ListUsers(ctx)
	if err != nil {
		return err
	}
	id := rand.Text()
	for _, user := range users {
		if user.IsBlocked {
			continue
		}
		message := notifications.Message{TelegramID: user.TelegramID, Key: fmt.Sprintf("broadcast:%s:%d", id, user.TelegramID), Body: body}
		if err := notifications.Queue(ctx, q, message); err != nil {
			return err
		}
	}
	return nil
}
