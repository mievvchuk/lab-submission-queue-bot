package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
)

const (
	batchSize   = 20 // Telegram дозволяє близько 30 повідомлень за секунду.
	maxAttempts = 6
	keepSent    = 30 * 24 * time.Hour
)

// Worker надсилає збережені повідомлення.
type Worker struct {
	base   *database.DB
	sender Sender
	now    func() time.Time
}

func NewWorker(base *database.DB, sender Sender) *Worker {
	return &Worker{base: base, sender: sender, now: time.Now}
}

// Deliver надсилає одну порцію повідомлень, час яких настав.
func (w *Worker) Deliver(ctx context.Context) error {
	batch, err := w.base.ClaimNotifications(ctx, batchSize)
	if err != nil {
		return err
	}
	for _, item := range batch {
		if err := w.deliver(ctx, item); err != nil {
			return err
		}
	}
	return nil
}

func (w *Worker) deliver(ctx context.Context, item db.Notification) error {
	message := Message{TelegramID: item.TelegramID, Key: item.DedupeKey, Body: item.Body}
	if item.Buttons != nil {
		if err := json.Unmarshal(item.Buttons, &message.Buttons); err != nil {
			return err
		}
	}
	err := w.sender.Send(ctx, message)
	var delay Delay
	switch {
	case err == nil:
		return w.base.FinishNotification(ctx, db.FinishNotificationParams{ID: item.ID, Status: "sent"})
	case errors.As(err, &delay):
		return w.base.DelayNotification(ctx, db.DelayNotificationParams{ID: item.ID, SendAfter: w.now().Add(delay.After + time.Second)})
	case errors.Is(err, ErrUnreachable) || item.Attempts >= maxAttempts:
		slog.WarnContext(ctx, "notification was not delivered", "id", item.ID, "attempts", item.Attempts, "error", err)
		return w.base.FinishNotification(ctx, db.FinishNotificationParams{ID: item.ID, Status: "failed"})
	default:
		// Пауза зростає: 30 с, 1 хв, 2 хв, 4 хв, 8 хв.
		wait := 15 * time.Second << item.Attempts
		return w.base.DelayNotification(ctx, db.DelayNotificationParams{ID: item.ID, SendAfter: w.now().Add(wait)})
	}
}

// Clean вилучає давно оброблені записи.
func (w *Worker) Clean(ctx context.Context) error {
	now := w.now()
	return errors.Join(
		w.base.DeleteOldNotifications(ctx, now.Add(-keepSent)),
		w.base.DeleteOldUpdates(ctx, now.Add(-7*24*time.Hour)),
		w.base.DeleteExpiredSessions(ctx, now.Unix()),
	)
}
