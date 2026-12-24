package queue

import (
	"context"
	"fmt"
	"html"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
)

// title — назва черги для повідомлення Telegram.
func title(subject, teacher, kind string) string {
	text := fmt.Sprintf("<b>%s</b> · %s", html.EscapeString(subject), html.EscapeString(teacher))
	if kind == catalog.Consultation {
		text += " · консультація"
	}
	return text
}

func (c *change) title() string {
	subject, teacher := c.catalog.Names(c.session.SubjectID, c.session.TeacherID)
	return title(subject, teacher, c.session.QueueType)
}

func openButton(queueID int32) [][]notifications.Button {
	return [][]notifications.Button{{{Text: "📋 Переглянути чергу", Data: fmt.Sprintf("q:%d", queueID)}}}
}

// people — студенти за порядком, без вільних місць.
func people(entries []db.ListEntriesRow) []db.ListEntriesRow {
	var result []db.ListEntriesRow
	for _, entry := range entries {
		if entry.UserID != nil {
			result = append(result, entry)
		}
	}
	return result
}

// notifyPromoted попереджає тих, хто щойно став першим або другим. Сам запис у чергу — не просування.
func (c *change) notifyPromoted(ctx context.Context, before []db.ListEntriesRow) error {
	previous := map[int32]int{}
	for rank, entry := range people(before) {
		previous[entry.ID] = rank
	}
	texts := []string{
		"🔔 <b>Ви перші в черзі.</b> Готуйтеся показувати роботу.",
		"⏳ <b>Ви другі в черзі.</b> Перед вами один студент.",
	}
	for rank, entry := range people(c.entries) {
		if rank >= len(texts) {
			break
		}
		old, existed := previous[entry.ID]
		if !existed || rank >= old {
			continue
		}
		err := notifications.Queue(ctx, c.q, notifications.Message{
			TelegramID: *entry.TelegramID, Key: fmt.Sprintf("next:%d:%d:%d", entry.ID, entry.EntryRevision, rank),
			Body: texts[rank] + "\n\n" + c.title(), Buttons: openButton(c.session.ID),
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// notifyAll повідомляє всіх учасників черги.
func (c *change) notifyAll(ctx context.Context, event, text string) error {
	for _, entry := range people(c.entries) {
		err := notifications.Queue(ctx, c.q, notifications.Message{
			TelegramID: *entry.TelegramID, Key: fmt.Sprintf("%s:%d:%d:%d", event, c.session.ID, entry.ID, c.now.Unix()),
			Body: text + "\n\n" + c.title(), Buttons: openButton(c.session.ID),
		})
		if err != nil {
			return err
		}
	}
	return nil
}
