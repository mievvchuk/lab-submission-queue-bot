package grades

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/semester"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const maxNote = 500

// Service працює лише з оцінками того студента, якого йому передали. Чужого журналу він не читає взагалі:
// методу з довільним id студента немає, тому доступ до чужих оцінок не залежить від перевірки в HTTP чи боті.
type Service struct {
	base     *database.DB
	catalog  *catalog.Store
	location *time.Location
	now      func() time.Time
}

func NewService(base *database.DB, store *catalog.Store, location *time.Location) *Service {
	return &Service{base: base, catalog: store, location: location, now: time.Now}
}

func (s *Service) Current() semester.Semester { return semester.Of(s.now().In(s.location)) }

// Period — семестр для перемикача.
type Period struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Current bool   `json:"current"`
}

// Cell — клітинка журналу. Grade nil означає, що оцінки немає; Revision nil — що запису ще не було.
type Cell struct {
	Part     int    `json:"part"`
	Grade    *int   `json:"grade"`
	Revision *int32 `json:"revision"`
	Note     string `json:"note"`
	Optional bool   `json:"optional"`
}

type Work struct {
	Number      int    `json:"number"`
	Title       string `json:"title"`
	Attestation int    `json:"attestation"`
	Cells       []Cell `json:"cells"`
}

// Result — фактичний підсумок, який студент вписує сам.
type Result struct {
	Kind     string `json:"kind"`
	Number   int    `json:"number"`
	Title    string `json:"title"`
	Grade    *int   `json:"grade"`
	Revision *int32 `json:"revision"`
}

type Subject struct {
	Key          string        `json:"key"`
	Name         string        `json:"name"`
	Control      string        `json:"control"` // exam, credit або порожньо, якщо власник ще не вказав.
	Works        []Work        `json:"works"`
	Attestations []Attestation `json:"attestations"`
	Results      []Result      `json:"results"`
}

type Journal struct {
	Period   Period    `json:"period"`
	Periods  []Period  `json:"periods"`
	Subjects []Subject `json:"subjects"`
}

// Journal повертає весь журнал студента за семестр. Порожній period — поточний семестр.
func (s *Service) Journal(ctx context.Context, student students.Student, period string) (Journal, error) {
	chosen, err := s.period(period)
	if err != nil {
		return Journal{}, err
	}
	snapshot, err := s.catalog.Get(ctx)
	if err != nil {
		return Journal{}, err
	}
	rows, err := s.base.ListGrades(ctx, db.ListGradesParams{UserID: student.ID, Period: chosen.String()})
	if err != nil {
		return Journal{}, err
	}
	controls, err := s.base.ListControls(ctx, chosen.String())
	if err != nil {
		return Journal{}, err
	}
	known, err := s.base.ListGradePeriods(ctx, student.ID)
	if err != nil {
		return Journal{}, err
	}
	subjects, err := s.subjects(ctx, snapshot)
	if err != nil {
		return Journal{}, err
	}

	bySubject := map[string][]db.JournalCell{}
	for _, row := range rows {
		if !slices.ContainsFunc(subjects, func(subject catalog.GradeSubject) bool { return subject.Key == row.SubjectKey }) {
			// Предмет минулого семестру міг зникнути з каталогу, але його оцінки мають лишитися видимими.
			subject := snapshot.GradeSubject(row.SubjectName)
			subject.Key = row.SubjectKey
			subjects = append(subjects, subject)
		}
		bySubject[row.SubjectKey] = append(bySubject[row.SubjectKey], row)
	}
	coursework := map[string]string{}
	for _, subject := range subjects {
		if subject.CourseworkFor != "" {
			coursework[subject.CourseworkFor] = subject.Key
		}
	}
	journal := Journal{Period: s.describe(chosen), Periods: s.periods(known, chosen), Subjects: []Subject{}}
	for _, subject := range subjects {
		control := ""
		for _, row := range controls {
			if row.SubjectKey == subject.Key {
				control = row.Control
			}
		}
		linked, hasCoursework := coursework[subject.Key]
		journal.Subjects = append(journal.Subjects, build(subject, bySubject[subject.Key], control, hasCoursework, bySubject[linked]))
	}
	return journal, nil
}

// subjects доповнює каталог предметами з розкладу.
func (s *Service) subjects(ctx context.Context, snapshot *catalog.Catalog) ([]catalog.GradeSubject, error) {
	subjects := snapshot.GradeSubjects()
	names, err := s.base.ListLessonSubjects(ctx)
	for _, name := range names {
		subject := snapshot.GradeSubject(name)
		if subject.Key != "" && !slices.ContainsFunc(subjects, func(other catalog.GradeSubject) bool { return other.Key == subject.Key }) {
			subjects = append(subjects, subject)
		}
	}
	slices.SortFunc(subjects, func(a, b catalog.GradeSubject) int { return catalog.CompareUkrainian(a.Name, b.Name) })
	return subjects, err
}

