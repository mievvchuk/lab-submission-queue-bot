package schedule

import (
	"context"
	"fmt"
	"html"
	"slices"
	"strings"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const maxRemaining = 200

// Remaining — скільки пар лишилося з предмета. Число вводить координатор, а далі воно зменшується за розкладом.
type Remaining struct {
	Subject   string `json:"subject"`
	SubjectID int32  `json:"subjectId"` // Предмет каталогу; 0 — його там немає.
	Count     *int   `json:"count"`     // nil — координатор ще не ввів число.
	LastDate  string `json:"lastDate"`  // Дата останньої пари; порожня, якщо розклад її не показує.
}

// plan — збережене число та стан підрахунку на цю мить.
type plan struct {
	db.SubjectPairPlan
	left int
	last time.Time
	end  time.Time // Після цієї дати пар уже не буде.
}

// Remaining повертає всі предмети розкладу, за абеткою.
func (s *Service) Remaining(ctx context.Context) ([]Remaining, error) {
	snapshot, err := s.catalog.Get(ctx)
	if err != nil {
		return nil, err
	}
	plans, table, err := s.plans(ctx, snapshot)
	if err != nil {
		return nil, err
	}
	table.project(snapshot, plans, s.now().In(s.location))

	result := []Remaining{}
	seen := map[string]bool{}
	add := func(key, name string) {
		if seen[key] || isCancelled(name) {
			return
		}
		seen[key] = true
		row := Remaining{Subject: name}
		for _, subject := range snapshot.Subjects {
			if snapshot.Key(subject.Name) == key {
				row.SubjectID = subject.ID
			}
		}
		if plan := plans[key]; plan != nil {
			row.Count = &plan.left
			if !plan.last.IsZero() {
				row.LastDate = plan.last.Format(time.DateOnly)
			}
		}
		result = append(result, row)
	}
	for key, plan := range plans {
		add(key, plan.SubjectName)
	}
	for _, lesson := range table.lessons {
		add(snapshot.Key(lesson.Subject), lesson.Subject)
	}
	slices.SortFunc(result, func(a, b Remaining) int { return catalog.CompareUkrainian(a.Subject, b.Subject) })
	return result, nil
}

// plans рахує пари, які почалися після збереження числа. Коли число вичерпано, запам'ятовує останню пару:
// пізніша зміна розкладу вже не поверне завершений предмет.
func (s *Service) plans(ctx context.Context, snapshot *catalog.Catalog) (map[string]*plan, timetable, error) {
	now := s.now().In(s.location)
	table := timetable{}
	rows, err := s.base.ListPairPlans(ctx)
	if err != nil {
		return nil, table, err
	}
	plans := map[string]*plan{}
	first := now
	for _, row := range rows {
		saved := time.Unix(row.SavedAt, 0).In(s.location)
		item := &plan{SubjectPairPlan: row, left: int(row.BaseCount), end: now.AddDate(1, 0, 0)}
		if end := s.SemesterEnd.In(s.location).AddDate(0, 0, 1); !s.SemesterEnd.IsZero() && saved.Before(end) {
			item.end = end
		}
		plans[row.SubjectKey] = item
		if row.CompletedAt != nil && *row.CompletedAt <= now.Unix() {
			item.left, item.last = 0, time.Unix(*row.CompletedAt, 0).In(s.location)
		} else if saved.Before(first) {
			first = saved
		}
	}
	if table, err = s.load(ctx, s.base.Queries, first, now.AddDate(1, 0, 0)); err != nil {
		return nil, table, err
	}
	from := first.Format(time.DateOnly)
	if table.replacements, err = s.base.ListPastReplacements(ctx, db.ListPastReplacementsParams{GroupName: s.group, First: from}); err != nil {
		return nil, table, err
	}
	table.count(snapshot, first, now.Add(time.Second), func(key string, begins time.Time) {
		item := plans[key]
		if item == nil || item.left == 0 || begins.Unix() <= item.SavedAt || !begins.Before(item.end) {
			return
		}
		if item.left--; item.left == 0 {
			item.last = begins
		}
	})
	for key, item := range plans {
		if item.left > 0 || item.CompletedAt != nil || item.last.IsZero() {
			continue
		}
		completed := item.last.Unix()
		if err := s.base.CompletePairPlan(ctx, db.CompletePairPlanParams{SubjectKey: key, SavedAt: item.SavedAt, BaseCount: item.BaseCount, CompletedAt: &completed}); err != nil {
			return nil, table, err
		}
	}
	return plans, table, nil
}

// project знаходить дату останньої пари за майбутнім розкладом.
func (t timetable) project(snapshot *catalog.Catalog, plans map[string]*plan, now time.Time) {
	left := map[string]int{}
	last := now
	for key, item := range plans {
		if item.left > 0 {
			left[key] = item.left
			if item.end.After(last) {
				last = item.end
			}
		}
	}
	if len(left) == 0 {
		return
	}
	t.count(snapshot, now, last, func(key string, begins time.Time) {
		item := plans[key]
		if left[key] == 0 || !begins.After(now) || !begins.Before(item.end) {
			return
		}
		if left[key]--; left[key] == 0 {
			item.last = begins
		}
	})
}

// count перебирає пари від дня first до миті last. Паралельні пари підгруп — одна пара предмета, екзамени не рахуються.
func (t timetable) count(snapshot *catalog.Catalog, first, last time.Time, visit func(key string, begins time.Time)) {
	for day := first; !at(day, "00:00").After(last); day = day.AddDate(0, 0, 1) {
		planned, _, _ := t.planned(day)
		seen := map[string]bool{}
		for _, lesson := range t.replace(planned, day.Format(time.DateOnly)) {
			begins := at(day, lesson.Start)
			key := snapshot.Key(lesson.Subject)
			slot := fmt.Sprint(lesson.Pair, key)
			if lesson.Cancelled || lesson.End == "" || isCancelled(lesson.Subject) || seen[slot] || !begins.Before(last) {
				continue
			}
			seen[slot] = true
			visit(key, begins)
		}
	}
}

// SaveRemaining починає підрахунок заново. count nil вимикає його для предмета.
func (s *Service) SaveRemaining(ctx context.Context, actor students.Student, subject string, count *int) error {
	snapshot, err := s.catalog.Get(ctx)
	if err != nil {
		return err
	}
	key := snapshot.Key(subject)
	if key == "" || tooLong(subject, maxSubject) || count != nil && (*count < 1 || *count > maxRemaining) {
		return apperr.New(apperr.Invalid, "Введіть кількість пар від 1 до %d.", maxRemaining)
	}
	details := subject + ": без підрахунку"
	if count != nil {
		details = fmt.Sprintf("%s: %d", subject, *count)
	}
	return s.edit(ctx, actor, "save_remaining", details, func(q *db.Queries) error {
		if count == nil {
			return q.DeletePairPlan(ctx, key)
		}
		return q.SavePairPlan(ctx, db.SavePairPlanParams{SubjectKey: key, SubjectName: strings.TrimSpace(subject), BaseCount: int32(*count), SavedAt: s.now().Unix()})
	})
}

// NoticeRemaining повідомляє підписаних на розклад, коли з предмета лишається дві пари й коли одна.
func (s *Service) NoticeRemaining(ctx context.Context) error {
	snapshot, err := s.catalog.Get(ctx)
	if err != nil {
		return err
	}
	plans, _, err := s.plans(ctx, snapshot)
	if err != nil {
		return err
	}
	for key, item := range plans {
		if item.left != 1 && item.left != 2 {
			continue
		}
		marker := fmt.Sprintf("subject_pairs_notice:%s:%d:%d", key, item.SavedAt, item.left)
		err := s.base.Tx(ctx, func(q *db.Queries) error {
			if claimed, err := q.ClaimState(ctx, db.ClaimStateParams{Key: marker, Value: "sent"}); err != nil || claimed == 0 {
				return err
			}
			users, err := q.ListUsers(ctx)
			if err != nil {
				return err
			}
			word := "пари"
			if item.left == 1 {
				word = "пара"
			}
			body := fmt.Sprintf("📅 <b>%s</b>: до завершення предмета — %d %s.", html.EscapeString(item.SubjectName), item.left, word)
			for _, user := range users {
				if user.IsBlocked || !user.NotifySchedule {
					continue
				}
				message := notifications.Message{TelegramID: user.TelegramID, Key: fmt.Sprintf("%s:%d", marker, user.TelegramID), Body: body}
				if err := notifications.Queue(ctx, q, message); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
