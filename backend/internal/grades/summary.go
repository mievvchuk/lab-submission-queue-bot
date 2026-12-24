// Package grades — особистий журнал студента: оцінки, атестації та прогрес лабораторних.
package grades

import (
	"math"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
)

// Види записів журналу.
const (
	KindWork        = "lab"
	KindAttestation = "attestation"
	KindSemester    = "semester"
	KindExam        = "exam"
	KindCredit      = "credit" // 1 — зараховано, 0 — не зараховано.
)

const MaxGrade = 5

// Round округлює неокруглене середнє до цілої оцінки: 4,49 → 4, 4,50 → 5.
func Round(mean float64) int { return int(math.Floor(mean + 0.5)) }

// Attestation розділяє три різні числа: середнє, автоматичну оцінку та фактичний результат.
type Attestation struct {
	Number    int      `json:"number"`
	Average   *float64 `json:"average"`   // Середнє наявних оцінок. Відсутня оцінка — не нуль.
	Automatic *int     `json:"automatic"` // Округлене середнє.
	Actual    *int     `json:"actual"`    // Те, що студент отримав насправді.
	Filled    int      `json:"filled"`
	Total     int      `json:"total"`
}

type cell struct {
	kind         string
	number, part int
	grade        float64
}

// summarize рахує обидві атестації предмета окремо. Оцінка за курсову входить до другої.
func summarize(subject catalog.GradeSubject, cells []cell, hasCoursework bool, coursework *float64) []Attestation {
	if subject.CourseworkFor != "" {
		return []Attestation{}
	}
	result := []Attestation{{Number: 1}, {Number: 2}}
	sums := [2]float64{}
	add := func(index int, grade float64) {
		sums[index] += grade
		result[index].Filled++
	}
	for _, work := range subject.Works {
		half := work.Attestation - 1
		result[half].Total += work.Parts
		if work.OptionalLast {
			result[half].Total--
		}
		for _, cell := range cells {
			if cell.kind == KindWork && cell.number == work.Number {
				add(half, cell.grade)
			}
		}
	}
	if hasCoursework {
		result[1].Total++
		if coursework != nil {
			add(1, *coursework)
		}
	}
	for i := range result {
		item := &result[i]
		if item.Filled > 0 {
			mean := sums[i] / float64(item.Filled)
			automatic := Round(mean)
			item.Average, item.Automatic = &mean, &automatic
		}
		item.Total = max(item.Total, item.Filled)
		for _, cell := range cells {
			if cell.kind == KindAttestation && cell.number == item.Number {
				actual := int(cell.grade)
				item.Actual = &actual
			}
		}
	}
	return result
}