func build(subject catalog.GradeSubject, rows []db.JournalCell, control string, hasCoursework bool, courseworkRows []db.JournalCell) Subject {
	result := Subject{Key: subject.Key, Name: subject.Name, Control: control, Works: []Work{}, Results: []Result{}}
	cells := make([]cell, len(rows))
	for i, row := range rows {
		cells[i] = cell{row.Kind, int(row.Number), int(row.Part), row.Grade}
	}
	find := func(kind string, number, part int) (*int, *int32, string) {
		for _, row := range rows {
			if row.Kind == kind && int(row.Number) == number && int(row.Part) == part {
				grade := int(row.Grade)
				return &grade, &row.Revision, row.Note
			}
		}
		return nil, nil, ""
	}
	for _, plan := range subject.Works {
		work := Work{Number: plan.Number, Title: plan.Title, Attestation: plan.Attestation, Cells: make([]Cell, plan.Parts)}
		for part := 1; part <= plan.Parts; part++ {
			grade, revision, note := find(KindWork, plan.Number, part)
			work.Cells[part-1] = Cell{Part: part, Grade: grade, Revision: revision, Note: note, Optional: plan.OptionalLast && part == plan.Parts}
		}
		result.Works = append(result.Works, work)
	}
	for _, kind := range resultKinds(subject, control) {
		grade, revision, _ := find(kind.Kind, kind.Number, 1)
		kind.Grade, kind.Revision = grade, revision
		result.Results = append(result.Results, kind)
	}
	var coursework *float64
	for _, row := range courseworkRows {
		if row.Kind == KindWork && row.Number == 1 && row.Part == 1 {
			coursework = &row.Grade
		}
	}
	result.Attestations = summarize(subject, cells, hasCoursework, coursework)
	return result
}

func resultKinds(subject catalog.GradeSubject, control string) []Result {
	if subject.CourseworkFor != "" {
		return nil
	}
	results := []Result{
		{Kind: KindAttestation, Number: 1, Title: "Атестація 1"},
		{Kind: KindAttestation, Number: 2, Title: "Атестація 2"},
		{Kind: KindSemester, Number: 1, Title: "Семестрова оцінка"},
	}
	switch control {
	case KindExam:
		results = append(results, Result{Kind: KindExam, Number: 1, Title: "Екзамен"})
	case KindCredit:
		results = append(results, Result{Kind: KindCredit, Number: 1, Title: "Залік"})
	}
	return results
}

func (s *Service) period(text string) (semester.Semester, error) {
	current := s.Current()
	if text == "" {
		return current, nil
	}
	chosen, err := semester.Parse(text)
	if err == nil && chosen.Start(s.location).After(current.Start(s.location)) {
		return chosen, apperr.New(apperr.Invalid, "Цей семестр ще не почався.")
	}
	return chosen, err
}

func (s *Service) describe(item semester.Semester) Period {
	return Period{ID: item.String(), Label: item.Label(), Current: item == s.Current()}
}

func (s *Service) periods(known []string, chosen semester.Semester) []Period {
	ids := append(slices.Clone(known), s.Current().String(), chosen.String())
	slices.Sort(ids)
	slices.Reverse(ids)
	var result []Period
	for _, id := range slices.Compact(ids) {
		if item, err := semester.Parse(id); err == nil {
			result = append(result, s.describe(item))
		}
	}
	return result
}

// Change — нова оцінка однієї клітинки. Revision — версія, яку студент бачив; nil для порожньої клітинки.
type Change struct {
	Period   string
	Subject  string
	Kind     string
	Number   int
	Part     int
	Grade    *int // nil вилучає оцінку.
	Revision *int32
	Note     string
}

// Save додає, змінює або вилучає одну оцінку студента. Попереднє значення лишається в історії змін.
func (s *Service) Save(ctx context.Context, student students.Student, change Change) error {
	period, err := s.period(change.Period)
	if err != nil {
		return err
	}
	snapshot, err := s.catalog.Get(ctx)
	if err != nil {
		return err
	}
	subjects, err := s.subjects(ctx, snapshot)
	if err != nil {
		return err
	}
	index := slices.IndexFunc(subjects, func(subject catalog.GradeSubject) bool { return subject.Key == change.Subject })
	if index < 0 {
		return apperr.New(apperr.Invalid, "Оберіть предмет зі списку журналу.")
	}
	subject := subjects[index]
	change.Note = strings.TrimSpace(change.Note)
	if utf8.RuneCountInString(change.Note) > maxNote {
		return apperr.New(apperr.Invalid, "Примітка має містити не більше %d символів.", maxNote)
	}
	return s.base.Tx(ctx, func(q *db.Queries) error {
		if change.Grade != nil {
			if err := checkCell(ctx, q, subject, period.String(), change); err != nil {
				return err
			}
		}
		return save(ctx, q, student, subject, period.String(), change)
	})
}

