// Package admin — дії координатора поза чергами: склад групи, обмеження, лабораторні, звернення.
// Приватні оцінки студентів тут недоступні.
package admin

import (
	"context"
	"fmt"
	"html"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/queue"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const (
	maxBanDays     = 36500
	maxReport      = 2000
	reportsPerHour = 5
	logSize        = 100
)

type Service struct {
	base     *database.DB
	students *students.Service
	queues   *queue.Service
	catalog  *catalog.Store
	now      func() time.Time
}

func NewService(base *database.DB, roster *students.Service, queues *queue.Service, store *catalog.Store) *Service {
	return &Service{base: base, students: roster, queues: queues, catalog: store, now: time.Now}
}

// Person — студент у списку координатора.
type Person struct {
	ID          int32  `json:"id"`
	Name        string `json:"name"`
	Subgroup    int    `json:"subgroup"`
	Registered  bool   `json:"registered"`
	Blocked     bool   `json:"blocked"`
	Coordinator bool   `json:"coordinator"`
	Role        string `json:"role"`
	Owner       bool   `json:"owner"`
}

func (s *Service) People(ctx context.Context, actor students.Student) ([]Person, error) {
	if err := actor.RequireAdmin(); err != nil {
		return nil, err
	}
	users, err := s.students.Roster(ctx)
	if err != nil {
		return nil, err
	}
	coordinators, err := s.students.Coordinators(ctx)
	if err != nil {
		return nil, err
	}
	roles := map[int64]students.Coordinator{}
	for _, item := range coordinators {
		roles[item.TelegramID] = item
	}
	people := make([]Person, len(users))
	for i, user := range users {
		role, coordinator := roles[user.TelegramID]
		people[i] = Person{ID: user.ID, Name: user.FullName, Registered: user.TelegramID > 0, Blocked: user.IsBlocked,
			Coordinator: coordinator, Role: role.Role, Owner: role.Owner}
		if user.Subgroup != nil {
			people[i].Subgroup = int(*user.Subgroup)
		}
	}
	return people, nil
}

// change виконує дію координатора й записує її в журнал однією транзакцією.
func (s *Service) change(ctx context.Context, actor students.Student, action, details string, act func(q *db.Queries) error) error {
	if err := actor.RequireAdmin(); err != nil {
		return err
	}
	return s.base.Tx(ctx, func(q *db.Queries) error {
		if err := act(q); err != nil {
			return err
		}
		return students.Audit(ctx, q, actor.TelegramID, action, details)
	})
}

// AddPerson додає студента, який ще не користується ботом. Він отримає цей запис під час реєстрації з тим самим ім'ям.
func (s *Service) AddPerson(ctx context.Context, actor students.Student, fullName string) error {
	name, err := students.CleanName(fullName)
	if err != nil {
		return err
	}
	return s.change(ctx, actor, "create_placeholder", "", func(q *db.Queries) error {
		if err := q.LockRoster(ctx); err != nil {
			return err
		}
		_, err := q.FindUserByName(ctx, db.FindUserByNameParams{FullName: name})
		if err == nil {
			return apperr.New(apperr.Conflict, "Студент із таким ім'ям уже є у списку.")
		}
		if !database.Missing(err) {
			return err
		}
		_, err = q.InsertPlaceholder(ctx, name)
		return err
	})
}

func (s *Service) RenamePerson(ctx context.Context, actor students.Student, userID int32, fullName string) error {
	name, err := students.CleanName(fullName)
	if err != nil {
		return err
	}
	return s.change(ctx, actor, "rename_user", fmt.Sprint(userID), func(q *db.Queries) error {
		return students.RenameUser(ctx, q, userID, name)
	})
}

// target перевіряє, що дія спрямована не проти координатора чи власника.
func (s *Service) target(ctx context.Context, q *db.Queries, userID int32) (db.User, error) {
	user, err := q.LockUser(ctx, userID)
	if database.Missing(err) {
		return user, apperr.New(apperr.NotFound, "Студента не знайдено.")
	}
	if err != nil {
		return user, err
	}
	coordinator, err := q.IsAdmin(ctx, user.TelegramID)
	if err == nil && (coordinator || s.students.IsOwner(user.TelegramID)) {
		err = apperr.New(apperr.Conflict, "Спершу власник має забрати в цього студента права координатора.")
	}
	return user, err
}

