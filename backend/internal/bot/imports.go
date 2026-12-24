package bot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	telegram "github.com/go-telegram/bot"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
)

const maxPhoto = 15 << 20

// receivePhoto приймає фото таблиці замін. Результат прийде окремим повідомленням.
func (b *Bot) receivePhoto(ctx context.Context, r *request) error {
	first, err := b.Imports.AddPhoto(ctx, r.student, r.album, r.sentID, r.photo)
	if err != nil || !first {
		return err
	}
	return b.send(ctx, r.chatID, "⏳ Читаю таблицю замін. Зазвичай це триває до двох хвилин.", nil)
}

func (b *Bot) publishImport(ctx context.Context, r *request) error {
	return b.decided(ctx, r, b.Imports.Publish(ctx, r.student, r.arg(1), r.arg(2)), "✅ Заміни опубліковано. Група отримає повідомлення.")
}

func (b *Bot) rejectImport(ctx context.Context, r *request) error {
	return b.decided(ctx, r, b.Imports.Reject(ctx, r.student, r.arg(1), r.arg(2)), "❌ Чернетку відхилено. Розклад не змінено.")
}

// decided показує підсумок, а якщо чернетка змінилася — її нову версію.
func (b *Bot) decided(ctx context.Context, r *request, err error, done string) error {
	if apperr.CodeOf(err) == "stale" {
		b.answer(ctx, r, "⚠️ "+err.Error(), true)
		draft, err := b.Imports.Get(ctx, r.student, r.arg(1))
		if err != nil {
			return err
		}
		return b.show(ctx, r, draft.HTML(), draft.Buttons())
	}
	if err != nil {
		return err
	}
	return b.show(ctx, r, done, nil)
}

// Photo реалізує imports.Files. Адреса файлу містить токен, тому помилки очищуються.
func (b *Bot) Photo(ctx context.Context, fileID string) ([]byte, error) {
	file, err := b.api.GetFile(ctx, &telegram.GetFileParams{FileID: fileID})
	if err != nil {
		return nil, b.clean(err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, b.api.FileDownloadLink(file), nil)
	if err != nil {
		return nil, b.clean(err)
	}
	response, err := b.files.Do(request)
	if err != nil {
		return nil, b.clean(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("telegram file: HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxPhoto+1))
	if err == nil && len(body) > maxPhoto {
		err = errors.New("telegram file is too large")
	}
	return body, err
}
