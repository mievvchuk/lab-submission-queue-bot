package recognition

import (
	"testing"
	"time"
)

func TestReadNotice(t *testing.T) {
	sent := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	for text, want := range map[string]string{
		"Завтра 4 пара за розкладом 1 пари вівторка":                    "2026-12-25",
		"сьогодні третя пара проводиться за розкладом 1 пари понеділка": "2026-12-24",
		"Післязавтра у ТЕСТ-123 2 пара по розкладу 3 пари середи":       "2026-12-26",
		"28.12.2026 4 пара за розкладом 1 пари вівторка":                "2026-12-28",
		"2026-12-28: 4 пара за розкладом 1 пари вівторка":               "2026-12-28",
		"Завтра 4 пара ІНШ-321 за розкладом 1 пари вівторка":            "",
		"31.02.2026 4 пара за розкладом 1 пари вівторка":                "",
		"Завтра 4 пара за розкладом 1 пари, 5 пара за розкладом 2 пари": "",
	} {
		if !IsNotice(text) {
			t.Errorf("%q is a notice", text)
		}
		if table, err := ReadNotice(text, "ТЕСТ-123", sent); table.Date != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q, %v", text, table.Date, err)
		}
	}
	for _, text := range []string{"Завтра пар немає", "Яка завтра 4 пара за розкладом?", "/tomorrow"} {
		if IsNotice(text) {
			t.Errorf("%q is not a notice", text)
		}
	}
}
