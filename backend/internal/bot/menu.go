package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/recognition"
)

// Кроки, на яких бот чекає на текст.
const (
	stepRegister = "register"
	stepRename   = "rename"
	stepReport   = "report"
)

var commands = []struct{ name, text string }{
	{"start", "Почати або повернутися на головну"},
	{"menu", "Головне меню"},
	{"queue", "Мої та всі черги"},
	{"grades", "Мої оцінки"},
	{"labs", "Мої лабораторні"},
	{"today", "Розклад на сьогодні"},
	{"tomorrow", "Розклад на завтра"},
	{"week", "Розклад на тиждень"},
	{"remaining", "Скільки пар лишилося"},
	{"polls", "Опитування групи"},
	{"group", "Моя група"},
	{"profile", "Профіль і підгрупа"},
	{"app", "Відкрити Mini App"},
	{"help", "Як користуватися ботом"},
	{"bug", "Повідомити про помилку"},
	{"cancel", "Скасувати поточну дію"},
}

// Кнопки головного меню та їхні команди. Написи старих клавіатур теж працюють.
var menu = [][]string{
	{"📋 Електронна черга", "📓 Мої оцінки"},
	{"🧪 Мої лабораторні", "👥 Моя група"},
	{"📅 Розклад", "👤 Мій профіль"},
	{"📱 Відкрити Mini App", "❓ Допомога"},
}

var menuCommands = map[string]string{
	"📋 Електронна черга": "queue", "📓 Мої оцінки": "grades", "🧪 Мої лабораторні": "labs", "👥 Моя група": "group",
	"📅 Розклад": "today", "👤 Мій профіль": "profile", "📱 Відкрити Mini App": "app", "❓ Допомога": "help",
	"📋 Черги": "queue", "👤 Профіль": "profile", "📱 Мініапка": "app", "❓ Довідка": "help", "🐞 Повідомити про баг": "bug",
	"🏠 Меню": "menu", "⬅️ Назад": "menu", "✖️ Скасувати": "cancel", "🛡 Адмінка": "admin",
}

type handler func(ctx context.Context, r *request) error

func (b *Bot) command(name string) handler {
	return map[string]handler{
		"start": b.home, "menu": b.home, "cancel": b.home, "queue": b.queueList, "queues": b.queueList, "grades": b.grades, "labs": b.labs,
		"today": b.today, "tomorrow": b.tomorrow, "week": b.week, "remaining": b.remaining, "polls": b.pollList, "group": b.group, "profile": b.profile, "subgroup": b.askSubgroup,
		"app": b.openApp, "help": b.help, "bug": b.askReport, "admin": b.openAdmin,
	}[name]
}

// action знаходить обробник кнопки за першою частиною її даних.
func (b *Bot) action(name string) handler {
	return map[string]handler{
		"menu": b.home, "ql": b.queueList, "q": b.queueCard, "qn": b.newQueue, "qj": b.join, "qv": b.pickPlace, "qp": b.pickLabs, "qm": b.pickMinutes,
		"qs": b.savePlan, "qx": b.leave, "qd": b.pickPassed, "qc": b.complete, "qf": b.finish, "qw": b.wish, "qo": b.swapList,
		"so": b.offerSwap, "sa": b.acceptSwap, "sd": b.declineSwap, "qa": b.turn, "ask": b.confirm,
		"m": b.manage, "mn": b.next, "ml": b.lesson, "mt": b.state, "mr": b.restart, "me": b.managedEntry, "mc": b.manageEntry,
		"iy": b.publishImport, "in": b.rejectImport, "cp": b.decideProposal, "rp": b.reportPhoto, "sr": b.remaining, "v": b.vote, "vl": b.pollList, "vo": b.pollCard,
		"g": b.grades, "l": b.labs, "h": b.history, "s": b.week, "d": b.today, "d1": b.tomorrow,
		"p": b.profile, "pn": b.askName, "pg": b.askSubgroup, "sg": b.saveSubgroup, "ps": b.settings, "pr": b.askReport, "help": b.help,
	}[name]
}

