package students

import (
	"context"
	"fmt"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
)

// Roles — посади студентів. Права в усіх координаторів однакові, власника визначає лише OWNER_ID.
var Roles = map[string]string{"headman": "Староста", "deputy": "Заступник старости", "organizer": "Профорг"}

// Owner — Telegram ID власника з конфігурації.
func (s *Service) Owner() int64 { return s.ownerID }

func (s *Service) IsOwner(telegramID int64) bool { return s.ownerID > 0 && telegramID == s.ownerID }

func roleTitle(role *string, owner bool) string {
	name := ""
	if role != nil {
		name = Roles[*role]
	}
	switch {
	case owner && name != "":
		return name + ", власник"
	case owner:
		return "Власник"
	case name != "":
		return name
	default:
		return "Координатор"
	}
}

// RequireAdmin дозволяє дію старості, іншим координаторам і власнику.
func (s Student) RequireAdmin() error {
	if s.Admin {
		return nil
	}
	return apperr.New(apperr.Forbidden, "Ця дія доступна лише координатору групи.")
}

func (s Student) RequireOwner() error {
	if s.Owner {
		return nil
	}
	return apperr.New(apperr.Forbidden, "Ця дія доступна лише власнику бота.")
}

// checkRestriction пояснює заборону. Помилковий запис у базі не позбавляє доступу власника.
func (s *Service) checkRestriction(ctx context.Context, q *db.Queries, user db.User) error {
	if !user.IsBlocked || s.IsOwner(user.TelegramID) {
		return nil
	}
	if user.BannedUntil == nil {
		return blocked("Вас заблоковано. Зверніться до старости.")
	}
	until, err := parseBan(*user.BannedUntil)
	if err != nil {
		return blocked("Вас заблоковано. Зверніться до старости.")
	}
	if !until.After(s.now()) {
		return q.ExpireBan(ctx, db.ExpireBanParams{ID: user.ID, BannedUntil: *user.BannedUntil})
	}
	return blocked(fmt.Sprintf("Доступ обмежено до %s (за Києвом). Після цього він відновиться автоматично.",
		until.In(s.location).Format("02.01.2006 15:04")))
}

func blocked(message string) error { return apperr.WithCode(apperr.Forbidden, "blocked", message) }

// Попередня версія зберігала час у форматі ISO, інколи без часового поясу (тоді це UTC).
func parseBan(raw string) (time.Time, error) {
	if until, err := time.Parse(time.RFC3339, raw); err == nil {
		return until, nil
	}
	return time.Parse("2006-01-02T15:04:05", raw)
}

// EnsureOwner під час запуску створює перших координаторів і повертає власнику помилково втрачений доступ.
func (s *Service) EnsureOwner(ctx context.Context, initial []int64) error {
	return s.base.Tx(ctx, func(q *db.Queries) error {
		if err := q.InsertInitialAdmins(ctx, initial); err != nil || s.ownerID == 0 {
			return err
		}
		restored, err := q.InsertAdmin(ctx, db.InsertAdminParams{TelegramID: s.ownerID})
		if err != nil {
			return err
		}
		unblocked, err := q.UnblockOwner(ctx, s.ownerID)
		if err != nil || restored+unblocked == 0 {
			return err
		}
		return Audit(ctx, q, s.ownerID, "restore_owner", fmt.Sprintf("admin=%d, unblocked=%d", restored, unblocked))
	})
}

// Audit записує важливу дію в тій самій транзакції, що й сама зміна.
func Audit(ctx context.Context, q *db.Queries, actor int64, action, details string) error {
	return q.LogAction(ctx, db.LogActionParams{AdminTelegramID: actor, Action: action, Details: details})
}

// Coordinator — адміністратор групи для екрана власника.
type Coordinator struct {
	TelegramID int64
	Name       string
	Role       string
	Title      string
	Owner      bool
}

func (s *Service) Coordinators(ctx context.Context) ([]Coordinator, error) {
	rows, err := s.base.ListAdmins(ctx)
	result := make([]Coordinator, 0, len(rows))
	for _, row := range rows {
		item := Coordinator{TelegramID: row.TelegramID, Owner: s.IsOwner(row.TelegramID)}
		if row.FullName != nil {
			item.Name = *row.FullName
		}
		if row.Role != nil {
			item.Role = *row.Role
		}
		item.Title = roleTitle(row.Role, item.Owner)
		result = append(result, item)
	}
	return result, err
}

// SetCoordinator надає чи забирає права. Власника позбавити прав не можна.
func (s *Service) SetCoordinator(ctx context.Context, actor Student, userID int32, enabled bool, role string) error {
	if err := actor.RequireOwner(); err != nil {
		return err
	}
	if _, known := Roles[role]; role != "" && !known {
		return apperr.New(apperr.Invalid, "Невідома роль. Оновіть список.")
	}
	return s.base.Tx(ctx, func(q *db.Queries) error {
		target, err := q.LockUser(ctx, userID)
		if database.Missing(err) {
			return apperr.New(apperr.NotFound, "Студента не знайдено.")
		}
		if err != nil {
			return err
		}
		if !enabled {
			if s.IsOwner(target.TelegramID) {
				return apperr.New(apperr.Forbidden, "Не можна забрати права у власника бота.")
			}
			if _, err := q.DeleteAdmin(ctx, target.TelegramID); err != nil {
				return err
			}
			return Audit(ctx, q, actor.TelegramID, "remove_admin", fmt.Sprint(target.TelegramID))
		}
		if target.TelegramID < 0 {
			return apperr.New(apperr.Invalid, "Студент ще не зареєструвався в боті.")
		}
		if _, err := q.InsertAdmin(ctx, db.InsertAdminParams{TelegramID: target.TelegramID, AddedBy: &actor.TelegramID}); err != nil {
			return err
		}
		change := db.SetAdminRoleParams{TelegramID: target.TelegramID}
		if role != "" {
			change.Role = &role
		}
		if _, err := q.SetAdminRole(ctx, change); err != nil {
			return err
		}
		return Audit(ctx, q, actor.TelegramID, "set_admin_role", fmt.Sprintf("%d: %s", target.TelegramID, role))
	})
}
