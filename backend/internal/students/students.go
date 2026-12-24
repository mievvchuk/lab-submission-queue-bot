// Package students відповідає за реєстрацію, склад групи, обмеження доступу та дозволи.
package students

import (
	"context"
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
)

// CodeRegistration підказує Mini App показати форму реєстрації.
const CodeRegistration = "registration_required"

type Service struct {
	base     *database.DB
	ownerID  int64
	location *time.Location
	now      func() time.Time
}

func NewService(base *database.DB, ownerID int64, location *time.Location) *Service {
	return &Service{base: base, ownerID: ownerID, location: location, now: time.Now}
}

// Student — перевірений користувач разом із його дозволами.
type Student struct {
	ID         int32
	TelegramID int64
	Name       string
	Subgroup   int // 0 — ще не обрано.
	Admin      bool
	Owner      bool
	Title      string // Посада в групі для показу; на права не впливає.
	Settings   Settings
}

// Settings — необов'язкові сповіщення.
type Settings struct {
	Schedule bool
	Swaps    bool
	Labs     bool
}

// Viewer перевіряє доступ користувача. Його викликають на початку кожної дії бота та API.
func (s *Service) Viewer(ctx context.Context, telegramID int64) (Student, error) {
	row, err := s.base.GetViewer(ctx, telegramID)
	if database.Missing(err) {
		return Student{}, registrationRequired()
	}
	if err != nil {
		return Student{}, err
	}
	if err := s.checkRestriction(ctx, s.base.Queries, row.User); err != nil {
		return Student{}, err
	}
	if row.User.DeletedAt != nil {
		return Student{}, registrationRequired()
	}
	student := s.student(row.User)
	student.Admin = row.IsAdmin || student.Owner
	if student.Admin {
		student.Title = roleTitle(row.Role, student.Owner)
	}
	if row.Maintenance && !student.Admin {
		return Student{}, maintenance(ctx, s.base.Queries)
	}
	return student, nil
}

func (s *Service) student(user db.User) Student {
	student := Student{
		ID: user.ID, TelegramID: user.TelegramID, Name: user.FullName, Owner: s.IsOwner(user.TelegramID),
		Settings: Settings{Schedule: user.NotifySchedule, Swaps: user.NotifySwaps, Labs: user.NotifyLabs},
	}
	if user.Subgroup != nil {
		student.Subgroup = int(*user.Subgroup)
	}
	return student
}

func registrationRequired() error {
	return apperr.WithCode(apperr.Forbidden, CodeRegistration, "Спочатку зареєструйтесь: /start")
}

func maintenance(ctx context.Context, q *db.Queries) error {
	until, err := q.GetState(ctx, "maintenance_end_time")
	if err != nil && !database.Missing(err) {
		return err
	}
	if until != "" {
		until = " Орієнтовно до " + until + "."
	}
	return apperr.WithCode(apperr.Unavailable, "maintenance", "Тривають технічні роботи."+until+" Ваші місця в чергах збережено.")
}

var namePart = regexp.MustCompile(`^\p{L}+(?:['’ʼ\-]\p{L}+)*$`)

// CleanName очікує рівно два слова: прізвище та ім'я.
func CleanName(text string) (string, error) {
	words := strings.Fields(text)
	if len(words) != 2 {
		return "", apperr.New(apperr.Invalid, "Введіть прізвище та ім'я двома словами, наприклад: Петренко Іван")
	}
	for i, word := range words {
		if length := utf8.RuneCountInString(word); length < 2 || length > 30 || !namePart.MatchString(word) {
			return "", apperr.New(apperr.Invalid, "Допустимі лише літери (2–30 символів у слові), без цифр і символів.")
		}
		first, size := utf8.DecodeRuneInString(word)
		words[i] = string(unicode.ToUpper(first)) + word[size:]
	}
	return strings.Join(words, " "), nil
}

// Register додає студента або прив'язує Telegram до запису, який раніше створив координатор.
func (s *Service) Register(ctx context.Context, telegramID int64, fullName string) (Student, error) {
	name, err := CleanName(fullName)
	if err != nil {
		return Student{}, err
	}
	var user db.User
	err = s.base.Tx(ctx, func(q *db.Queries) error {
		if err := q.LockRoster(ctx); err != nil {
			return err
		}
		if user, err = s.register(ctx, q, telegramID, name); err != nil {
			return err
		}
		return s.announce(ctx, q, user)
	})
	if err != nil {
		return Student{}, err
	}
	return s.Viewer(ctx, user.TelegramID)
}

