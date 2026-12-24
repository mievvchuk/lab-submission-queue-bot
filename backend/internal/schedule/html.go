package schedule

import (
	"fmt"
	"html"
	"strings"
	"time"
)

// HTML — розклад дня для повідомлення Telegram.
func (d Day) HTML() string {
	date, _ := time.Parse(time.DateOnly, d.Date)
	text := fmt.Sprintf("<b>%s, %s</b> · %s", d.Name, date.Format("02.01"), d.Week)
	if d.Instead != "" {
		text += "\nЗа розкладом: " + d.Instead
	}
	if len(d.Lessons) == 0 {
		return text + "\nПар немає."
	}
	for _, lesson := range d.Lessons {
		line := fmt.Sprintf("%s · %s", lesson.Start, html.EscapeString(lesson.Subject))
		if lesson.Cancelled {
			line = "<s>" + line + "</s> · скасовано"
		} else if lesson.Replacement {
			line += " · заміна"
		}
		text += "\n" + line
		if details := strings.Trim(lesson.Room+" · "+lesson.Teacher, " ·"); details != "" && !lesson.Cancelled {
			text += "\n<i>" + html.EscapeString(details) + "</i>"
		}
	}
	return text
}
