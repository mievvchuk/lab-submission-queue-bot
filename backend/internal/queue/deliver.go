package queue

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
)

const retrySeconds = 60

var turnTexts = map[string]string{
	"presence":        "Розпочато здачу. Ви вже на місці? На відповідь є 10 хвилин. Викликаємо за порядком черги серед присутніх, місце збережеться за будь-якої відповіді.",
	"call":            "🔔 <b>Ваша черга.</b> Готові здавати зараз? На відповідь є 10 хвилин. Без відповіді тимчасово викличемо наступного, ваше місце збережеться.",
	"warning":         "⏳ Перед вами двоє людей. Готуйтеся до здачі, відповідати не потрібно.",
	"reminder":        "Час запізнення минув. Ви вже прийшли? На відповідь є 10 хвилин.",
	"skipped":         "Відповіді не було, тому вас тимчасово пропущено. Місце збережено: коли прийдете, підтвердьте присутність.",
	"finish_reminder": "⏰ Запланований час минув. Ви вже завершили чи ще здаєте? На відповідь є 10 хвилин. Роботи автоматично не зараховуються.",
	"turn_timeout":    "Відповіді не було, тому вас тимчасово пропущено. Місце та нездані роботи збережено.",
	"turn_extended":   "Додатковий час підтверджено. Нагадаємо, коли він мине.",
}

// Після доставки цих повідомлень починається відлік часу на відповідь.
var awaitsAnswer = map[string]bool{"presence": true, "call": true, "reminder": true, "finish_reminder": true}

// DeliverTurns надсилає виклики поточних здач. Застарілі повідомлення не надсилаються.
func (s *Service) DeliverTurns(ctx context.Context, sender notifications.Sender) error {
	due, err := s.base.ListDueTurnMessages(ctx, s.now().Unix())
	if err != nil {
		return err
	}
	for _, item := range due {
		if s.alarm() {
			return nil
		}
		if err := s.deliverTurn(ctx, sender, item.ID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) deliverTurn(ctx context.Context, sender notifications.Sender, id int32) error {
	now := s.now().Unix()
	event, err := s.base.ClaimTurnMessage(ctx, db.ClaimTurnMessageParams{ID: id, Now: now, RetryAt: now + retrySeconds})
	if database.Missing(err) {
		return nil
	}
	if err != nil {
		return err
	}
	turn, err := s.base.GetTurnForMessage(ctx, db.GetTurnForMessageParams{ID: event.AttendanceID, Now: now})
	if database.Missing(err) || err == nil && turn.Revision != event.Revision {
		return s.base.FinishTurnMessage(ctx, id)
	}
	if err != nil {
		return err
	}
	snapshot, err := s.catalog.Get(ctx)
	if err != nil {
		return err
	}
	text, known := turnTexts[event.Kind]
	if !known {
		text = Turn(turn.State).Label() + ". Місце збережено."
	}
	message := notifications.Message{TelegramID: turn.TelegramID, Buttons: TurnButtons(turn.SessionID, turn.Token, Turn(turn.State))}
	subject, teacher := snapshot.Names(turn.SubjectID, turn.TeacherID)
	message.Body = title(subject, teacher, turn.QueueType) + "\n\n" + text
	if event.Kind == "warning" {
		message.Buttons = openButton(turn.SessionID)
	}

	err = notifications.ErrUnreachable
	if turn.TelegramID > 0 {
		err = sender.Send(ctx, message)
	}
	var delay notifications.Delay
	switch {
	case errors.As(err, &delay):
		return s.base.DelayTurnMessage(ctx, db.DelayTurnMessageParams{ID: id, RetryAt: now + int64(delay.After/time.Second) + 1})
	case errors.Is(err, notifications.ErrUnreachable):
		// Студент не дізнається про виклик, тому не змушуємо групу чекати на нього.
		if err := s.arm(ctx, turn.ID, event, s.now()); err != nil {
			return err
		}
	case err != nil:
		return nil // ClaimTurnMessage уже запланував повторну спробу.
	default:
		if err := s.arm(ctx, turn.ID, event, s.now().Add(responseSeconds*time.Second)); err != nil {
			return err
		}
	}
	return s.base.FinishTurnMessage(ctx, id)
}

func (s *Service) arm(ctx context.Context, turnID int32, event db.LessonMessage, deadline time.Time) error {
	if !awaitsAnswer[event.Kind] {
		return nil
	}
	return s.base.ArmDeadline(ctx, db.ArmDeadlineParams{ID: turnID, Revision: event.Revision, Deadline: deadline.Unix()})
}

// TurnButtons — можливі відповіді студента для його поточного стану.
func TurnButtons(queueID int32, token string, state Turn) [][]notifications.Button {
	row := func(text, action string) []notifications.Button {
		return []notifications.Button{{Text: text, Data: fmt.Sprintf("qa:%d:%s:%s", queueID, token, action)}}
	}
	present, skip := row("📍 Я на місці", TurnActionPresent), row("⏭ Не готовий, пропустити", TurnActionSkip)
	switch state {
	case TurnCalled:
		return [][]notifications.Button{row("✅ Готовий здавати", TurnActionReady), skip}
	case TurnServing:
		return [][]notifications.Button{
			{{Text: "✅ Здав(-ла)", Data: fmt.Sprintf("qd:%d", queueID)}},
			row("⏱ Ще 10 хвилин", TurnActionExtend+"10"),
		}
	case TurnPresent:
		return [][]notifications.Button{skip}
	case TurnSkipped, TurnNotReady, TurnAbsent:
		return [][]notifications.Button{row("🙋 Уже готовий(-а)", TurnActionPresent)}
	default:
		return [][]notifications.Button{present, row("⏳ Запізнююсь на 10 хв", TurnActionLate+"10"), row("❌ Сьогодні не буду", TurnActionAbsent)}
	}
}
