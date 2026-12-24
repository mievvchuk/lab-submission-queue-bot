package queue

// Turn — стан студента на поточній здачі. Він не змінює збереженого місця в черзі.
type Turn string

const (
	TurnNone     Turn = ""
	TurnPending  Turn = "pending"
	TurnPresent  Turn = "present"
	TurnLate     Turn = "late"
	TurnAbsent   Turn = "absent"
	TurnNotReady Turn = "not_ready"
	TurnSkipped  Turn = "skipped"
	TurnCalled   Turn = "called"
	TurnServing  Turn = "serving"
)

var turnLabels = map[Turn]string{
	TurnPending:  "Присутність не підтверджена",
	TurnPresent:  "На місці, очікує виклику",
	TurnLate:     "Запізнюється, поки пропускаємо",
	TurnAbsent:   "На цій парі не буде",
	TurnNotReady: "Не готовий, тимчасово пропускаємо",
	TurnSkipped:  "Пропущено, місце збережене",
	TurnCalled:   "Викликано, підтверджує готовність",
	TurnServing:  "Зараз здає",
}

func (t Turn) Label() string { return turnLabels[t] }

// Busy означає, що студента вже викликано і нового викликати не можна.
func (t Turn) Busy() bool { return t == TurnCalled || t == TurnServing }

// Eligible — студент бере участь у поточному порядку виклику.
func (t Turn) Eligible() bool { return t == TurnPresent || t.Busy() }
