package queue

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
)

// Service змінює черги. Кожна зміна блокує свою чергу, тому одночасні дії виконуються по черзі.
type Service struct {
	base     *database.DB
	catalog  *catalog.Store
	location *time.Location
	now      func() time.Time
	// changed викликається після збереження зміни, щоб відкриті екрани оновилися.
	changed func(queueID int32)
	// Paused — чи призупинено виклики через повітряну тривогу. Порожня функція — перевірку вимкнено.
	Paused func() bool
}

func NewService(base *database.DB, store *catalog.Store, location *time.Location, changed func(queueID int32)) *Service {
	if changed == nil {
		changed = func(int32) {}
	}
	return &Service{base: base, catalog: store, location: location, now: time.Now, changed: changed}
}

// Ref — запис, який користувач бачив на екрані. Стара версія означає, що екран застарів.
type Ref struct {
	ID       int32
	Revision int32
}

// change — стан однієї заблокованої черги в межах транзакції.
type change struct {
	q       *db.Queries
	catalog *catalog.Catalog
	session db.QueueSession
	entries []db.ListEntriesRow
	now     time.Time
	alarm   bool // Повітряна тривога: нікого не викликаємо і не пропускаємо.
}

func (s *Service) alarm() bool { return s.Paused != nil && s.Paused() }

// update блокує чергу, виконує дію та разом із нею зберігає виклики й сповіщення.
func (s *Service) update(ctx context.Context, queueID int32, act func(c *change) error) error {
	snapshot, err := s.catalog.Get(ctx)
	if err != nil {
		return err
	}
	err = s.base.Tx(ctx, func(q *db.Queries) error {
		session, err := q.LockSession(ctx, queueID)
		if database.Missing(err) || err == nil && State(session.Status) == Archived {
			return Archived.CanJoin()
		}
		if err != nil {
			return err
		}
		c := &change{q: q, catalog: snapshot, session: session, now: s.now().In(s.location), alarm: s.alarm()}
		if err := c.reload(ctx); err != nil {
			return err
		}
		before := c.entries
		if err := act(c); err != nil {
			return err
		}
		return c.settle(ctx, before)
	})
	if err == nil {
		s.changed(queueID)
	}
	return err
}

func (c *change) reload(ctx context.Context) (err error) {
	c.entries, err = c.q.ListEntries(ctx, []int32{c.session.ID})
	return err
}

func (c *change) state() State { return State(c.session.Status) }

func (c *change) slots() []Slot { return slotsOf(c.entries) }

func slotsOf(entries []db.ListEntriesRow) []Slot {
	slots := make([]Slot, len(entries))
	for i, entry := range entries {
		slots[i] = Slot{ID: entry.ID, UserID: value(entry.UserID), Position: int(value(entry.Position)),
			Coursework: entry.CourseworkPriority, AtTeacher: entry.AtTeacher}
	}
	return slots
}

func (c *change) ids() []int32 {
	ids := make([]int32, len(c.entries))
	for i, entry := range c.entries {
		ids[i] = entry.ID
	}
	return ids
}

// reorder — єдине місце, де розставляються позиції: 1..N без пропусків.
func (c *change) reorder(ctx context.Context, ids []int32) error {
	if err := c.q.ClearPositions(ctx, c.session.ID); err != nil {
		return err
	}
	return c.q.SetPositions(ctx, ids)
}

// own знаходить запис студента і перевіряє, що екран не застарів.
func (c *change) own(userID int32, ref Ref) (db.ListEntriesRow, error) {
	for _, entry := range c.entries {
		if value(entry.UserID) == userID {
			return entry, checkRevision(entry, ref)
		}
	}
	return db.ListEntriesRow{}, apperr.New(apperr.NotFound, "Ви не записані в цю чергу.")
}

// entry знаходить студента для дії координатора.
func (c *change) entry(ref Ref) (db.ListEntriesRow, error) {
	for _, entry := range c.entries {
		if entry.ID == ref.ID && entry.UserID != nil {
			return entry, checkRevision(entry, ref)
		}
	}
	return db.ListEntriesRow{}, apperr.New(apperr.NotFound, "Запис не знайдено або він уже неактивний.")
}

func checkRevision(entry db.ListEntriesRow, ref Ref) error {
	if entry.ID != ref.ID || entry.EntryRevision != ref.Revision {
		return stale()
	}
	return nil
}

func stale() error {
	return apperr.WithCode(apperr.Conflict, "stale", "Черга вже змінилася. Перегляньте її ще раз.")
}

// close прибирає запис з активної черги, зберігаючи його в історії.
func (c *change) close(ctx context.Context, id int32, status string) error {
	if err := c.endTurn(ctx, id); err != nil {
		return err
	}
	if err := c.q.CloseEntry(ctx, db.CloseEntryParams{ID: id, Status: status}); err != nil {
		return err
	}
	return c.reorder(ctx, slices.DeleteFunc(c.ids(), func(other int32) bool { return other == id }))
}

func (c *change) moveToEnd(ctx context.Context, id int32) error {
	ids, err := Move(c.ids(), id, len(c.entries))
	if err != nil {
		return err
	}
	if err := c.endTurn(ctx, id); err != nil {
		return err
	}
	if err := c.q.ResetEntryPriority(ctx, id); err != nil {
		return err
	}
	return c.reorder(ctx, ids)
}

func (c *change) endTurn(ctx context.Context, id int32) error {
	return c.q.EndTurn(ctx, db.EndTurnParams{Token: newToken(), EntryID: id})
}

func value(pointer *int32) int32 {
	if pointer == nil {
		return 0
	}
	return *pointer
}

func readLabs(raw *string) []int {
	labs := []int{}
	if raw != nil {
		// Пошкоджений список в одному записі не повинен закривати доступ до всієї черги.
		_ = json.Unmarshal([]byte(*raw), &labs)
	}
	return labs
}

func writeLabs(labs []int) string {
	raw, _ := json.Marshal(labs)
	return string(raw)
}