// Ban обмежує доступ на кількість днів (0 — безстроково) і звільняє місця студента в чергах.
func (s *Service) Ban(ctx context.Context, actor students.Student, userID int32, days int) error {
	if days < 0 || days > maxBanDays {
		return apperr.New(apperr.Invalid, "Введіть кількість днів від 1 до %d або 0 для безстрокового обмеження.", maxBanDays)
	}
	err := s.change(ctx, actor, "block_user", fmt.Sprintf("user=%d, days=%d", userID, days), func(q *db.Queries) error {
		user, err := s.target(ctx, q, userID)
		if err != nil {
			return err
		}
		block := db.BlockUserParams{ID: user.ID}
		if days > 0 {
			until := s.now().UTC().AddDate(0, 0, days).Format("2006-01-02T15:04:05-07:00")
			block.BannedUntil = &until
		}
		if err := q.BlockUser(ctx, block); err != nil {
			return err
		}
		return q.DeleteUserSessions(ctx, user.TelegramID)
	})
	if err != nil {
		return err
	}
	return s.queues.RemoveUser(ctx, actor, userID)
}

func (s *Service) Unban(ctx context.Context, actor students.Student, userID int32) error {
	return s.change(ctx, actor, "unblock_user", fmt.Sprint(userID), func(q *db.Queries) error {
		_, err := q.UnblockUser(ctx, userID)
		return err
	})
}

// DeletePerson прибирає студента зі списку. Історія та оцінки зберігаються до повторної реєстрації.
func (s *Service) DeletePerson(ctx context.Context, actor students.Student, userID int32) error {
	return s.change(ctx, actor, "delete_user", fmt.Sprint(userID), func(q *db.Queries) error {
		user, err := s.target(ctx, q, userID)
		if err != nil {
			return err
		}
		entries, err := q.ListActiveEntriesOfUser(ctx, user.ID)
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			return apperr.New(apperr.Conflict, "Студент записаний у чергу. Спершу вилучіть його звідти.")
		}
		if err := q.DeleteUserSessions(ctx, user.TelegramID); err != nil {
			return err
		}
		return q.DeleteUser(ctx, user.ID)
	})
}

// SaveLab додає або змінює лабораторну предмета.
func (s *Service) SaveLab(ctx context.Context, actor students.Student, subjectID int32, lab catalog.Lab) error {
	return s.changeLab(ctx, actor, "save_lab", subjectID, lab.Number, func(q *db.Queries, current *catalog.Catalog) error {
		lab.Title = strings.TrimSpace(lab.Title)
		return catalog.SaveLab(ctx, q, current, subjectID, lab)
	})
}

func (s *Service) DeleteLab(ctx context.Context, actor students.Student, subjectID int32, number int) error {
	return s.changeLab(ctx, actor, "delete_lab", subjectID, number, func(q *db.Queries, _ *catalog.Catalog) error {
		deleted, err := q.DeleteLab(ctx, db.DeleteLabParams{SubjectID: subjectID, Number: int32(number)})
		if err == nil && deleted == 0 {
			err = apperr.New(apperr.NotFound, "Лабораторну не знайдено.")
		}
		return err
	})
}

func (s *Service) changeLab(ctx context.Context, actor students.Student, action string, subjectID int32, number int, act func(*db.Queries, *catalog.Catalog) error) error {
	current, err := s.catalog.Get(ctx)
	if err != nil {
		return err
	}
	err = s.change(ctx, actor, action, fmt.Sprintf("%d: %d", subjectID, number), func(q *db.Queries) error { return act(q, current) })
	s.catalog.Invalidate()
	return err
}

// Maintenance закриває доступ студентам на час технічних робіт. Місця в чергах зберігаються.
func (s *Service) Maintenance(ctx context.Context, actor students.Student, enabled bool) error {
	if err := actor.RequireOwner(); err != nil {
		return err
	}
	value := "0"
	if enabled {
		value = "1"
	}
	return s.change(ctx, actor, "maintenance", value, func(q *db.Queries) error {
		return q.SetState(ctx, db.SetStateParams{Key: "maintenance_mode", Value: value})
	})
}

