package queue

import (
	"context"
	"fmt"
	"html"
	"slices"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const maxPlainMinutes = 240 // Для предметів без переліку лабораторних.

// Create відкриває чергу. Це може зробити будь-який студент: координатор не завжди на зв'язку.
func (s *Service) Create(ctx context.Context, student students.Student, subjectID, teacherID int32, kind string) (int32, error) {
	snapshot, err := s.catalog.Get(ctx)
	if err != nil {
		return 0, err
	}
	subject, known := snapshot.Subject(subjectID)
	teacher, assigned := subject.Teacher(teacherID)
	if !known || !assigned {
		return 0, apperr.New(apperr.NotFound, "Такого предмета або викладача немає в переліку.")
	}
	if subject.Archived {
		return 0, apperr.New(apperr.Conflict, "Предмет «%s» в архіві: нові черги для нього не створюють.", subject.Name)
	}
	if snapshot.IsCoursework(subjectID) {
		kind = catalog.Consultation
	}
	if kind != catalog.Lesson && kind != catalog.Consultation {
		return 0, apperr.New(apperr.Invalid, "Оберіть чергу на пару або на консультацію.")
	}
	if !student.Admin {
		if err := checkSubgroup(snapshot, subjectID, teacherID, student.Subgroup); err != nil {
			return 0, err
		}
	}
	var session db.QueueSession
	err = s.base.Tx(ctx, func(q *db.Queries) error {
		session, err = q.InsertSession(ctx, db.InsertSessionParams{SubjectID: subjectID, TeacherID: teacherID, QueueType: kind})
		if database.Missing(err) {
			return apperr.New(apperr.Conflict, "Така черга вже є. Знайдіть її у списку та запишіться.")
		}
		if err != nil {
			return err
		}
		if err := students.Audit(ctx, q, student.TelegramID, "create_session", fmt.Sprint(session.ID)); err != nil {
			return err
		}
		admins, err := q.ListAdmins(ctx)
		if err != nil {
			return err
		}
		for _, admin := range admins {
			if admin.TelegramID == student.TelegramID {
				continue
			}
			err := notifications.Queue(ctx, q, notifications.Message{
				TelegramID: admin.TelegramID, Key: fmt.Sprintf("created:%d:%d", session.ID, admin.TelegramID),
				Body: fmt.Sprintf("📢 <b>Відкрито нову чергу</b>\n\n%s\nСтворив(-ла): %s",
					title(subject.Name, teacher.Name, kind), html.EscapeString(student.Name)),
				Buttons: openButton(session.ID),
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		s.changed(session.ID)
	}
	return session.ID, err
}

// Plan — що студент здаватиме. Position 0 означає «в кінець черги».
type Plan struct {
	Labs     []int
	Minutes  int
	Position int
}

// Join записує студента. Унікальний індекс у базі гарантує один активний запис навіть за одночасних натискань.
func (s *Service) Join(ctx context.Context, student students.Student, queueID int32, plan Plan) error {
	return s.update(ctx, queueID, func(c *change) error {
		if err := c.state().CanJoin(); err != nil {
			return err
		}
		if err := checkSubgroup(c.catalog, c.session.SubjectID, c.session.TeacherID, student.Subgroup); err != nil {
			return err
		}
		labs, err := c.checkPlan(plan.Labs, plan.Minutes)
		if err != nil {
			return err
		}
		id, err := c.place(ctx, student.ID, student.Name, plan.Position)
		if err != nil {
			return err
		}
		return c.savePlan(ctx, id, labs, plan.Minutes)
	})
}

// place додає студента в чергу і повертає id запису.
func (c *change) place(ctx context.Context, userID int32, name string, position int) (int32, error) {
	slots := c.slots()
	if slices.ContainsFunc(slots, func(slot Slot) bool { return slot.UserID == userID }) {
		return 0, apperr.WithCode(apperr.Conflict, "already_joined", name+" уже є в цій черзі.")
	}
	if limit := c.session.Capacity; limit != nil && Occupied(slots) >= int(*limit) {
		return 0, apperr.New(apperr.Conflict, "У черзі вже %d учасників — це її ліміт.", *limit)
	}
	if position == 0 && c.session.QueueType == catalog.Lesson &&
		c.catalog.CourseworkFirst(c.session.SubjectID, c.session.TeacherID, name, c.now) {
		return c.placeCoursework(ctx, userID, slots)
	}
	place, err := PlaceLast(slots)
	if position != 0 {
		place, err = PlaceAt(slots, position)
	}
	if err != nil {
		return 0, err
	}
	if place.ReuseID != 0 {
		entry, err := c.q.TakeVacantEntry(ctx, db.TakeVacantEntryParams{UserID: userID, ID: place.ReuseID})
		return entry.ID, err
	}
	target := int32(place.Position)
	if place.Padding > 0 {
		err := c.q.InsertVacantEntries(ctx, db.InsertVacantEntriesParams{
			SessionID: c.session.ID, First: target - int32(place.Padding), Last: target - 1})
		if err != nil {
			return 0, err
		}
	}
	entry, err := c.q.InsertEntry(ctx, db.InsertEntryParams{SessionID: c.session.ID, UserID: &userID, Position: &target})
	return entry.ID, err
}

func (c *change) placeCoursework(ctx context.Context, userID int32, slots []Slot) (int32, error) {
	if len(slots) >= MaxPosition {
		return 0, apperr.New(apperr.Conflict, "У черзі немає вільних місць.")
	}
	entry, err := c.q.InsertEntry(ctx, db.InsertEntryParams{SessionID: c.session.ID, UserID: &userID, CourseworkPriority: true})
	if err != nil {
		return 0, err
	}
	return entry.ID, c.reorder(ctx, Insert(c.ids(), CourseworkIndex(slots), entry.ID))
}

func checkSubgroup(snapshot *catalog.Catalog, subjectID, teacherID int32, own int) error {
	switch required := snapshot.Subgroup(subjectID, teacherID); {
	case required == 0 || required == own:
		return nil
	case own == 0:
		return apperr.WithCode(apperr.Forbidden, "subgroup_required", "Спочатку оберіть свою підгрупу у профілі.")
	default:
		return apperr.New(apperr.Forbidden, "Ця черга призначена для іншої підгрупи.")
	}
}

func (c *change) checkPlan(labs []int, minutes int) ([]int, error) {
	if len(c.catalog.Labs(c.session.SubjectID)) == 0 {
		if len(labs) > 0 {
			return nil, apperr.New(apperr.Invalid, "У цій черзі немає переліку лабораторних.")
		}
		if minutes != 0 && (minutes < catalog.MinMinutes || minutes > maxPlainMinutes) {
			return nil, apperr.New(apperr.Invalid, "Вкажіть від %d до %d хвилин.", catalog.MinMinutes, maxPlainMinutes)
		}
		return nil, nil
	}
	selected, err := c.catalog.SelectLabs(c.session.SubjectID, labs)
	if err != nil {
		return nil, err
	}
	return selected, c.catalog.CheckMinutes(c.session.SubjectID, selected, minutes)
}

func (c *change) savePlan(ctx context.Context, id int32, labs []int, minutes int) error {
	plan := db.SetEntryPlanParams{ID: id, LabCount: positive(len(labs)), PlannedMinutes: positive(minutes)}
	if len(labs) > 0 {
		raw := writeLabs(labs)
		plan.SelectedLabs = &raw
	}
	return c.q.SetEntryPlan(ctx, plan)
}

func positive(number int) *int32 {
	if number <= 0 {
		return nil
	}
	short := int32(number)
	return &short
}

// ChangePlan змінює роботи та час, не змінюючи місця.
func (s *Service) ChangePlan(ctx context.Context, student students.Student, queueID int32, ref Ref, labs []int, minutes int) error {
	return s.update(ctx, queueID, func(c *change) error {
		entry, err := c.own(student.ID, ref)
		if err != nil {
			return err
		}
		selected, err := c.checkPlan(labs, minutes)
		if err != nil {
			return err
		}
		passed := readLabs(&entry.PassedLabs)
		if slices.ContainsFunc(selected, func(lab int) bool { return slices.Contains(passed, lab) }) {
			return apperr.New(apperr.Invalid, "Серед обраних робіт є вже здані в цьому записі.")
		}
		return c.savePlan(ctx, entry.ID, selected, minutes)
	})
}

// Leave звільняє місце. Його номер лишається вільним, тож решта студентів нікуди не зсувається.
func (s *Service) Leave(ctx context.Context, student students.Student, queueID int32, ref Ref) error {
	return s.update(ctx, queueID, func(c *change) error {
		entry, err := c.own(student.ID, ref)
		if err != nil {
			return err
		}
		if err := c.q.CopyLeftEntry(ctx, entry.ID); err != nil {
			return err
		}
		if err := c.endTurn(ctx, entry.ID); err != nil {
			return err
		}
		return c.q.VacateEntry(ctx, entry.ID)
	})
}

// Complete зараховує здані роботи. Якщо не всі — запис лишається з рештою.
// Для предмета без переліку лабораторних labs порожній, і запис завершується одразу.
func (s *Service) Complete(ctx context.Context, student students.Student, queueID int32, ref Ref, labs []int) error {
	return s.update(ctx, queueID, func(c *change) error {
		entry, err := c.own(student.ID, ref)
		if err != nil {
			return err
		}
		if err := c.checkTurnFresh(ctx, entry.ID); err != nil {
			return err
		}
		return c.complete(ctx, entry, labs)
	})
}

func (c *change) complete(ctx context.Context, entry db.ListEntriesRow, labs []int) error {
	pending := readLabs(entry.SelectedLabs)
	if len(pending) == 0 {
		if len(labs) > 0 {
			return apperr.New(apperr.Invalid, "У вашому записі немає обраних лабораторних.")
		}
		return c.close(ctx, entry.ID, "completed")
	}
	done, err := c.catalog.SelectLabs(c.session.SubjectID, labs)
	if err != nil {
		return err
	}
	remaining := slices.DeleteFunc(slices.Clone(pending), func(lab int) bool { return slices.Contains(done, lab) })
	if len(remaining) != len(pending)-len(done) {
		return apperr.New(apperr.Invalid, "Оберіть лише лабораторні з поточного запису.")
	}
	passed := slices.Compact(slices.Sorted(slices.Values(append(readLabs(&entry.PassedLabs), done...))))
	minutes := int(value(entry.PlannedMinutes))
	if len(remaining) > 0 {
		minutes = min(minutes, c.catalog.TimeLimit(c.session.SubjectID, remaining))
	}
	left := writeLabs(remaining)
	err = c.q.SetEntryProgress(ctx, db.SetEntryProgressParams{
		ID: entry.ID, SelectedLabs: &left, PassedLabs: writeLabs(passed), LabCount: positive(len(remaining)),
		PlannedMinutes: positive(minutes), NewlyPassed: int32(len(done)),
	})
	if err != nil || len(remaining) > 0 {
		return err
	}
	return c.close(ctx, entry.ID, "completed")
}

// FinishAttempt — студент відповів, але роботу не зараховано: він переходить у кінець черги.
func (s *Service) FinishAttempt(ctx context.Context, student students.Student, queueID int32, ref Ref) error {
	return s.update(ctx, queueID, func(c *change) error {
		entry, err := c.own(student.ID, ref)
		if err != nil {
			return err
		}
		if err := c.checkTurnFresh(ctx, entry.ID); err != nil {
			return err
		}
		return c.moveToEnd(ctx, entry.ID)
	})
}
