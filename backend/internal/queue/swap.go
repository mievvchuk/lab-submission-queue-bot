package queue

import (
	"context"
	"fmt"
	"html"
	"slices"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const swapLifetime = 10 * time.Minute

// Бажання обмінятися місцями.
const (
	WishHigher = "higher"
	WishLower  = "lower"
)

// Swap — активна пропозиція обміну.
type Swap struct {
	Token     string    `json:"token"`
	QueueID   int32     `json:"queueId"`
	Name      string    `json:"name"`
	Mine      int       `json:"myPosition"`
	Theirs    int       `json:"theirPosition"`
	Outgoing  bool      `json:"outgoing"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// OfferSwap пропонує іншому студенту помінятися місцями. Без його згоди нічого не змінюється.
func (s *Service) OfferSwap(ctx context.Context, student students.Student, queueID int32, own, target Ref) error {
	return s.update(ctx, queueID, func(c *change) error {
		mine, err := c.own(student.ID, own)
		if err != nil {
			return err
		}
		other, err := c.entry(target)
		if err != nil {
			return err
		}
		if mine.ID == other.ID {
			return apperr.New(apperr.Invalid, "Оберіть іншого студента.")
		}
		if *other.TelegramID <= 0 {
			return apperr.New(apperr.Conflict, "Цей студент ще не користується ботом і не зможе відповісти.")
		}
		if err := c.q.ExpireSwaps(ctx, pythonTime(c.now)); err != nil {
			return err
		}
		token := newToken()
		_, err = c.q.InsertSwap(ctx, db.InsertSwapParams{
			Token: token, SessionID: queueID, SenderEntryID: mine.ID, TargetEntryID: other.ID,
			SenderUserID: *mine.UserID, TargetUserID: *other.UserID,
			SenderRevision: mine.EntryRevision, TargetRevision: other.EntryRevision,
			SenderPosition: *mine.Position, TargetPosition: *other.Position,
			PairLeft: min(*mine.UserID, *other.UserID), PairRight: max(*mine.UserID, *other.UserID),
			ExpiresAt: pythonTime(c.now.Add(swapLifetime)),
		})
		if database.Missing(err) {
			return apperr.New(apperr.Conflict, "Запит між вами вже активний. На відповідь є 10 хвилин.")
		}
		if err != nil {
			return err
		}
		return notifications.Queue(ctx, c.q, notifications.Message{
			TelegramID: *other.TelegramID, Key: "swap:" + token,
			Body: fmt.Sprintf("🔁 <b>%s</b> пропонує обмін: місце №%d на ваше №%d.\n\n%s\n\nНа відповідь є 10 хвилин.",
				html.EscapeString(student.Name), *mine.Position, *other.Position, c.title()),
			Buttons: [][]notifications.Button{{{Text: "✅ Обмінятися", Data: "sa:" + token}, {Text: "Відмовитися", Data: "sd:" + token}}},
		})
	})
}

// AnswerSwap приймає або відхиляє пропозицію. Відповісти може лише її адресат.
func (s *Service) AnswerSwap(ctx context.Context, student students.Student, token string, accept bool) (int32, error) {
	swap, err := s.base.GetSwap(ctx, token)
	if database.Missing(err) || err == nil && swap.TargetUserID != student.ID {
		return 0, apperr.New(apperr.NotFound, "Цієї пропозиції немає або вона призначена іншому студенту.")
	}
	if err != nil {
		return 0, err
	}
	var refused error // Закриття застарілої пропозиції треба зберегти, навіть якщо обмін не відбувся.
	err = s.update(ctx, swap.SessionID, func(c *change) error {
		swap, err := c.q.GetSwap(ctx, token)
		if err != nil {
			return err
		}
		if swap.Status != "pending" || swap.ExpiresAt <= pythonTime(c.now) {
			refused = apperr.New(apperr.Conflict, "Час на відповідь минув або пропозицію вже закрито.")
			return c.q.ExpireSwaps(ctx, pythonTime(c.now))
		}
		status, answer := "declined", "відмовився(-лась) від обміну."
		if accept {
			if status, answer, refused, err = c.acceptSwap(ctx, swap); err != nil {
				return err
			}
		}
		if err := c.q.SetSwapStatus(ctx, db.SetSwapStatusParams{ID: swap.ID, Status: status}); err != nil || refused != nil {
			return err
		}
		sender := slices.IndexFunc(c.entries, func(e db.ListEntriesRow) bool { return e.ID == swap.SenderEntryID })
		if sender < 0 || c.entries[sender].TelegramID == nil {
			return nil
		}
		return notifications.Queue(ctx, c.q, notifications.Message{
			TelegramID: *c.entries[sender].TelegramID, Key: "swap-answer:" + token,
			Body: fmt.Sprintf("🔁 %s %s\n\n%s", html.EscapeString(student.Name), answer, c.title()), Buttons: openButton(c.session.ID),
		})
	})
	if err != nil {
		return swap.SessionID, err
	}
	return swap.SessionID, refused
}

func (c *change) acceptSwap(ctx context.Context, swap db.SwapRequest) (status, answer string, refused, err error) {
	unchanged := func(ref Ref, userID, position int32) bool {
		entry, err := c.entry(ref)
		return err == nil && *entry.UserID == userID && *entry.Position == position
	}
	if !unchanged(Ref{swap.SenderEntryID, swap.SenderRevision}, swap.SenderUserID, swap.SenderPosition) ||
		!unchanged(Ref{swap.TargetEntryID, swap.TargetRevision}, swap.TargetUserID, swap.TargetPosition) {
		return "cancelled", "", apperr.New(apperr.Conflict, "Черга змінилася. Потрібна нова пропозиція обміну."), nil
	}
	ids := c.ids()
	left, right := slices.Index(ids, swap.SenderEntryID), slices.Index(ids, swap.TargetEntryID)
	ids[left], ids[right] = ids[right], ids[left]
	if err := c.reorder(ctx, ids); err != nil {
		return "", "", nil, err
	}
	for _, id := range []int32{swap.SenderEntryID, swap.TargetEntryID} {
		if err := c.q.SetSwapWish(ctx, db.SetSwapWishParams{ID: id}); err != nil {
			return "", "", nil, err
		}
	}
	return "accepted", fmt.Sprintf("погодився(-лась) на обмін. Ваше нове місце — №%d.", swap.TargetPosition), nil, nil
}

// SetWish показує іншим, що студент хоче стати вище або нижче. Порожнє бажання знімає позначку.
func (s *Service) SetWish(ctx context.Context, student students.Student, queueID int32, ref Ref, wish string) error {
	if wish != "" && wish != WishHigher && wish != WishLower {
		return apperr.New(apperr.Invalid, "Невідоме бажання обміну.")
	}
	return s.update(ctx, queueID, func(c *change) error {
		mine, err := c.own(student.ID, ref)
		if err != nil {
			return err
		}
		if wish == "" {
			return c.q.SetSwapWish(ctx, db.SetSwapWishParams{ID: mine.ID})
		}
		if err := c.q.SetSwapWish(ctx, db.SetSwapWishParams{ID: mine.ID, SwapWish: &wish}); err != nil {
			return err
		}
		return c.suggestSwaps(ctx, mine, wish)
	})
}

// suggestSwaps підказує обмін тим, чиє бажання протилежне і хто не вимкнув такі підказки.
func (c *change) suggestSwaps(ctx context.Context, mine db.ListEntriesRow, wish string) error {
	opposite, ahead := WishLower, true
	if wish == WishLower {
		opposite, ahead = WishHigher, false
	}
	for _, other := range people(c.entries) {
		if other.SwapWish == nil || *other.SwapWish != opposite || (*other.Position < *mine.Position) != ahead {
			continue
		}
		user, err := c.q.LockUser(ctx, *other.UserID)
		if err != nil {
			return err
		}
		if !user.NotifySwaps {
			continue
		}
		err = notifications.Queue(ctx, c.q, notifications.Message{
			TelegramID: user.TelegramID, Key: fmt.Sprintf("wish:%d:%d:%s", mine.ID, other.ID, c.now.Format(time.DateOnly)),
			Body: fmt.Sprintf("💡 Можливий обмін місцями: <b>%s</b> (№%d) шукає протилежне до вашого бажання.\n\n%s",
				html.EscapeString(*mine.FullName), *mine.Position, c.title()),
			Buttons: [][]notifications.Button{{{Text: "🔁 Запропонувати обмін",
				Data: fmt.Sprintf("so:%d:%d:%d:%d:%d", c.session.ID, other.ID, other.EntryRevision, mine.ID, mine.EntryRevision)}}},
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// Swaps — активні пропозиції студента, вхідні та вихідні.
func (s *Service) Swaps(ctx context.Context, student students.Student) ([]Swap, error) {
	rows, err := s.base.ListPendingSwaps(ctx, db.ListPendingSwapsParams{TelegramID: student.TelegramID, Now: pythonTime(s.now())})
	result := make([]Swap, 0, len(rows))
	for _, row := range rows {
		swap := Swap{Token: row.Token, QueueID: row.SessionID, Name: row.SenderName, Outgoing: row.Outgoing,
			Mine: int(row.TargetPosition), Theirs: int(row.SenderPosition)}
		if row.Outgoing {
			swap.Name, swap.Mine, swap.Theirs = row.TargetName, swap.Theirs, swap.Mine
		}
		swap.ExpiresAt, _ = time.Parse(time.RFC3339, row.ExpiresAt)
		result = append(result, swap)
	}
	return result, err
}
