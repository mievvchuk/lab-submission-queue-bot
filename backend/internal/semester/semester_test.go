package semester

import (
	"testing"
	"time"
)

func TestOf(t *testing.T) {
	cases := map[string]string{
		"2026-08-31": "2025-2026:2", "2026-09-01": "2026-2027:1", "2026-12-31": "2026-2027:1",
		"2027-01-31": "2026-2027:1", "2027-02-01": "2026-2027:2",
	}
	for day, want := range cases {
		moment, _ := time.Parse(time.DateOnly, day)
		current := Of(moment)
		if current.String() != want {
			t.Errorf("%s: got %s, want %s", day, current, want)
		}
		if start := current.Start(time.UTC); start.After(moment) || Of(start) != current {
			t.Errorf("%s: semester start %s is outside the semester", day, start)
		}
		if parsed, err := Parse(want); err != nil || parsed != current {
			t.Errorf("Parse(%s) = %v, %v", want, parsed, err)
		}
	}
	for _, wrong := range []string{"", "2026-2028:1", "2026-2027:3", "2026-2027:1 "} {
		if _, err := Parse(wrong); err == nil {
			t.Errorf("%q must be rejected", wrong)
		}
	}
}
