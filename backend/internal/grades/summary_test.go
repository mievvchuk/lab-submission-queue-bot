package grades

import (
	"testing"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
)

func TestRound(t *testing.T) {
	cases := map[float64]int{0: 0, 0.49: 0, 0.5: 1, 2.5: 3, 3.49: 3, 3.499999: 3, 3.5: 4, 4.49: 4, 4.4999: 4, 4.5: 5, 5: 5}
	for mean, want := range cases {
		if got := Round(mean); got != want {
			t.Errorf("Round(%v) = %d, want %d", mean, got, want)
		}
	}
}

func work(number int, grade float64) cell { return cell{KindWork, number, 1, grade} }

func TestSummarize(t *testing.T) {
	subject := catalog.GradeSubject{Works: []catalog.Work{
		{Number: 1, Parts: 1, Attestation: 1}, {Number: 2, Parts: 1, Attestation: 1}, {Number: 3, Parts: 1, Attestation: 1},
		{Number: 4, Parts: 2, OptionalLast: true, Attestation: 2},
	}}
	five := 5.0
	cases := []struct {
		name       string
		cells      []cell
		coursework *float64
		linked     bool
		mean       [2]float64 // -1 — немає.
		automatic  [2]int
		filled     [2]int
		total      [2]int
	}{
		{"empty is not zero", nil, nil, false, [2]float64{-1, -1}, [2]int{-1, -1}, [2]int{0, 0}, [2]int{3, 1}},
		{"missing grade is ignored", []cell{work(1, 5)}, nil, false, [2]float64{5, -1}, [2]int{5, -1}, [2]int{1, 0}, [2]int{3, 1}},
		{"real zero counts", []cell{work(1, 5), work(2, 0)}, nil, false, [2]float64{2.5, -1}, [2]int{3, -1}, [2]int{2, 0}, [2]int{3, 1}},
		{"no early rounding", []cell{work(1, 4), work(2, 4), work(3, 5)}, nil, false, [2]float64{13.0 / 3, -1}, [2]int{4, -1}, [2]int{3, 0}, [2]int{3, 1}},
		{"half rounds up", []cell{work(1, 4), work(2, 5)}, nil, false, [2]float64{4.5, -1}, [2]int{5, -1}, [2]int{2, 0}, [2]int{3, 1}},
		{"optional grade", []cell{work(4, 3), {KindWork, 4, 2, 4}}, nil, false, [2]float64{-1, 3.5}, [2]int{-1, 4}, [2]int{0, 2}, [2]int{3, 2}},
		{"coursework joins the second", []cell{work(4, 3)}, &five, true, [2]float64{-1, 4}, [2]int{-1, 4}, [2]int{0, 2}, [2]int{3, 2}},
		{"coursework is not graded yet", []cell{work(4, 3)}, nil, true, [2]float64{-1, 3}, [2]int{-1, 3}, [2]int{0, 1}, [2]int{3, 2}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for i, got := range summarize(subject, tc.cells, tc.linked, tc.coursework) {
				if (got.Average == nil) != (tc.mean[i] < 0) || got.Average != nil && (*got.Average != tc.mean[i] || *got.Automatic != tc.automatic[i]) {
					t.Errorf("attestation %d: average %v, automatic %v", i+1, got.Average, got.Automatic)
				}
				if got.Filled != tc.filled[i] || got.Total != tc.total[i] || got.Actual != nil {
					t.Errorf("attestation %d: %+v", i+1, got)
				}
			}
		})
	}
}

func TestActualResultDoesNotReplaceAverage(t *testing.T) {
	subject := catalog.GradeSubject{Works: []catalog.Work{{Number: 1, Parts: 1, Attestation: 1}}}
	first := summarize(subject, []cell{work(1, 3), {KindAttestation, 1, 1, 5}}, false, nil)[0]
	if *first.Average != 3 || *first.Automatic != 3 || *first.Actual != 5 {
		t.Errorf("the three values must stay separate: %+v", first)
	}
}
