package bot

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/grades"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/schedule"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

// grades показує власний журнал: перелік предметів або один предмет (g:номер).
func (b *Bot) grades(ctx context.Context, r *request) error {
	journal, err := b.Grades.Journal(ctx, r.student, "")
	if err != nil {
		return err
	}
	if index := int(r.id(1)); index > 0 && index <= len(journal.Subjects) {
		return b.show(ctx, r, subjectText(journal.Subjects[index-1]), buttons{{app("✏️ Додати оцінку", "journal")}, {button("⬅️ Усі предмети", "g")}})
	}
	var rows buttons
	text := "📓 <b>Мої оцінки</b> · " + escape(journal.Period.Label) + "\nБачите лише ви."
	if len(journal.Subjects) == 0 {
		text += "\n\nПредметів ще немає."
	}
	for i, subject := range journal.Subjects {
		filled, total := 0, 0
		for _, item := range subject.Attestations {
			filled, total = filled+item.Filled, total+item.Total
		}
		rows = append(rows, []Button{button(fmt.Sprintf("%s · %d/%d", subject.Name, filled, total), "g", i+1)})
	}
	return b.show(ctx, r, text, append(rows, []Button{app("📱 Відкрити журнал", "journal")}))
}

func subjectText(subject grades.Subject) string {
	var text strings.Builder
	text.WriteString("📓 <b>" + escape(subject.Name) + "</b>")
	for _, item := range subject.Attestations {
		fmt.Fprintf(&text, "\n\n<b>Атестація %d</b> · оцінок %d з %d", item.Number, item.Filled, item.Total)
		if item.Average != nil {
			fmt.Fprintf(&text, "\nСереднє: %s", strings.Replace(fmt.Sprintf("%.2f", *item.Average), ".", ",", 1))
		}
		fmt.Fprintf(&text, "\nАвтоматом: %s · Отримано: %s", grade(item.Automatic), grade(item.Actual))
		for _, work := range subject.Works {
			if work.Attestation != item.Number {
				continue
			}
			parts := make([]string, len(work.Cells))
			for i, cell := range work.Cells {
				parts[i] = grade(cell.Grade)
			}
			fmt.Fprintf(&text, "\n%s: %s", escape(work.Title), strings.Join(parts, " / "))
		}
	}
	text.WriteString("\n")
	for _, result := range subject.Results {
		if result.Kind != "attestation" {
			fmt.Fprintf(&text, "\n%s: %s", escape(result.Title), grade(result.Grade))
		}
	}
	return text.String()
}

func grade(value *int) string {
	if value == nil {
		return "—" // Відсутня оцінка — не нуль.
	}
	return fmt.Sprint(*value)
}

func (b *Bot) labs(ctx context.Context, r *request) error {
	progress, err := b.Grades.Progress(ctx, r.student)
	if err != nil {
		return err
	}
	text := fmt.Sprintf("🧪 <b>Мої лабораторні</b>\nЗдано %d з %d", progress.Done, progress.Total)
	for _, subject := range progress.Subjects {
		text += fmt.Sprintf("\n\n<b>%s</b> · %d/%d\n", escape(subject.Name), subject.Done, subject.Total)
		for _, lab := range subject.Labs {
			mark := "▫️"
			if lab.Done {
				mark = "✅"
			}
			text += fmt.Sprintf("%s%d  ", mark, lab.Number)
		}
	}
	return b.show(ctx, r, text, buttons{{button("🕘 Історія здач", "h", 1)}})
}

func (b *Bot) history(ctx context.Context, r *request) error {
	page := max(int(r.id(1)), 1)
	items, more, err := b.Queues.History(ctx, r.student, page)
	if err != nil {
		return err
	}
	text := "🕘 <b>Історія</b>"
	if len(items) == 0 {
		text += "\nТут з'являться завершені записи."
	}
	for _, item := range items {
		text += fmt.Sprintf("\n\n<b>%s</b> · %s\n%s", escape(item.Subject), item.StatusLabel, item.JoinedAt.Format("02.01.2006"))
		if len(item.Labs) > 0 {
			text += " · ЛР " + join(item.Labs)
		}
	}
	var row []Button
	if page > 1 {
		row = append(row, button("◀️", "h", page-1))
	}
	if more {
		row = append(row, button("▶️", "h", page+1))
	}
	return b.show(ctx, r, text, buttons{row, {button("⬅️ Лабораторні", "l")}})
}

func (b *Bot) group(ctx context.Context, r *request) error {
	members, err := b.Students.Group(ctx, r.student)
	if err != nil {
		return err
	}
	text := fmt.Sprintf("👥 <b>%s</b> · %d", escape(b.Group), len(members))
	for i, member := range members {
		text += fmt.Sprintf("\n%d. %s", i+1, escape(member.Name))
		if member.Subgroup != 0 {
			text += fmt.Sprintf(" · %d підгр.", member.Subgroup)
		}
		if member.Role != "" {
			text += " · " + escape(member.Role)
		}
	}
	return b.show(ctx, r, text, nil)
}

var scheduleButtons = buttons{{button("Сьогодні", "d"), button("Завтра", "d1"), button("Тиждень", "s")}, {button("🔢 Скільки пар лишилося", "sr")}}

func (b *Bot) today(ctx context.Context, r *request) error    { return b.day(ctx, r, 0) }
func (b *Bot) tomorrow(ctx context.Context, r *request) error { return b.day(ctx, r, 1) }

