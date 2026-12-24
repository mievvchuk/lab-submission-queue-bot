// Package bot — Telegram-адаптер. Він показує екрани та викликає ті самі сервіси, що й HTTP API.
package bot

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	telegram "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/admin"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/grades"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/imports"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/polls"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/queue"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/schedule"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const (
	maxUpdate     = 1 << 20
	requestLimit  = 20 * time.Second
	pollTimeout   = 50 * time.Second
	secretHeader  = "X-Telegram-Bot-Api-Secret-Token"
	alertLimit    = 190 // Telegram дозволяє 200 символів у сповіщенні на кнопці.
	genericFailed = "Щось пішло не так. Спробуйте ще раз."
)

type Dependencies struct {
	Base       *database.DB
	Students   *students.Service
	Queues     *queue.Service
	Grades     *grades.Service
	Schedule   *schedule.Service
	Catalog    *catalog.Store
	Admin      *admin.Service
	Imports    *imports.Service
	Polls      *polls.Service
	Token      string
	Secret     string // Секрет вебхука.
	MiniAppURL string // Закінчується на /app/; порожня, якщо Mini App ще не опубліковано.
	Group      string
	Location   *time.Location
	ServerURL  string // Інша адреса Telegram API: потрібна тестам.
}

type Bot struct {
	Dependencies
	api   *telegram.Bot
	files *http.Client
}

// New не звертається до Telegram.
func New(deps Dependencies) (*Bot, error) {
	b := &Bot{Dependencies: deps, files: &http.Client{Timeout: time.Minute}}
	options := []telegram.Option{
		telegram.WithSkipGetMe(),
		telegram.WithNotAsyncHandlers(),
		telegram.WithHTTPClient(pollTimeout, &http.Client{Timeout: pollTimeout + 10*time.Second}),
		telegram.WithAllowedUpdates(allowedUpdates),
		telegram.WithDefaultHandler(func(ctx context.Context, _ *telegram.Bot, update *models.Update) {
			if err := b.Handle(ctx, update); err != nil {
				slog.ErrorContext(ctx, "telegram update failed", "error", err)
			}
		}),
		telegram.WithErrorsHandler(func(err error) { slog.Warn("telegram request failed", "error", b.clean(err)) }),
	}
	if deps.ServerURL != "" {
		options = append(options, telegram.WithServerURL(deps.ServerURL))
	}
	api, err := telegram.New(deps.Token, options...)
	if err != nil {
		return nil, b.clean(err)
	}
	b.api = api
	return b, nil
}

var allowedUpdates = telegram.AllowedUpdates{"message", "callback_query"}

// clean прибирає токен: мережеві помилки містять повну адресу запиту.
func (b *Bot) clean(err error) error {
	if text := err.Error(); strings.Contains(text, b.Token) {
		return errors.New(strings.ReplaceAll(text, b.Token, "<token>"))
	}
	return err
}

// Prepare реєструє команди та кнопку меню.
func (b *Bot) Prepare(ctx context.Context) error {
	list := make([]models.BotCommand, len(commands))
	for i, item := range commands {
		list[i] = models.BotCommand{Command: item.name, Description: item.text}
	}
	if _, err := b.api.SetMyCommands(ctx, &telegram.SetMyCommandsParams{Commands: list}); err != nil {
		return b.clean(err)
	}
	if b.MiniAppURL == "" {
		return nil
	}
	_, err := b.api.SetChatMenuButton(ctx, &telegram.SetChatMenuButtonParams{MenuButton: models.MenuButtonWebApp{
		Type: models.MenuButtonTypeWebApp, Text: "Mini App", WebApp: models.WebAppInfo{URL: b.MiniAppURL},
	}})
	if err != nil {
		return b.clean(err)
	}
	return nil
}

// Poll отримує оновлення довгим опитуванням до скасування контексту.
func (b *Bot) Poll(ctx context.Context) error {
	if _, err := b.api.DeleteWebhook(ctx, &telegram.DeleteWebhookParams{}); err != nil {
		return b.clean(err)
	}
	b.api.Start(ctx)
	return nil
}

