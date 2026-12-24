// Package queue містить правила електронної черги. Бот і HTTP API викликають той самий Service.
package queue

import "github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"

// State — стан черги. Пауза зупиняє запис і виклики, закриття зупиняє лише запис.
type State string

const (
	Open     State = "open"
	Paused   State = "paused"
	Closed   State = "closed"
	Archived State = "archived"
)

type Action string

const (
	Pause   Action = "pause"
	Resume  Action = "resume"
	Close   Action = "close"
	Archive Action = "archive"
)

var stateLabels = map[State]string{
	Open: "Запис відкрито", Paused: "Призупинено", Closed: "Запис закрито", Archived: "В архіві",
}

func (s State) Label() string { return stateLabels[s] }

var transitions = map[Action]struct {
	from []State
	to   State
}{
	Pause:   {[]State{Open, Closed}, Paused},
	Resume:  {[]State{Paused, Closed}, Open},
	Close:   {[]State{Open, Paused}, Closed},
	Archive: {[]State{Open, Paused, Closed}, Archived},
}

// Next повертає новий стан. Повторне натискання — не помилка: стан просто не змінюється.
func (s State) Next(action Action) (State, error) {
	rule, known := transitions[action]
	if !known {
		return s, apperr.New(apperr.Invalid, "Невідома дія з чергою.")
	}
	if s == rule.to && s != Archived {
		return s, nil
	}
	for _, from := range rule.from {
		if s == from {
			return rule.to, nil
		}
	}
	return s, apperr.New(apperr.Conflict, "Ця черга вже недоступна для цієї дії.")
}

// CanJoin пояснює, чому записатися не можна.
func (s State) CanJoin() error {
	switch s {
	case Open:
		return nil
	case Paused:
		return apperr.New(apperr.Conflict, "Чергу призупинено. Записатися можна буде після відновлення.")
	case Closed:
		return apperr.New(apperr.Conflict, "Запис у цю чергу закрито.")
	default:
		return apperr.New(apperr.NotFound, "Ця черга вже завершена або недоступна.")
	}
}

// Status — стан запису, який бачить студент.
type Status string

const (
	Waiting    Status = "waiting"
	Called     Status = "called"
	InProgress Status = "in_progress"
	Completed  Status = "completed"
	Skipped    Status = "skipped"
	Cancelled  Status = "cancelled"
)

var statusLabels = map[Status]string{
	Waiting: "Очікує", Called: "Ваша черга", InProgress: "Здає роботу",
	Completed: "Завершено", Skipped: "Пропущено", Cancelled: "Скасовано",
}

func (s Status) Label() string { return statusLabels[s] }

// StatusOf зводить два збережені стани (запису в черзі та присутності на парі) до одного зрозумілого.
func StatusOf(entryStatus string, turn Turn) Status {
	switch entryStatus {
	case "completed", "transferred":
		return Completed
	case "left", "removed":
		return Cancelled
	}
	switch turn {
	case TurnCalled:
		return Called
	case TurnServing:
		return InProgress
	case TurnSkipped, TurnAbsent, TurnNotReady:
		return Skipped
	default:
		return Waiting
	}
}