func checkCell(ctx context.Context, q *db.Queries, subject catalog.GradeSubject, period string, change Change) error {
	limit := MaxGrade
	if change.Kind == KindCredit {
		limit = 1
	}
	if *change.Grade < 0 || *change.Grade > limit {
		return apperr.New(apperr.Invalid, "Оцінка має бути цілим числом від 0 до %d.", limit)
	}
	if change.Kind == KindWork {
		for _, work := range subject.Works {
			if work.Number == change.Number && change.Part >= 1 && change.Part <= work.Parts {
				return nil
			}
		}
		return missingCell()
	}
	control := ""
	controls, err := q.ListControls(ctx, period)
	if err != nil {
		return err
	}
	for _, row := range controls {
		if row.SubjectKey == subject.Key {
			control = row.Control
		}
	}
	allowed := slices.ContainsFunc(resultKinds(subject, control), func(result Result) bool {
		return result.Kind == change.Kind && result.Number == change.Number && change.Part == 1
	})
	if !allowed {
		return missingCell()
	}
	return nil
}

func missingCell() error {
	return apperr.New(apperr.Invalid, "Цієї клітинки немає у структурі предмета.")
}

func save(ctx context.Context, q *db.Queries, student students.Student, subject catalog.GradeSubject, period string, change Change) error {
	if change.Number < 1 || change.Number > 100 || change.Part < 1 || change.Part > 5 {
		return missingCell()
	}
	row, err := q.LockGrade(ctx, db.LockGradeParams{UserID: student.ID, Period: period, SubjectKey: subject.Key,
		Kind: change.Kind, Number: int32(change.Number), Part: int32(change.Part)})
	exists := err == nil
	if err != nil && !database.Missing(err) {
		return err
	}
	visible := exists && row.DeletedAt == nil
	if visible != (change.Revision != nil) || visible && *change.Revision != row.Revision {
		return outdated()
	}
	action := "submit"
	switch {
	case change.Grade == nil && !visible:
		return nil
	case change.Grade == nil:
		action = "delete"
		row, err = q.DeleteGrade(ctx, row.ID)
	case exists:
		row, err = q.UpdateGrade(ctx, db.UpdateGradeParams{ID: row.ID, Grade: float64(*change.Grade), Note: change.Note, SubjectName: subject.Name})
	default:
		row, err = q.InsertGrade(ctx, db.InsertGradeParams{ID: newID(), UserID: student.ID, Period: period, SubjectKey: subject.Key,
			SubjectName: subject.Name, Kind: change.Kind, Number: int32(change.Number), Part: int32(change.Part),
			Grade: float64(*change.Grade), Note: change.Note})
		if database.Missing(err) {
			return outdated() // Паралельний запит щойно створив цю клітинку.
		}
	}
	if err != nil {
		return err
	}
	return logGrade(ctx, q, student, action, row)
}

func outdated() error {
	return apperr.WithCode(apperr.Conflict, "stale", "Оцінка вже змінилася. Оновіть журнал.")
}

func logGrade(ctx context.Context, q *db.Queries, student students.Student, action string, row db.JournalCell) error {
	snapshot, err := json.Marshal(map[string]any{
		"id": row.ID, "user_id": row.UserID, "period": row.Period, "subject_key": row.SubjectKey, "kind": row.Kind,
		"number": row.Number, "part": row.Part, "grade": row.Grade, "note": row.Note, "revision": row.Revision, "deleted_at": row.DeletedAt,
	})
	if err != nil {
		return err
	}
	return q.LogGrade(ctx, db.LogGradeParams{ID: newID(), RecordID: row.ID, ActorID: student.TelegramID, Action: action, Snapshot: string(snapshot)})
}

func newID() string {
	raw := make([]byte, 16)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}

// SetControl — власник указує, чим завершується предмет. Порожнє значення знімає вибір. Чужих оцінок він не бачить.
func (s *Service) SetControl(ctx context.Context, actor students.Student, period, subjectKey, control string) error {
	if err := actor.RequireOwner(); err != nil {
		return err
	}
	chosen, err := s.period(period)
	if err != nil {
		return err
	}
	snapshot, err := s.catalog.Get(ctx)
	if err != nil {
		return err
	}
	subjects, err := s.subjects(ctx, snapshot)
	if err != nil {
		return err
	}
	known := slices.ContainsFunc(subjects, func(subject catalog.GradeSubject) bool {
		return subject.Key == subjectKey && subject.CourseworkFor == ""
	})
	if !known || control != "" && control != KindExam && control != KindCredit {
		return apperr.New(apperr.Invalid, "Оберіть предмет і тип контролю: екзамен або залік.")
	}
	return s.base.Tx(ctx, func(q *db.Queries) error {
		if control == "" {
			err = q.DeleteControl(ctx, db.DeleteControlParams{Period: chosen.String(), SubjectKey: subjectKey})
		} else {
			err = q.SetControl(ctx, db.SetControlParams{Period: chosen.String(), SubjectKey: subjectKey, Control: control, UpdatedBy: actor.TelegramID})
		}
		if err != nil {
			return err
		}
		return students.Audit(ctx, q, actor.TelegramID, "journal_control", fmt.Sprintf("%s %s %s", chosen, subjectKey, control))
	})
}
