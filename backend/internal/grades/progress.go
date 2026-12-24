package grades

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

type LabProgress struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Done   bool   `json:"done"`
}

type SubjectProgress struct {
	SubjectID int32         `json:"subjectId"`
	Name      string        `json:"name"`
	Done      int           `json:"done"`
	Total     int           `json:"total"`
	Labs      []LabProgress `json:"labs"`
}

type Progress struct {
	Done     int               `json:"done"`
	Total    int               `json:"total"`
	Subjects []SubjectProgress `json:"subjects"`
}

// Progress: роботу зараховано, якщо її здано в черзі або за неї є всі обов'язкові оцінки.
func (s *Service) Progress(ctx context.Context, student students.Student) (Progress, error) {
	result := Progress{Subjects: []SubjectProgress{}}
	snapshot, err := s.catalog.Get(ctx)
	if err != nil {
		return result, err
	}
	current := s.Current()
	passed, err := s.base.ListPassedLabs(ctx, db.ListPassedLabsParams{UserID: student.ID, Since: current.Start(s.location)})
	if err != nil {
		return result, err
	}
	rows, err := s.base.ListGrades(ctx, db.ListGradesParams{UserID: student.ID, Period: current.String()})
	if err != nil {
		return result, err
	}
	done := map[int32][]int{}
	for _, row := range passed {
		var labs []int
		_ = json.Unmarshal([]byte(row.PassedLabs), &labs)
		done[row.SubjectID] = append(done[row.SubjectID], labs...)
	}
	subjects := slices.Clone(snapshot.Subjects)
	slices.SortFunc(subjects, func(a, b catalog.Subject) int { return catalog.CompareUkrainian(a.Name, b.Name) })
	for _, subject := range subjects {
		labs := snapshot.Labs(subject.ID)
		if len(labs) == 0 {
			continue
		}
		item := SubjectProgress{SubjectID: subject.ID, Name: subject.Name, Total: len(labs)}
		plan := snapshot.GradeSubject(subject.Name)
		for _, lab := range labs {
			row := LabProgress{Number: lab.Number, Title: fmt.Sprintf("ЛР %d", lab.Number)}
			if lab.Title != "" {
				row.Title += ". " + lab.Title
			}
			if row.Done = slices.Contains(done[subject.ID], lab.Number) || graded(plan, rows, lab.Number); row.Done {
				item.Done++
			}
			item.Labs = append(item.Labs, row)
		}
		result.Done += item.Done
		result.Total += item.Total
		result.Subjects = append(result.Subjects, item)
	}
	return result, nil
}

func graded(plan catalog.GradeSubject, rows []db.JournalCell, number int) bool {
	required := 1
	for _, work := range plan.Works {
		if work.Number == number && work.Parts > 1 {
			required = work.Parts
			if work.OptionalLast {
				required--
			}
		}
	}
	count := 0
	for _, row := range rows {
		if row.SubjectKey == plan.Key && row.Kind == KindWork && int(row.Number) == number {
			count++
		}
	}
	return count >= required
}
