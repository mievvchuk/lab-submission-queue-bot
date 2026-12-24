package imports

import (
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
)

const maxBody = 3500 // Telegram приймає до 4096 символів разом із розміткою.

func escape(text string) string { return html.EscapeString(text) }

// HTML — чернетка для перевірки в Telegram.
func (i Import) HTML() string {
	date := i.Date
	if day, err := time.Parse(time.DateOnly, i.Date); err == nil {
		date = day.Format("02.01.2006")
	}
	text := "📷 <b>Перевірте заміни на " + escape(date) + "</b>"
	if i.Source != "" {
		text += "\n" + `<a href="` + escape(i.Source) + `">Допис у каналі</a>`
	}
	if len(i.Replacements) == 0 {
		text += "\n\nДля групи замін немає."
	}
	for index, change := range i.Replacements {
		when := change.Time
		if when == "" {
			when = fmt.Sprintf("%d пара", change.Pair)
		}
		line := "\n\n<b>" + when + "</b> · " + escape(change.Subject)
		if details := strings.Trim(change.Room+" · "+change.Teacher, " ·—"); details != "" {
			line += "\n<i>" + escape(details) + "</i>"
		}
		if change.Note != "" {
			line += "\n📝 " + escape(change.Note)
		}
		if len([]rune(text+line)) > maxBody {
			text += fmt.Sprintf("\n\n…і ще %d. Повний перелік — у Mini App.", len(i.Replacements)-index)
			break
		}
		text += line
	}
	if i.Existing > 0 {
		text += fmt.Sprintf("\n\nНа цей день уже збережено замін: %d. Публікація повністю замінить їх.", i.Existing)
	}
	if i.Problem != "" {
		text += "\n\n⚠️ " + escape(i.Problem)
	}
	return text
}

// Buttons: опублікувати з чату можна лише чернетку без зауважень.
func (i Import) Buttons() [][]notifications.Button {
	var rows [][]notifications.Button
	if i.Problem == "" {
		rows = append(rows, []notifications.Button{{Text: "✅ Опублікувати й повідомити групу", Data: "iy:" + i.ID + ":" + i.Revision}})
	}
	return append(rows, []notifications.Button{{Text: "✏️ Виправити", App: "schedule/edit"}, {Text: "❌ Відхилити", Data: "in:" + i.ID + ":" + i.Revision}})
}