func (b *Bot) day(ctx context.Context, r *request, offset int) error {
	days, err := b.Schedule.Upcoming(ctx, offset, 1)
	if err != nil {
		return err
	}
	return b.show(ctx, r, "📅 "+days[0].HTML(), scheduleButtons)
}

func (b *Bot) week(ctx context.Context, r *request) error {
	days, err := b.Schedule.Week(ctx, 0)
	if err != nil {
		return err
	}
	parts := []string{"📅 <b>Розклад на тиждень</b>"}
	for _, day := range days {
		if len(day.Lessons) > 0 {
			parts = append(parts, day.HTML())
		}
	}
	if len(parts) == 1 {
		parts = append(parts, "Пар немає.")
	}
	return b.show(ctx, r, strings.Join(parts, "\n\n"), scheduleButtons)
}

func (b *Bot) remaining(ctx context.Context, r *request) error {
	rows, err := b.Schedule.Remaining(ctx)
	if err != nil {
		return err
	}
	text := "🔢 <b>Скільки пар лишилося</b>\n"
	known := false
	for _, row := range rows {
		if row.Count != nil {
			known = true
			text += "\n• " + escape(row.Subject) + " — " + left(row)
		}
	}
	if !known {
		text += "\nКоординатор ще не вніс кількість пар."
	}
	return b.show(ctx, r, text, scheduleButtons)
}

func left(row schedule.Remaining) string {
	if *row.Count == 0 {
		return "завершено"
	}
	text := fmt.Sprintf("<b>%d</b>", *row.Count)
	if date, err := time.Parse(time.DateOnly, row.LastDate); err == nil {
		text += ", остання " + date.Format("02.01")
	}
	return text
}

func (b *Bot) decideProposal(ctx context.Context, r *request) error {
	approve := r.arg(2) == "1"
	if err := b.Admin.Decide(ctx, r.student, r.arg(1), approve); err != nil {
		return err
	}
	text := "❌ Пропозицію відхилено. Автор отримає повідомлення."
	if approve {
		text = "✅ Додано. Автор отримає повідомлення."
	}
	return b.show(ctx, r, text, nil)
}

func (b *Bot) profile(ctx context.Context, r *request) error {
	student := r.student
	subgroup := "не обрано"
	if student.Subgroup != 0 {
		subgroup = fmt.Sprint(student.Subgroup)
	}
	text := fmt.Sprintf("👤 <b>%s</b>\nГрупа: %s\nПідгрупа: %s", escape(student.Name), escape(b.Group), subgroup)
	if student.Title != "" {
		text += "\n🛡 " + escape(student.Title)
	}
	return b.show(ctx, r, text, buttons{
		{button("✏️ Змінити ім'я", "pn"), button("🏷 Підгрупа", "pg")},
		{button("🔔 Сповіщення", "ps"), button("🐞 Помилка", "pr")},
	})
}

func (b *Bot) askName(ctx context.Context, r *request) error {
	if err := b.ask(ctx, r.chatID, stepRename); err != nil {
		return err
	}
	return b.show(ctx, r, "✏️ Напишіть прізвище та ім'я, наприклад: <i>Петренко Іван</i>\nСкасувати: /cancel", nil)
}

func (b *Bot) askReport(ctx context.Context, r *request) error {
	if err := b.ask(ctx, r.chatID, stepReport); err != nil {
		return err
	}
	return b.show(ctx, r, "🐞 Опишіть, що натискали і що сталося. Можна додати один знімок екрана з підписом.\nСкасувати: /cancel", nil)
}

func (b *Bot) askSubgroup(ctx context.Context, r *request) error {
	return b.show(ctx, r, "🏷 <b>Ваша підгрупа?</b>\nВід неї залежить, у які черги можна записатися.", buttons{{button("1", "sg", 1), button("2", "sg", 2)}})
}

func (b *Bot) saveSubgroup(ctx context.Context, r *request) error {
	if err := b.Students.SetSubgroup(ctx, r.student, int(r.id(1))); err != nil {
		return err
	}
	b.answer(ctx, r, "Збережено", false)
	r.student.Subgroup = int(r.id(1))
	return b.profile(ctx, r)
}

// settings показує перемикачі. Нове значення записане в кнопці, тож подвійне натискання нічого не поверне назад.
func (b *Bot) settings(ctx context.Context, r *request) error {
	current := r.student.Settings
	if key := r.arg(1); key != "" {
		enabled := r.arg(2) == "1"
		var change students.SettingsChange
		switch key {
		case "schedule":
			change.Schedule = &enabled
		case "swaps":
			change.Swaps = &enabled
		case "labs":
			change.Labs = &enabled
		}
		var err error
		if current, err = b.Students.ChangeSettings(ctx, r.student, change); err != nil {
			return err
		}
	}
	toggle := func(text, key string, enabled bool) []Button {
		if enabled {
			return []Button{button("✅ "+text, "ps", key, 0)}
		}
		return []Button{button("▫️ "+text, "ps", key, 1)}
	}
	return b.show(ctx, r, "🔔 <b>Сповіщення</b>\nВиклик до здачі та запити на обмін приходять завжди.", buttons{
		toggle("Розклад на завтра", "schedule", current.Schedule),
		toggle("Збіги бажань обміну", "swaps", current.Swaps),
		toggle("Нагадування про лабораторні", "labs", current.Labs),
		{button("⬅️ Профіль", "p")},
	})
}