func (b *Bot) route(ctx context.Context, r *request) error {
	if r.callback != "" {
		next := b.action(r.args[0])
		if next == nil {
			return apperr.New(apperr.NotFound, "Ця кнопка застаріла. Надішліть /start.")
		}
		if err := b.identify(ctx, r); err != nil {
			return err
		}
		return next(ctx, r)
	}

	if r.groupID != 0 {
		return b.linkGroup(ctx, r)
	}
	name := menuCommands[r.text]
	if text, ok := strings.CutPrefix(r.text, "/"); ok {
		// Команда може мати назву бота або параметр: /start@bot login.
		name, _, _ = strings.Cut(text, " ")
		name, _, _ = strings.Cut(name, "@")
	}
	err := b.identify(ctx, r)
	if apperr.CodeOf(err) == "registration_required" {
		return b.registration(ctx, r, name)
	}
	if err != nil {
		return err
	}
	if r.photo != "" && r.student.Admin {
		// Координатор теж може додати знімок до звернення.
		if dialog, err := b.Base.GetDialog(ctx, r.chatID); dialog.Step != stepReport {
			if err != nil && !database.Missing(err) {
				return err
			}
			return b.receivePhoto(ctx, r)
		}
	}
	if next := b.command(name); next != nil {
		if err := b.Base.DeleteDialog(ctx, r.chatID); err != nil {
			return err
		}
		return next(ctx, r)
	}
	return b.reply(ctx, r)
}

func (b *Bot) identify(ctx context.Context, r *request) (err error) {
	r.student, err = b.Students.Viewer(ctx, r.chatID)
	return err
}

// registration веде нового студента: ім'я, потім підгрупа.
func (b *Bot) registration(ctx context.Context, r *request, command string) error {
	dialog, err := b.Base.GetDialog(ctx, r.chatID)
	if err != nil && !database.Missing(err) {
		return err
	}
	if command != "" || dialog.Step != stepRegister {
		if err := b.ask(ctx, r.chatID, stepRegister); err != nil {
			return err
		}
		return b.send(ctx, r.chatID, "👋 <b>Вітаємо!</b> Тут можна записатися в чергу на здачу лабораторних, стежити за роботами, оцінками й розкладом.\n\n"+
			"Напишіть своє <b>прізвище та ім'я</b>:", &models.ReplyKeyboardRemove{RemoveKeyboard: true})
	}
	if r.student, err = b.Students.Register(ctx, r.chatID, r.text); err != nil {
		return err
	}
	if err := b.Base.DeleteDialog(ctx, r.chatID); err != nil {
		return err
	}
	if err := b.send(ctx, r.chatID, "✅ Вітаємо, <b>"+escape(r.student.Name)+"</b>!", keyboard()); err != nil {
		return err
	}
	if r.student.Subgroup != 0 {
		return nil
	}
	return b.askSubgroup(ctx, r)
}

func (b *Bot) ask(ctx context.Context, chatID int64, step string) error {
	return b.Base.SaveDialog(ctx, db.SaveDialogParams{TelegramID: chatID, Step: step, Data: json.RawMessage("{}")})
}

// reply приймає текст, якого бот чекав.
func (b *Bot) reply(ctx context.Context, r *request) error {
	dialog, err := b.Base.GetDialog(ctx, r.chatID)
	if err != nil && !database.Missing(err) {
		return err
	}
	var done string
	switch dialog.Step {
	case stepRename:
		name, err := b.Students.Rename(ctx, r.student, r.text)
		if err != nil {
			return err
		}
		done = "✅ Тепер ви <b>" + escape(name) + "</b>."
	case stepReport:
		if err := b.Admin.SendReport(ctx, r.student, r.text, r.photo); err != nil {
			return err
		}
		done = "✅ Дякуємо! Звернення передано координаторам. Відповідь прийде в цей чат."
	default:
		if r.student.Admin && recognition.IsNotice(r.text) {
			return b.Imports.AddNotice(ctx, r.student, r.sentID, r.text, r.written)
		}
		return b.send(ctx, r.chatID, "🤔 Не впізнав цю команду. Оберіть розділ у меню внизу або надішліть /help.", keyboard())
	}
	if err := b.Base.DeleteDialog(ctx, r.chatID); err != nil {
		return err
	}
	return b.send(ctx, r.chatID, done, keyboard())
}

