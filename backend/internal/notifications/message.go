// Package notifications доставляє повідомлення Telegram окремо від зміни даних.
package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
)

// Button виконує дію бота (Data) або відкриває розділ Mini App (App).
type Button struct {
	Text string `json:"text"`
	Data string `json:"data,omitempty"`
	App  string `json:"app,omitempty"`
}

// Message — повідомлення одному студенту. Body — уже безпечний HTML для Telegram.
type Message struct {
	TelegramID int64
	Key        string // Повторне повідомлення з тим самим ключем не надсилається.
	Body       string
	Buttons    [][]Button
	Group      bool // TelegramID — чат групи, а не студент.
}

// Sender надсилає одне повідомлення. У тестах його замінює фіктивна реалізація.
type Sender interface {
	Send(ctx context.Context, message Message) error
}

// ErrUnreachable — студент заблокував бота або ще не відкривав його: повторювати немає сенсу.
var ErrUnreachable = errors.New("telegram user is unreachable")

// Delay — Telegram просить зачекати перед наступним запитом.
type Delay struct{ After time.Duration }

func (d Delay) Error() string { return fmt.Sprintf("telegram asks to wait %s", d.After) }

// Queue зберігає повідомлення в транзакції викликача: скасована зміна нічого не надішле.
func Queue(ctx context.Context, q *db.Queries, message Message) error {
	if message.TelegramID <= 0 && !message.Group {
		return nil // Студента додав координатор, Telegram ще не прив'язано.
	}
	var buttons []byte
	if len(message.Buttons) > 0 {
		var err error
		if buttons, err = json.Marshal(message.Buttons); err != nil {
			return err
		}
	}
	return q.QueueNotification(ctx, db.QueueNotificationParams{
		TelegramID: message.TelegramID, DedupeKey: message.Key, Body: message.Body, Buttons: buttons,
	})
}