// RegisterWebhook просить Telegram надсилати оновлення на адресу сервера.
func (b *Bot) RegisterWebhook(ctx context.Context, origin string) error {
	_, err := b.api.SetWebhook(ctx, &telegram.SetWebhookParams{
		URL: origin + "/telegram/webhook", SecretToken: b.Secret, AllowedUpdates: allowedUpdates, MaxConnections: 10,
	})
	if err != nil {
		return b.clean(err)
	}
	return nil
}

// ServeHTTP приймає вебхук. Код 500 просить Telegram повторити оновлення, яке не вдалося навіть зареєструвати.
func (b *Bot) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if b.Secret == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get(secretHeader)), []byte(b.Secret)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var update models.Update
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxUpdate)).Decode(&update); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	// Обробка не залежить від з'єднання: Telegram може закрити його раніше.
	if err := b.Handle(context.WithoutCancel(r.Context()), &update); err != nil {
		slog.ErrorContext(r.Context(), "telegram update failed", "error", err)
		http.Error(w, "retry", http.StatusInternalServerError)
	}
}

// request — одне повідомлення або натискання кнопки.
type request struct {
	chatID    int64 // Студент; у приватному чаті збігається з номером чату.
	groupID   int64 // Чат групи, де натиснули кнопку опитування або прив'язали чат.
	messageID int   // Повідомлення з кнопкою, яке можна змінити; 0 — надіслати нове.
	callback  string
	text      string
	args      []string
	photo     string // Найбільший розмір надісланого фото.
	album     string
	sentID    int       // Номер повідомлення студента.
	written   time.Time // Коли написано текст; для пересланого — час першого допису.
	student   students.Student
	answered  bool
}

// Handle обробляє оновлення рівно один раз, навіть якщо Telegram надіслав його повторно.
func (b *Bot) Handle(ctx context.Context, update *models.Update) error {
	r := newRequest(update)
	if r == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, requestLimit)
	defer cancel()
	claimed, err := b.Base.ClaimUpdate(ctx, update.ID)
	if err != nil {
		return err
	}
	if claimed == 0 {
		return nil
	}
	if err := b.route(ctx, r); err != nil {
		b.fail(context.WithoutCancel(ctx), r, err)
	}
	b.answer(ctx, r, "", false)
	return nil
}

// newRequest приймає приватні чати, а з групи — лише голос в опитуванні та прив'язку чату:
// решта екранів показала б особисті дані всім.
func newRequest(update *models.Update) *request {
	if message := update.Message; message != nil && message.From != nil && message.Chat.Type != models.ChatTypePrivate {
		if command, _, _ := strings.Cut(message.Text, "@"); command != "/link_group" {
			return nil
		}
		return &request{chatID: message.From.ID, groupID: message.Chat.ID}
	}
	if message := update.Message; message != nil && message.From != nil && message.Chat.Type == models.ChatTypePrivate {
		text := message.Text
		if text == "" {
			text = message.Caption
		}
		r := &request{chatID: message.From.ID, text: strings.TrimSpace(text), album: message.MediaGroupID, sentID: message.ID, written: writtenAt(message)}
		if count := len(message.Photo); count > 0 {
			r.photo = message.Photo[count-1].FileID
		}
		return r
	}
	if query := update.CallbackQuery; query != nil {
		r := &request{chatID: query.From.ID, callback: query.ID, args: strings.Split(query.Data, ":")}
		if message := query.Message.Message; message != nil {
			if message.Chat.Type != models.ChatTypePrivate {
				if r.args[0] != "v" {
					return nil
				}
				r.groupID = message.Chat.ID
			}
			r.messageID = message.ID
		}
		return r
	}
	return nil
}

func writtenAt(message *models.Message) time.Time {
	date := message.Date
	if origin := message.ForwardOrigin; origin != nil {
		switch {
		case origin.MessageOriginUser != nil:
			date = origin.MessageOriginUser.Date
		case origin.MessageOriginHiddenUser != nil:
			date = origin.MessageOriginHiddenUser.Date
		case origin.MessageOriginChat != nil:
			date = origin.MessageOriginChat.Date
		case origin.MessageOriginChannel != nil:
			date = origin.MessageOriginChannel.Date
		}
	}
	return time.Unix(int64(date), 0)
}