func keyboard() *models.ReplyKeyboardMarkup {
	markup := &models.ReplyKeyboardMarkup{ResizeKeyboard: true, IsPersistent: true}
	for _, row := range menu {
		var line []models.KeyboardButton
		for _, text := range row {
			line = append(line, models.KeyboardButton{Text: text})
		}
		markup.Keyboard = append(markup.Keyboard, line)
	}
	return markup
}

func (b *Bot) home(ctx context.Context, r *request) error {
	return b.send(ctx, r.chatID, "🏠 <b>Головне меню</b>\nОберіть розділ на клавіатурі внизу.", keyboard())
}

func (b *Bot) openApp(ctx context.Context, r *request) error {
	if b.MiniAppURL == "" {
		return apperr.New(apperr.Unavailable, "Mini App ще не опубліковано. Усі дії з чергами доступні в боті.")
	}
	return b.show(ctx, r, "📱 <b>Mini App</b>\nЧерги, журнал і профіль на одному екрані.", buttons{{app("📱 Відкрити", "")}})
}

func (b *Bot) openAdmin(ctx context.Context, r *request) error {
	if err := r.student.RequireAdmin(); err != nil {
		return err
	}
	return b.show(ctx, r, "🛡 <b>Керування</b>\nВиклик студентів — у картці черги. Студенти, предмети, лабораторні, звернення й опитування — у Mini App.\n\nФото таблиці замін або текст «Завтра 4 пара за розкладом 1 пари вівторка» надішліть просто в цей чат.",
		buttons{{button("📋 Черги", "ql")}, {app("🛡 Відкрити керування", "admin")}})
}

func (b *Bot) help(ctx context.Context, r *request) error {
	return b.show(ctx, r, "❓ <b>Як користуватися</b>\n\n"+
		"<b>Записатися.</b> «📋 Електронна черга» → предмет → «➕ Записатися». Одне натискання додає наступну нездану роботу; «🧪 Обрати роботи» дає змінити вибір і час.\n\n"+
		"<b>Під час здачі.</b> Бот запитає, чи ви на місці, і покличе, коли настане черга. Запізнення не забирає місце. Після здачі натисніть «✅ Здав(-ла)».\n\n"+
		"<b>Обмін.</b> У картці черги «🔁 Обмін»: запропонуйте місце одногрупнику або позначте, що хочете вище чи нижче.\n\n"+
		"<b>Оцінки.</b> «📓 Мої оцінки» бачите лише ви. Додавати їх зручно в Mini App.\n\n"+
		"Щось не працює? /bug", buttons{{button("🐞 Повідомити про помилку", "pr")}})
}

// Допоміжні функції екранів.

func button(text string, data ...any) notifications.Button {
	parts := make([]string, len(data))
	for i, part := range data {
		parts[i] = fmt.Sprint(part)
	}
	return notifications.Button{Text: text, Data: strings.Join(parts, ":")}
}

func app(text, path string) notifications.Button { return notifications.Button{Text: text, App: path} }

func escape(text string) string { return html.EscapeString(text) }

func (r *request) arg(index int) string {
	if index < len(r.args) {
		return r.args[index]
	}
	return ""
}

// id читає число з даних кнопки. Пошкоджене значення стає нулем, і сервіс відповість «не знайдено».
func (r *request) id(index int) int32 {
	number, err := strconv.ParseInt(r.arg(index), 10, 32)
	if err != nil {
		return 0
	}
	return int32(number)
}
