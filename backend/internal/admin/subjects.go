package admin

import (
	"context"
	"crypto/rand"
	"fmt"
	"html"
	"strings"
	"unicode/utf8"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const maxProposals = 3 // Скільки пропозицій студента можуть чекати на рішення.

func (s *Service) changeCatalog(ctx context.Context, actor students.Student, action, details string, act func(e *catalog.Editor) error) error {
	defer s.catalog.Invalidate()
	return s.change(ctx, actor, action, details, func(q *db.Queries) error {
		editor, err := catalog.Edit(ctx, q)
		if err != nil {
			return err
		}
		return act(editor)
	})
}

// SaveLab додає або змінює лабораторну предмета.
func (s *Service) SaveLab(ctx context.Context, actor students.Student, subjectID int32, lab catalog.Lab) error {
	lab.Title = strings.TrimSpace(lab.Title)
	return s.changeCatalog(ctx, actor, "save_lab", fmt.Sprintf("%d: %d", subjectID, lab.Number), func(e *catalog.Editor) error {
		return e.SaveLab(ctx, subjectID, lab)
	})
}

func (s *Service) DeleteLab(ctx context.Context, actor students.Student, subjectID int32, number int) error {
	return s.changeCatalog(ctx, actor, "delete_lab", fmt.Sprintf("%d: %d", subjectID, number), func(e *catalog.Editor) error {
		return e.DeleteLab(ctx, subjectID, number)
	})
}

func (s *Service) AddSubject(ctx context.Context, actor students.Student, name, teacher string) error {
	return s.changeCatalog(ctx, actor, "add_subject", name, func(e *catalog.Editor) error { return e.AddSubject(ctx, name, teacher) })
}

func (s *Service) AddTeacher(ctx context.Context, actor students.Student, subjectID int32, teacher string) error {
	return s.changeCatalog(ctx, actor, "add_teacher", teacher, func(e *catalog.Editor) error { return e.AddTeacher(ctx, subjectID, teacher) })
}

func (s *Service) RenameSubject(ctx context.Context, actor students.Student, subjectID int32, name string) error {
	if err := actor.RequireOwner(); err != nil {
		return err
	}
	return s.changeCatalog(ctx, actor, "rename_subject", name, func(e *catalog.Editor) error { return e.RenameSubject(ctx, subjectID, name) })
}

func (s *Service) RemoveTeacher(ctx context.Context, actor students.Student, subjectID, teacherID int32) error {
	if err := actor.RequireOwner(); err != nil {
		return err
	}
	return s.changeCatalog(ctx, actor, "remove_teacher", fmt.Sprintf("%d: %d", subjectID, teacherID), func(e *catalog.Editor) error {
		return e.RemoveTeacher(ctx, subjectID, teacherID)
	})
}

func (s *Service) DeleteSubject(ctx context.Context, actor students.Student, subjectID int32) error {
	if err := actor.RequireOwner(); err != nil {
		return err
	}
	return s.changeCatalog(ctx, actor, "delete_subject", fmt.Sprint(subjectID), func(e *catalog.Editor) error { return e.DeleteSubject(ctx, subjectID) })
}

// ArchiveSubject забороняє нові черги предмета й архівує відкриті. Оцінки та історія лишаються.
func (s *Service) ArchiveSubject(ctx context.Context, actor students.Student, subjectID int32, archived bool) error {
	action := "restore_subject"
	if archived {
		action = "archive_subject"
	}
	err := s.changeCatalog(ctx, actor, action, fmt.Sprint(subjectID), func(e *catalog.Editor) error { return e.SetArchived(ctx, subjectID, archived) })
	if err != nil || !archived {
		return err
	}
	return s.queues.ArchiveSubject(ctx, actor, subjectID)
}

// Proposal — пропозиція студента додати викладача (є SubjectID) або новий предмет.
type Proposal struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SubjectID int32  `json:"subjectId"`
	Subject   string `json:"subject"`
	Teacher   string `json:"teacher"`
}

func describe(row db.CatalogRequest) Proposal {
	proposal := Proposal{ID: row.ID, Name: row.UserName, Subject: row.SubjectName, Teacher: row.TeacherName}
	if row.SubjectID != nil {
		proposal.SubjectID = *row.SubjectID
	}
	return proposal
}

