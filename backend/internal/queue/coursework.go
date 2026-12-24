package queue

import (
	"context"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
)

const courseworkState = "coursework_promoted"

// PromoteCoursework раз на день у тиждень курсових ставить наперед студентів із курсовою, які записалися раніше.
// Частіше не можна: координатор міг свідомо змінити порядок.
func (s *Service) PromoteCoursework(ctx context.Context) error {
	today := s.now().In(s.location).Format(time.DateOnly)
	done, err := s.base.GetState(ctx, courseworkState)
	if err != nil && !database.Missing(err) || done == today {
		return err
	}
	sessions, err := s.base.ListSessions(ctx)
	if err != nil {
		return err
	}
	for _, session := range sessions {
		if session.QueueType != catalog.Lesson {
			continue
		}
		if err := s.update(ctx, session.ID, func(c *change) error { return c.promoteCoursework(ctx) }); err != nil {
			return err
		}
	}
	return s.base.SetState(ctx, db.SetStateParams{Key: courseworkState, Value: today})
}

func (c *change) promoteCoursework(ctx context.Context) error {
	var called, coursework, rest []int32
	changed := false
	for _, entry := range c.entries {
		switch {
		case entry.AtTeacher:
			called = append(called, entry.ID)
		case entry.CourseworkPriority:
			coursework = append(coursework, entry.ID)
		case entry.FullName != nil && c.catalog.CourseworkFirst(c.session.SubjectID, c.session.TeacherID, *entry.FullName, c.now):
			coursework = append(coursework, entry.ID)
			changed = true
			if err := c.q.SetCourseworkPriority(ctx, entry.ID); err != nil {
				return err
			}
		default:
			rest = append(rest, entry.ID)
		}
	}
	if !changed {
		return nil
	}
	return c.reorder(ctx, append(append(called, coursework...), rest...))
}
