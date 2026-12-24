package bot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	telegram "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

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

func (b *Bot) reportPhoto(ctx context.Context, r *request) error {
	photo, err := b.Admin.ReportPhoto(ctx, r.student, r.id(1))
	if err != nil {
		return err
	}
	_, err = b.api.SendPhoto(ctx, &telegram.SendPhotoParams{ChatID: r.chatID, Photo: &models.InputFileString{Data: photo}})
	return err
}

// SendFile надсилає координатору документ: вікно Mini App не вміє зберігати файли на телефоні.
func (b *Bot) SendFile(ctx context.Context, telegramID int64, name string, content []byte) error {
	_, err := b.api.SendDocument(ctx, &telegram.SendDocumentParams{ChatID: telegramID, Document: &models.InputFileUpload{Filename: name, Data: bytes.NewReader(content)}})
	return b.delivery(err)
}

// UploadPhoto зберігає фото з Mini App у чаті координатора. Далі воно обробляється так само, як надіслане боту.
func (b *Bot) UploadPhoto(ctx context.Context, telegramID int64, content []byte) (message int, fileID string, err error) {
	sent, err := b.api.SendPhoto(ctx, &telegram.SendPhotoParams{ChatID: telegramID, Photo: &models.InputFileUpload{Filename: "table.jpg", Data: bytes.NewReader(content)}})
	if err != nil {
		return 0, "", b.delivery(err)
	}
	if len(sent.Photo) == 0 {
		return 0, "", errors.New("telegram returned no photo")
	}
	return sent.ID, sent.Photo[len(sent.Photo)-1].FileID, nil
}

func (b *Bot) delivery(err error) error {
	if errors.Is(err, telegram.ErrorForbidden) || errors.Is(err, telegram.ErrorBadRequest) {
		return apperr.New(apperr.Unavailable, "Telegram не прийняв файл. Перевірте, чи відкрито чат із ботом, і спробуйте ще раз.")
	}
	if err != nil {
		return b.clean(err)
	}
	return nil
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
