package queue

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/schedule"
)

const startDelay = 5 * time.Minute

// StartScheduled запускає здачу через п'ять хвилин після початку пари з розкладу.
// Для кожної пари це робиться один раз: зупинену координатором здачу повторно не починаємо.
func (s *Service) StartScheduled(ctx context.Context, lessons []schedule.Lesson) error {
	if s.alarm() {
		return nil
	}
	now := s.now()
	var current []schedule.Lesson
	for _, lesson := range lessons {
		if !lesson.Cancelled && !now.Before(lesson.Begins.Add(startDelay)) && now.Before(lesson.Ends) {
			current = append(current, lesson)
		}
	}
	if len(current) == 0 {
		return nil
	}
	snapshot, err := s.catalog.Get(ctx)
	if err != nil {
		return err
	}
	sessions, err := s.base.ListSessions(ctx)
	if err != nil {
		return err
	}
	for _, lesson := range current {
		for _, session := range matching(snapshot, sessions, lesson) {
			if err := s.startScheduled(ctx, session.ID, lesson); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) startScheduled(ctx context.Context, queueID int32, lesson schedule.Lesson) error {
	key := lessonKey(queueID, lesson.Begins, lesson.Pair)
	if _, err := s.base.GetState(ctx, key); !database.Missing(err) {
		return err // Для цієї пари вже запущено або зупинено.
	}
	return s.update(ctx, queueID, func(c *change) error {
		if c.state() == Paused {
			return nil // Після відновлення наступна перевірка зробить це сама.
		}
		run, err := c.startRun(ctx, lesson.Ends)
		if err != nil {
			return err
		}
		// Запущену вручну здачу не починаємо вдруге, лише обмежуємо кінцем пари.
		if err := c.q.SetRunEnd(ctx, db.SetRunEndParams{ID: run.ID, EndsAt: lesson.Ends.Unix()}); err != nil {
			return err
		}
		return c.q.SetState(ctx, db.SetStateParams{Key: key, Value: fmt.Sprint(run.ID)})
	})
}

// matching шукає черги на пару за предметом і викладачем із розкладу.
func matching(snapshot *catalog.Catalog, sessions []db.QueueSession, lesson schedule.Lesson) []db.QueueSession {
	var candidates, found []db.QueueSession
	for _, session := range sessions {
		subject, known := snapshot.Subject(session.SubjectID)
		if !known || session.QueueType != catalog.Lesson || snapshot.Key(subject.Name) != snapshot.Key(lesson.Subject) {
			continue
		}
		candidates = append(candidates, session)
		teacher, _ := subject.Teacher(session.TeacherID)
		if teaches(subject, teacher.Name, lesson) {
			found = append(found, session)
		}
	}
	// Заміна без імені викладача не повинна зупиняти здачу, якщо черга лише одна.
	if len(found) == 0 && lesson.Replacement && len(lesson.Teachers) == 0 && len(candidates) == 1 {
		return candidates
	}
	return found
}

func teaches(subject catalog.Subject, teacher string, lesson schedule.Lesson) bool {
	if slices.ContainsFunc(lesson.Teachers, func(name string) bool { return sameName(name, teacher) }) {
		return true
	}
	// У замінах пишуть саме прізвище; воно має бути єдиним серед викладачів предмета.
	surname, _, _ := strings.Cut(teacher, " ")
	count := 0
	for _, other := range subject.Teachers {
		if first, _, _ := strings.Cut(other.Name, " "); sameName(first, surname) {
			count++
		}
	}
	return lesson.Replacement && count == 1 &&
		slices.ContainsFunc(lesson.Teachers, func(name string) bool { return sameName(name, surname) })
}

var nameSeparators = strings.NewReplacer(" ", "", ".", "", "'", "", "’", "", "ʼ", "")

func sameName(a, b string) bool {
	return strings.EqualFold(nameSeparators.Replace(a), nameSeparators.Replace(b))
}
