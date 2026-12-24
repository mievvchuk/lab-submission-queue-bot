package catalog

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
)

// Editor змінює каталог у транзакції викликача. Права перевіряє викликач.
type Editor struct {
	*Catalog
	q *db.Queries
}

// Edit блокує каталог від інших змін і читає його чинний стан.
func Edit(ctx context.Context, q *db.Queries) (*Editor, error) {
	if err := q.LockCatalog(ctx); err != nil {
		return nil, err
	}
	current, err := load(ctx, q)
	return &Editor{Catalog: current, q: q}, err
}

func (e *Editor) find(subjectID int32) (Subject, error) {
	subject, ok := e.Subject(subjectID)
	if !ok {
		return subject, apperr.New(apperr.NotFound, "Предмет не знайдено.")
	}
	return subject, nil
}

// checkName приймає нову назву предмета. exceptID — предмет, який перейменовують.
func (e *Editor) checkName(name string, exceptID int32) error {
	if length := utf8.RuneCountInString(name); length < 2 || length > 80 || e.Key(name) == "" {
		return apperr.New(apperr.Invalid, "Назва предмета має містити від 2 до 80 символів.")
	}
	for _, subject := range e.Subjects {
		if subject.ID != exceptID && e.Key(subject.Name) == e.Key(name) {
			return apperr.New(apperr.Conflict, "Предмет «%s» уже є.", subject.Name)
		}
	}
	return nil
}

// AddSubject додає предмет із першим викладачем.
func (e *Editor) AddSubject(ctx context.Context, name, teacher string) error {
	name = strings.TrimSpace(name)
	if err := e.checkName(name, 0); err != nil {
		return err
	}
	id, err := e.q.InsertSubject(ctx, name)
	if err != nil {
		return err
	}
	return e.assign(ctx, Subject{ID: id, Name: name}, teacher)
}

func (e *Editor) AddTeacher(ctx context.Context, subjectID int32, teacher string) error {
	subject, err := e.find(subjectID)
	if err != nil {
		return err
	}
	return e.assign(ctx, subject, teacher)
}

// assign прикріплює викладача. Наявного впізнає за ім'ям, щоб не створити двох однакових.
func (e *Editor) assign(ctx context.Context, subject Subject, name string) error {
	name = strings.TrimSpace(name)
	if length := utf8.RuneCountInString(name); length < 3 || length > 60 {
		return apperr.New(apperr.Invalid, "Ім'я викладача має містити від 3 до 60 символів.")
	}
	id, err := e.q.FindTeacher(ctx, name)
	if database.Missing(err) {
		id, err = e.q.InsertTeacher(ctx, name)
	}
	if err != nil {
		return err
	}
	if _, ok := subject.Teacher(id); ok {
		return apperr.New(apperr.Conflict, "%s уже викладає цей предмет.", name)
	}
	return e.q.AssignTeacher(ctx, db.AssignTeacherParams{SubjectID: subject.ID, TeacherID: id})
}

// RenameSubject змінює назву. Оцінки й розклад шукають предмет за ключем, тому нова назва веде до старого ключа.
func (e *Editor) RenameSubject(ctx context.Context, subjectID int32, name string) error {
	subject, err := e.find(subjectID)
	if err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if err := e.checkName(name, subjectID); err != nil {
		return err
	}
	if key := e.Key(subject.Name); e.Key(name) != key {
		if err := e.q.SaveAlias(ctx, db.SaveAliasParams{Source: plainKey(name), Target: key}); err != nil {
			return err
		}
	}
	return e.q.RenameSubject(ctx, db.RenameSubjectParams{ID: subjectID, Name: name})
}

func (e *Editor) RemoveTeacher(ctx context.Context, subjectID, teacherID int32) error {
	subject, err := e.find(subjectID)
	if err != nil {
		return err
	}
	if _, ok := subject.Teacher(teacherID); !ok {
		return apperr.New(apperr.NotFound, "Цей викладач не викладає предмет.")
	}
	if len(subject.Teachers) == 1 {
		return apperr.New(apperr.Conflict, "У предмета має лишитися хоча б один викладач. Спершу додайте іншого.")
	}
	queues, err := e.q.ListSessions(ctx)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(queues, func(row db.QueueSession) bool { return row.SubjectID == subjectID && row.TeacherID == teacherID }) {
		return apperr.New(apperr.Conflict, "До цього викладача відкрито чергу. Спершу архівуйте її.")
	}
	return e.q.UnassignTeacher(ctx, db.UnassignTeacherParams{SubjectID: subjectID, TeacherID: teacherID})
}

// SetArchived переносить предмет в архів або повертає його. Повторна дія нічого не змінює.
func (e *Editor) SetArchived(ctx context.Context, subjectID int32, archived bool) error {
	if _, err := e.find(subjectID); err != nil {
		return err
	}
	return e.q.SetSubjectArchived(ctx, db.SetSubjectArchivedParams{ID: subjectID, IsArchived: archived})
}

// DeleteSubject видаляє лише архівний предмет: у нього вже немає відкритих черг.
func (e *Editor) DeleteSubject(ctx context.Context, subjectID int32) error {
	subject, err := e.find(subjectID)
	if err != nil {
		return err
	}
	if !subject.Archived {
		return apperr.New(apperr.Conflict, "Спершу перенесіть предмет в архів.")
	}
	if err := e.q.DeleteSubjectLabs(ctx, subjectID); err != nil {
		return err
	}
	return e.q.DeleteSubject(ctx, subjectID)
}

// SaveLab додає або змінює лабораторну.
func (e *Editor) SaveLab(ctx context.Context, subjectID int32, lab Lab) error {
	if _, err := e.find(subjectID); err != nil {
		return err
	}
	if lab.Number < 1 || lab.Number > 100 || len([]rune(lab.Title)) > 100 {
		return apperr.New(apperr.Invalid, "Номер лабораторної — від 1 до 100, назва — до 100 символів.")
	}
	if lab.MaxMinutes < MinMinutes || lab.MaxMinutes > 600 || lab.MinMinutes != 0 && (lab.MinMinutes < MinMinutes || lab.MinMinutes > lab.MaxMinutes) {
		return apperr.New(apperr.Invalid, "Час на лабораторну — від %d до 600 хвилин.", MinMinutes)
	}
	isNew := true
	for _, existing := range e.Labs(subjectID) {
		isNew = isNew && existing.Number != lab.Number
	}
	if isNew && len(e.Labs(subjectID)) >= maxLabs {
		return apperr.New(apperr.Invalid, "У предметі може бути не більше %d лабораторних.", maxLabs)
	}
	params := db.SaveLabParams{SubjectID: subjectID, Number: int32(lab.Number), MaxMinutes: int32(lab.MaxMinutes)}
	if lab.Title != "" {
		params.Title = &lab.Title
	}
	if lab.MinMinutes != 0 {
		low := int32(lab.MinMinutes)
		params.MinMinutes = &low
	}
	return e.q.SaveLab(ctx, params)
}

func (e *Editor) DeleteLab(ctx context.Context, subjectID int32, number int) error {
	deleted, err := e.q.DeleteLab(ctx, db.DeleteLabParams{SubjectID: subjectID, Number: int32(number)})
	if err == nil && deleted == 0 {
		err = apperr.New(apperr.NotFound, "Лабораторну не знайдено.")
	}
	return err
}
