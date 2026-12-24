// Package schedule відповідає за розклад групи: пари, заміни та робочі суботи.
package schedule

import "time"

// Pair — час пари протягом дня.
type Pair struct {
	Number     int
	Start, End string
}

var Pairs = []Pair{
	{1, "08:30", "09:50"}, {2, "10:00", "11:20"}, {3, "11:50", "13:10"}, {4, "13:20", "14:40"}, {5, "14:50", "16:10"},
}

// Slot повертає початок і кінець пари певного дня.
func Slot(day time.Time, number int) (begin, end time.Time, ok bool) {
	for _, pair := range Pairs {
		if pair.Number == number {
			return at(day, pair.Start), at(day, pair.End), true
		}
	}
	return time.Time{}, time.Time{}, false
}

// Current повертає номер пари, яка триває зараз, або 0.
func Current(now time.Time) int {
	for _, pair := range Pairs {
		if !now.Before(at(now, pair.Start)) && now.Before(at(now, pair.End)) {
			return pair.Number
		}
	}
	return 0
}

func at(day time.Time, clock string) time.Time {
	moment, _ := time.Parse("15:04", clock)
	return time.Date(day.Year(), day.Month(), day.Day(), moment.Hour(), moment.Minute(), 0, 0, day.Location())
}