// fail пояснює помилку студенту. Внутрішні подробиці лишаються в журналі.
func (b *Bot) fail(ctx context.Context, r *request, err error) {
	text := genericFailed
	var expected *apperr.Error
	if errors.As(err, &expected) {
		text = expected.Message
	} else {
		slog.ErrorContext(ctx, "bot action failed", "error", b.clean(err))
	}
	if r.callback != "" && !r.answered {
		b.answer(ctx, r, "⚠️ "+text, true)
		return
	}
	if err := b.send(ctx, r.chatID, "⚠️ "+escape(text), nil); err != nil {
		slog.WarnContext(ctx, "error message was not delivered", "error", b.clean(err))
	}
}

// answer гасить індикатор завантаження на кнопці. На одне натискання можна відповісти лише раз.
func (b *Bot) answer(ctx context.Context, r *request, text string, alert bool) {
	if r.callback == "" || r.answered {
		return
	}
	r.answered = true
	if runes := []rune(text); len(runes) > alertLimit {
		text = string(runes[:alertLimit]) + "…"
	}
	_, err := b.api.AnswerCallbackQuery(ctx, &telegram.AnswerCallbackQueryParams{CallbackQueryID: r.callback, Text: text, ShowAlert: alert})
	if err != nil {
		slog.DebugContext(ctx, "callback was not answered", "error", b.clean(err))
	}
}

type (
	Button  = notifications.Button
	buttons = [][]Button
)

// show змінює екран на місці, щоб не засмічувати чат, а якщо це неможливо — надсилає новий.
func (b *Bot) show(ctx context.Context, r *request, text string, rows buttons) error {
	chat := r.chatID
	if r.groupID != 0 {
		chat = r.groupID
	}
	if r.messageID != 0 {
		_, err := b.api.EditMessageText(ctx, &telegram.EditMessageTextParams{
			ChatID: chat, MessageID: r.messageID, Text: text, ParseMode: models.ParseModeHTML, ReplyMarkup: b.inline(rows),
		})
		if err == nil || strings.Contains(err.Error(), "message is not modified") {
			return nil
		}
		if !errors.Is(err, telegram.ErrorBadRequest) {
			return err
		}
	}
	return b.send(ctx, chat, text, b.inline(rows))
}

func (b *Bot) send(ctx context.Context, chatID int64, text string, markup models.ReplyMarkup) error {
	_, err := b.api.SendMessage(ctx, &telegram.SendMessageParams{ChatID: chatID, Text: text, ParseMode: models.ParseModeHTML, ReplyMarkup: markup})
	return err
}

// Send реалізує notifications.Sender.
func (b *Bot) Send(ctx context.Context, message notifications.Message) error {
	var markup models.ReplyMarkup
	if len(message.Buttons) > 0 {
		markup = b.inline(message.Buttons)
	}
	err := b.send(ctx, message.TelegramID, message.Body, markup)
	var wait *telegram.TooManyRequestsError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &wait):
		return notifications.Delay{After: time.Duration(wait.RetryAfter) * time.Second}
	case errors.Is(err, telegram.ErrorForbidden), errors.Is(err, telegram.ErrorBadRequest):
		return fmt.Errorf("%w: %w", notifications.ErrUnreachable, b.clean(err))
	default:
		return b.clean(err)
	}
}

func (b *Bot) inline(rows buttons) *models.InlineKeyboardMarkup {
	keyboard := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{}}
	for _, row := range rows {
		var line []models.InlineKeyboardButton
		for _, item := range row {
			switch {
			case item.Data != "":
				line = append(line, models.InlineKeyboardButton{Text: item.Text, CallbackData: item.Data})
			case b.MiniAppURL != "":
				line = append(line, models.InlineKeyboardButton{Text: item.Text, WebApp: &models.WebAppInfo{URL: b.MiniAppURL + item.App}})
			}
		}
		if len(line) > 0 {
			keyboard.InlineKeyboard = append(keyboard.InlineKeyboard, line)
		}
	}
	return keyboard
}