// Event — запис журналу дій.
type Event struct {
	ID      int32     `json:"id"`
	Actor   string    `json:"actor"`
	Action  string    `json:"action"`
	Details string    `json:"details"`
	At      time.Time `json:"at"`
}

func (s *Service) Log(ctx context.Context, actor students.Student) ([]Event, error) {
	if err := actor.RequireAdmin(); err != nil {
		return nil, err
	}
	rows, err := s.base.ListAdminLog(ctx, logSize)
	if err != nil {
		return nil, err
	}
	users, err := s.base.ListUsers(ctx)
	names := map[int64]string{}
	for _, user := range users {
		names[user.TelegramID] = user.FullName
	}
	events := make([]Event, len(rows))
	for i, row := range rows {
		events[i] = Event{ID: row.ID, Actor: names[row.AdminTelegramID], Action: row.Action, Details: row.Details, At: row.CreatedAt}
	}
	return events, err
}

// Report — звернення студента про помилку.
type Report struct {
	ID   int32     `json:"id"`
	Name string    `json:"name"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// SendReport зберігає звернення та повідомляє координаторів.
func (s *Service) SendReport(ctx context.Context, student students.Student, text string) error {
	text = strings.TrimSpace(text)
	if length := utf8.RuneCountInString(text); length < 5 || length > maxReport {
		return apperr.New(apperr.Invalid, "Опишіть проблему: від 5 до %d символів.", maxReport)
	}
	return s.base.Tx(ctx, func(q *db.Queries) error {
		recent, err := q.CountRecentBugs(ctx, student.TelegramID)
		if err != nil {
			return err
		}
		if recent >= reportsPerHour {
			return apperr.New(apperr.Conflict, "Ви вже надіслали кілька звернень. Спробуйте пізніше.")
		}
		report, err := q.InsertBug(ctx, db.InsertBugParams{UserTelegramID: student.TelegramID, UserName: student.Name, Text: text})
		if err != nil {
			return err
		}
		admins, err := q.ListAdmins(ctx)
		if err != nil {
			return err
		}
		for _, admin := range admins {
			err := notifications.Queue(ctx, q, notifications.Message{
				TelegramID: admin.TelegramID, Key: fmt.Sprintf("report:%d:%d", report.ID, admin.TelegramID),
				Body: fmt.Sprintf("🐞 <b>Звернення №%d</b> · %s\n\n%s", report.ID, html.EscapeString(student.Name), html.EscapeString(text)),
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) Reports(ctx context.Context, actor students.Student) ([]Report, error) {
	if err := actor.RequireAdmin(); err != nil {
		return nil, err
	}
	rows, err := s.base.ListBugs(ctx)
	reports := make([]Report, len(rows))
	for i, row := range rows {
		reports[i] = Report{ID: row.ID, Name: row.UserName, Text: row.Text, At: row.CreatedAt}
	}
	return reports, err
}

// CloseReport закриває звернення; непорожня відповідь надходить автору.
func (s *Service) CloseReport(ctx context.Context, actor students.Student, id int32, reply string) error {
	reply = strings.TrimSpace(reply)
	if utf8.RuneCountInString(reply) > maxReport {
		return apperr.New(apperr.Invalid, "Відповідь має містити не більше %d символів.", maxReport)
	}
	return s.change(ctx, actor, "resolve_bug", fmt.Sprint(id), func(q *db.Queries) error {
		params := db.ResolveBugParams{ID: id}
		if reply != "" {
			params.Reply = &reply
		}
		report, err := q.ResolveBug(ctx, params)
		if database.Missing(err) {
			return apperr.New(apperr.NotFound, "Звернення вже закрито.")
		}
		if err != nil || reply == "" {
			return err
		}
		return notifications.Queue(ctx, q, notifications.Message{
			TelegramID: report.UserTelegramID, Key: fmt.Sprintf("report-reply:%d", id),
			Body: fmt.Sprintf("💬 <b>Відповідь на звернення №%d</b>\n\n%s", id, html.EscapeString(reply)),
		})
	})
}
