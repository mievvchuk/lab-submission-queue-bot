// Package semester визначає семестр: перший триває з вересня до січня, другий — з лютого до серпня.
package semester

import (
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
)

// Semester — навчальний рік, що почався в Year, і номер семестру в ньому.
type Semester struct {
	Year   int
	Number int
}

// Of повертає семестр для дати в часовому поясі групи.
func Of(moment time.Time) Semester {
	switch month := moment.Month(); {
	case month >= time.September:
		return Semester{moment.Year(), 1}
	case month == time.January:
		return Semester{moment.Year() - 1, 1}
	default:
		return Semester{moment.Year() - 1, 2}
	}
}

var format = regexp.MustCompile(`^(\d{4})-(\d{4}):([12])$`)

// Parse читає запис на зразок «2026-2027:1».
func Parse(text string) (Semester, error) {
	parts := format.FindStringSubmatch(text)
	if parts != nil {
		year, _ := strconv.Atoi(parts[1])
		next, _ := strconv.Atoi(parts[2])
		number, _ := strconv.Atoi(parts[3])
		if next == year+1 {
			return Semester{year, number}, nil
		}
	}
	return Semester{}, apperr.New(apperr.Invalid, "Невідомий семестр.")
}

func (s Semester) String() string { return fmt.Sprintf("%d-%d:%d", s.Year, s.Year+1, s.Number) }

func (s Semester) Label() string {
	return fmt.Sprintf("%d семестр, %d/%d", s.Number, s.Year, s.Year+1)
}

// Start — перший день семестру.
func (s Semester) Start(location *time.Location) time.Time {
	if s.Number == 1 {
		return time.Date(s.Year, time.September, 1, 0, 0, 0, 0, location)
	}
	return time.Date(s.Year+1, time.February, 1, 0, 0, 0, 0, location)
}