// Propose зберігає пропозицію й надсилає її власнику з кнопками рішення.
func (s *Service) Propose(ctx context.Context, student students.Student, subjectID int32, subject, teacher string) error {
	subject, teacher = strings.TrimSpace(subject), strings.TrimSpace(teacher)
	row := db.InsertProposalParams{ID: rand.Text()[:10], UserTelegramID: student.TelegramID, UserName: student.Name, Type: "add_subject", SubjectName: subject, TeacherName: teacher}
	title := "новий предмет"
	if subjectID != 0 {
		current, err := s.catalog.Get(ctx)
		if err != nil {
			return err
		}
		known, ok := current.Subject(subjectID)
		if !ok {
			return apperr.New(apperr.NotFound, "Предмет не знайдено.")
		}
		row.Type, row.SubjectID, row.SubjectName, title = "add_teacher", &subjectID, known.Name, "новий викладач"
	}
	if length := utf8.RuneCountInString(row.SubjectName); length < 2 || length > 80 {
		return apperr.New(apperr.Invalid, "Назва предмета має містити від 2 до 80 символів.")
	}
	if length := utf8.RuneCountInString(teacher); length < 3 || length > 60 {
		return apperr.New(apperr.Invalid, "Ім'я викладача має містити від 3 до 60 символів.")
	}
	return s.base.Tx(ctx, func(q *db.Queries) error {
		waiting, err := q.CountProposals(ctx, student.TelegramID)
		if err != nil {
			return err
		}
		if waiting >= maxProposals {
			return apperr.New(apperr.Conflict, "Ваші попередні пропозиції ще розглядають.")
		}
		if err := q.InsertProposal(ctx, row); err != nil {
			return err
		}
		return notifications.Queue(ctx, q, notifications.Message{
			TelegramID: s.students.Owner(), Key: "proposal:" + row.ID,
			Body: fmt.Sprintf("💡 <b>Пропозиція: %s</b>\n%s\n\nПредмет: %s\nВикладач: %s", title,
				html.EscapeString(student.Name), html.EscapeString(row.SubjectName), html.EscapeString(teacher)),
			Buttons: [][]notifications.Button{{{Text: "✅ Додати", Data: "cp:" + row.ID + ":1"}, {Text: "❌ Відхилити", Data: "cp:" + row.ID + ":0"}}},
		})
	})
}

func (s *Service) Proposals(ctx context.Context, actor students.Student) ([]Proposal, error) {
	if err := actor.RequireOwner(); err != nil {
		return nil, err
	}
	rows, err := s.base.ListProposals(ctx)
	proposals := make([]Proposal, len(rows))
	for i, row := range rows {
		proposals[i] = describe(row)
	}
	return proposals, err
}

// Decide приймає або відхиляє пропозицію й повідомляє автора.
func (s *Service) Decide(ctx context.Context, actor students.Student, id string, approve bool) error {
	if err := actor.RequireOwner(); err != nil {
		return err
	}
	status, answer := "rejected", "❌ Вашу пропозицію відхилено"
	if approve {
		status, answer = "approved", "✅ Вашу пропозицію прийнято"
	}
	defer s.catalog.Invalidate()
	return s.change(ctx, actor, "decide_proposal", status, func(q *db.Queries) error {
		row, err := q.DecideProposal(ctx, db.DecideProposalParams{ID: id, Status: status})
		if database.Missing(err) {
			return apperr.New(apperr.Conflict, "Цю пропозицію вже розглянуто.")
		}
		if err != nil {
			return err
		}
		proposal := describe(row)
		if approve {
			editor, err := catalog.Edit(ctx, q)
			if err != nil {
				return err
			}
			if proposal.SubjectID != 0 {
				err = editor.AddTeacher(ctx, proposal.SubjectID, proposal.Teacher)
			} else {
				err = editor.AddSubject(ctx, proposal.Subject, proposal.Teacher)
			}
			if err != nil {
				return err
			}
		}
		return notifications.Queue(ctx, q, notifications.Message{
			TelegramID: row.UserTelegramID, Key: "proposal-answer:" + id,
			Body: fmt.Sprintf("%s: %s, %s.", answer, html.EscapeString(proposal.Subject), html.EscapeString(proposal.Teacher)),
		})
	})
}
