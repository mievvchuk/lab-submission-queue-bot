package catalog

import (
	"context"
	"sync"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
)

const cacheLifetime = time.Minute

// Store читає каталог із бази й тримає спільний знімок: він потрібен майже кожному запиту.
type Store struct {
	base   *database.DB
	mu     sync.Mutex
	cached *Catalog
	loaded time.Time
}

func NewStore(base *database.DB) *Store { return &Store{base: base} }

func (s *Store) Get(ctx context.Context) (*Catalog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cached != nil && time.Since(s.loaded) < cacheLifetime {
		return s.cached, nil
	}
	loaded, err := load(ctx, s.base.Queries)
	if err != nil {
		return nil, err
	}
	s.cached, s.loaded = loaded, time.Now()
	return loaded, nil
}

// Invalidate викликають після зміни каталогу, щоб наступне читання побачило її одразу.
func (s *Store) Invalidate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cached = nil
}

// SaveLab додає або змінює лабораторну. Права перевіряє викликач.
func SaveLab(ctx context.Context, q *db.Queries, current *Catalog, subjectID int32, lab Lab) error {
	if _, ok := current.Subject(subjectID); !ok {
		return apperr.New(apperr.NotFound, "Предмет не знайдено.")
	}
	if lab.Number < 1 || lab.Number > 100 || len([]rune(lab.Title)) > 100 {
		return apperr.New(apperr.Invalid, "Номер лабораторної — від 1 до 100, назва — до 100 символів.")
	}
	if lab.MaxMinutes < MinMinutes || lab.MaxMinutes > 600 || lab.MinMinutes != 0 && (lab.MinMinutes < MinMinutes || lab.MinMinutes > lab.MaxMinutes) {
		return apperr.New(apperr.Invalid, "Час на лабораторну — від %d до 600 хвилин.", MinMinutes)
	}
	isNew := true
	for _, existing := range current.Labs(subjectID) {
		isNew = isNew && existing.Number != lab.Number
	}
	if isNew && len(current.Labs(subjectID)) >= maxLabs {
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
	return q.SaveLab(ctx, params)
}

func load(ctx context.Context, q *db.Queries) (*Catalog, error) {
	c := &Catalog{
		labs: map[int32][]Lab{}, aliases: map[string]string{}, short: map[string]string{},
		shortcuts: map[string]string{}, subgroups: map[[2]int32]int{}, layouts: map[string]layout{},
		fullSubjects: map[string]string{}, fullTeachers: map[string]string{},
	}
	for _, step := range []func(context.Context, *db.Queries) error{
		c.loadMappings, c.loadSubjects, c.loadLabs, c.loadRules, c.loadLayouts, c.loadPriority,
	} {
		if err := step(ctx, q); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// loadMappings іде першим: Key залежить від скорочень.
func (c *Catalog) loadMappings(ctx context.Context, q *db.Queries) error {
	rows, err := q.ListMappings(ctx)
	for _, row := range rows {
		switch row.Kind {
		case "aliases":
			c.aliases[row.Source] = row.Target
		case "short":
			c.short[row.Source] = row.Target
		case "shortcuts":
			c.shortcuts[row.Source] = row.Target
		case "subjects":
			c.fullSubjects[row.Source] = row.Target
		case "teachers":
			c.fullTeachers[row.Source] = row.Target
		case "extra":
			c.extra = append(c.extra, row.Target)
		}
	}
	return err
}

func (c *Catalog) loadSubjects(ctx context.Context, q *db.Queries) error {
	rows, err := q.ListSubjectTeachers(ctx)
	for _, row := range rows {
		if last := len(c.Subjects) - 1; last < 0 || c.Subjects[last].ID != row.SubjectID {
			c.Subjects = append(c.Subjects, Subject{ID: row.SubjectID, Name: row.Subject})
		}
		current := &c.Subjects[len(c.Subjects)-1]
		current.Teachers = append(current.Teachers, Teacher{ID: row.TeacherID, Name: row.Teacher})
	}
	return err
}

func (c *Catalog) loadLabs(ctx context.Context, q *db.Queries) error {
	rows, err := q.ListLabs(ctx)
	for _, row := range rows {
		lab := Lab{Number: int(row.Number), MaxMinutes: int(row.MaxMinutes)}
		if row.Title != nil {
			lab.Title = *row.Title
		}
		if row.MinMinutes != nil {
			lab.MinMinutes = int(*row.MinMinutes)
		}
		c.labs[row.SubjectID] = append(c.labs[row.SubjectID], lab)
	}
	return err
}

func (c *Catalog) loadRules(ctx context.Context, q *db.Queries) error {
	rules, err := q.ListSubgroupRules(ctx)
	if err != nil {
		return err
	}
	for _, rule := range rules {
		c.subgroups[[2]int32{rule.SubjectID, rule.TeacherID}] = int(rule.Subgroup)
	}
	coursework, err := q.ListCoursework(ctx)
	for _, row := range coursework {
		c.coursework, c.parent = c.Key(row.Label), c.Key(row.ParentLabel)
	}
	return err
}

func (c *Catalog) loadLayouts(ctx context.Context, q *db.Queries) error {
	rows, err := q.ListLayouts(ctx)
	if err != nil {
		return err
	}
	parts, err := q.ListLayoutParts(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		plan := layout{first: int(row.FirstCount), tests: value(row.Tests), firstTests: value(row.FirstTests)}
		plan.optional = value(row.OptionalPart) != 0
		if row.Title != nil {
			plan.title = *row.Title
		}
		for _, part := range parts {
			if part.Label == row.Label {
				plan.parts = append(plan.parts, int(part.Parts))
			}
		}
		c.layouts[c.Key(row.Label)] = plan
	}
	return nil
}

func (c *Catalog) loadPriority(ctx context.Context, q *db.Queries) error {
	window, err := q.GetPriorityWindow(ctx)
	if database.Missing(err) {
		return nil
	}
	if err != nil {
		return err
	}
	rules := &priority{from: window.Starts, to: window.Ends, students: map[int32][]string{}}
	if rules.skip, err = q.ListPriorityExclusions(ctx); err != nil {
		return err
	}
	students, err := q.ListSupervisees(ctx)
	for _, row := range students {
		rules.students[row.TeacherID] = append(rules.students[row.TeacherID], row.Student)
	}
	c.priority = rules
	return err
}

func value(number *int32) int {
	if number == nil {
		return 0
	}
	return int(*number)
}
