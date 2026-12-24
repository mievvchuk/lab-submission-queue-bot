package queue

import (
	"slices"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
)

// MaxPosition — найбільший номер місця в черзі.
const MaxPosition = 100

// Slot — місце в черзі. UserID 0 означає вільне місце.
type Slot struct {
	ID         int32
	UserID     int32
	Position   int
	Coursework bool
	AtTeacher  bool
}

func (s Slot) Vacant() bool { return s.UserID == 0 }

// Placement каже, куди поставити студента: зайняти наявне вільне місце ReuseID
// або створити запис на Position і додати перед ним Padding вільних місць.
type Placement struct {
	ReuseID  int32
	Position int
	Padding  int
}

// PlaceLast ставить у кінець, навіть якщо всередині є вільні місця.
func PlaceLast(slots []Slot) (Placement, error) {
	last := lastPosition(slots)
	if last >= MaxPosition {
		return Placement{}, apperr.New(apperr.Conflict, "У кінці черги немає місця. Оберіть вільний номер від 1 до %d.", MaxPosition)
	}
	return Placement{Position: last + 1}, nil
}

// PlaceAt дає студенту обрати будь-який вільний номер. Зсувати інших не можна.
func PlaceAt(slots []Slot, position int) (Placement, error) {
	if err := validPosition(position); err != nil {
		return Placement{}, err
	}
	for _, slot := range slots {
		if slot.Position != position {
			continue
		}
		if !slot.Vacant() {
			return Placement{}, apperr.New(apperr.Conflict, "Місце №%d уже зайняте. Оберіть інший вільний номер.", position)
		}
		return Placement{ReuseID: slot.ID, Position: position}, nil
	}
	return Placement{Position: position, Padding: position - lastPosition(slots) - 1}, nil
}

// CourseworkIndex — місце студента з курсовою: після тих, кого вже викликано, і після інших курсових.
func CourseworkIndex(slots []Slot) int {
	index := 0
	for i, slot := range slots {
		if !slot.AtTeacher && !slot.Coursework {
			break
		}
		index = i + 1
	}
	return index
}

// Insert повертає новий порядок з id на вказаному індексі.
func Insert(ids []int32, index int, id int32) []int32 {
	return slices.Insert(slices.Clone(ids), index, id)
}

// Move переставляє запис на нову позицію (від 1), решта зберігає взаємний порядок.
func Move(ids []int32, id int32, position int) ([]int32, error) {
	if position < 1 || position > len(ids) {
		return nil, apperr.New(apperr.Invalid, "Позиція має бути від 1 до %d.", len(ids))
	}
	rest := slices.DeleteFunc(slices.Clone(ids), func(other int32) bool { return other == id })
	if len(rest) != len(ids)-1 {
		return nil, apperr.New(apperr.NotFound, "Запис не знайдено або він уже неактивний.")
	}
	return slices.Insert(rest, position-1, id), nil
}

// Occupied рахує студентів без вільних місць.
func Occupied(slots []Slot) int {
	count := 0
	for _, slot := range slots {
		if !slot.Vacant() {
			count++
		}
	}
	return count
}

// PeopleAhead рахує студентів перед записом. Вільні місця не є людьми.
func PeopleAhead(slots []Slot, id int32) (int, bool) {
	ahead := 0
	for _, slot := range slots {
		if slot.ID == id {
			return ahead, true
		}
		if !slot.Vacant() {
			ahead++
		}
	}
	return 0, false
}

func lastPosition(slots []Slot) int {
	last := 0
	for _, slot := range slots {
		last = max(last, slot.Position)
	}
	return last
}

func validPosition(position int) error {
	if position < 1 || position > MaxPosition {
		return apperr.New(apperr.Invalid, "Оберіть вільний номер від 1 до %d.", MaxPosition)
	}
	return nil
}