// announce повідомляє координаторів: вони можуть помітити чужу людину або помилку в імені.
func (s *Service) announce(ctx context.Context, q *db.Queries, user db.User) error {
	admins, err := q.ListAdmins(ctx)
	if err != nil {
		return err
	}
	for _, admin := range admins {
		if admin.TelegramID == user.TelegramID {
			continue
		}
		err := notifications.Queue(ctx, q, notifications.Message{
			TelegramID: admin.TelegramID, Key: fmt.Sprintf("registered:%d:%d", user.ID, admin.TelegramID),
			Body: "🆕 Новий студент: <b>" + html.EscapeString(user.FullName) + "</b>",
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) register(ctx context.Context, q *db.Queries, telegramID int64, name string) (db.User, error) {
	if active, err := maintenanceActive(ctx, q); err != nil || active && !s.IsOwner(telegramID) {
		return db.User{}, orDefault(err, maintenance(ctx, q))
	}
	previous, err := q.GetUserAny(ctx, telegramID)
	known := err == nil
	if err != nil && !database.Missing(err) {
		return db.User{}, err
	}
	if known {
		if err := s.checkRestriction(ctx, q, previous); err != nil {
			return db.User{}, err
		}
		if previous.DeletedAt == nil {
			return db.User{}, apperr.New(apperr.Conflict, "Ви вже зареєстровані.")
		}
	}

	sameName, err := q.FindUserByName(ctx, db.FindUserByNameParams{FullName: name})
	if err != nil && !database.Missing(err) {
		return db.User{}, err
	}
	taken := err == nil
	switch {
	case taken && (sameName.TelegramID > 0 || known):
		return db.User{}, apperr.New(apperr.Conflict, "Студент із таким ім'ям уже є у списку. Якщо це помилка, зверніться до старости.")
	case taken:
		if err := s.checkRestriction(ctx, q, sameName); err != nil {
			return db.User{}, err
		}
		return q.LinkTelegram(ctx, db.LinkTelegramParams{ID: sameName.ID, TelegramID: telegramID})
	case known:
		return q.RestoreUser(ctx, db.RestoreUserParams{ID: previous.ID, FullName: name})
	default:
		return q.InsertUser(ctx, db.InsertUserParams{TelegramID: telegramID, FullName: name})
	}
}

// Rename дозволяє студенту виправити власне ім'я.
func (s *Service) Rename(ctx context.Context, student Student, fullName string) (string, error) {
	name, err := CleanName(fullName)
	if err != nil {
		return "", err
	}
	err = s.base.Tx(ctx, func(q *db.Queries) error { return RenameUser(ctx, q, student.ID, name) })
	return name, err
}

// RenameUser перевіряє унікальність уже очищеного імені. Права перевіряє викликач.
func RenameUser(ctx context.Context, q *db.Queries, userID int32, name string) error {
	if err := q.LockRoster(ctx); err != nil {
		return err
	}
	_, err := q.FindUserByName(ctx, db.FindUserByNameParams{FullName: name, ExceptID: userID})
	if err == nil {
		return apperr.New(apperr.Conflict, "Студент із таким ім'ям уже є у списку.")
	}
	if !database.Missing(err) {
		return err
	}
	_, err = q.RenameUser(ctx, db.RenameUserParams{ID: userID, FullName: name})
	if database.Missing(err) {
		return apperr.New(apperr.NotFound, "Студента не знайдено.")
	}
	return err
}

func (s *Service) SetSubgroup(ctx context.Context, student Student, subgroup int) error {
	if subgroup != 1 && subgroup != 2 {
		return apperr.New(apperr.Invalid, "Оберіть підгрупу 1 або 2.")
	}
	_, err := s.base.SetSubgroup(ctx, db.SetSubgroupParams{Subgroup: int32(subgroup), TelegramID: student.TelegramID})
	return err
}

// SettingsChange містить лише ті налаштування, які змінює студент.
type SettingsChange struct {
	Schedule, Swaps, Labs *bool
}

func (s *Service) ChangeSettings(ctx context.Context, student Student, change SettingsChange) (Settings, error) {
	if change == (SettingsChange{}) {
		return Settings{}, apperr.New(apperr.Invalid, "Немає змін для збереження.")
	}
	user, err := s.base.SetPreferences(ctx, db.SetPreferencesParams{
		TelegramID: student.TelegramID, NotifySchedule: change.Schedule, NotifySwaps: change.Swaps, NotifyLabs: change.Labs,
	})
	return s.student(user).Settings, err
}

func maintenanceActive(ctx context.Context, q *db.Queries) (bool, error) {
	value, err := q.GetState(ctx, "maintenance_mode")
	if database.Missing(err) {
		return false, nil
	}
	return value == "1", err
}

func orDefault(err, fallback error) error {
	if err != nil {
		return err
	}
	return fallback
}
