package bot

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/queue"
)

const shownEntries = 40 // Довший список не вміститься в одне повідомлення.

func (b *Bot) queueList(ctx context.Context, r *request) error {
	queues, err := b.Queues.List(ctx, r.student)
	if err != nil {
		return err
	}
	var rows buttons
	for _, item := range queues {
		text := fmt.Sprintf("%s · %s · %d", item.ShortSubject, surname(item.Teacher), item.Count)
		if item.Mine != nil {
			text = fmt.Sprintf("📍 №%d · %s", item.Mine.Position, text)
		} else if !item.Available {
			text = fmt.Sprintf("%s (%d підгр.)", text, item.Subgroup)
		}
		rows = append(rows, []Button{button(text, "q", item.ID)})
	}
	rows = append(rows, []Button{button("➕ Створити чергу", "qn"), button("🔄 Оновити", "ql")})
	text := "📋 <b>Електронна черга</b>\nОберіть чергу. Число — скільки студентів записано."
	if len(queues) == 0 {
		text = "📋 <b>Електронна черга</b>\nВідкритих черг немає. Створіть першу."
	}
	return b.show(ctx, r, text, rows)
}

func surname(name string) string {
	first, _, _ := strings.Cut(name, " ")
	return first
}

func (b *Bot) queueCard(ctx context.Context, r *request) error { return b.showQueue(ctx, r, r.id(1)) }

func (b *Bot) showQueue(ctx context.Context, r *request, id int32) error {
	item, err := b.Queues.Get(ctx, r.student, id)
	if err != nil {
		return err
	}
	text := b.queueText(item)
	if item.Type == catalog.Lesson {
		rows, err := b.Schedule.Remaining(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if row.SubjectID == item.SubjectID && row.Count != nil && *row.Count > 0 {
				text += "\n\n🔢 Пар лишилося: " + left(row)
			}
		}
	}
	return b.show(ctx, r, text, queueButtons(item, r.student.Admin))
}

func (b *Bot) queueText(item queue.Queue) string {
	kind := "📖 Пара"
	if item.Type == catalog.Consultation {
		kind = "💬 Консультація"
	}
	var text strings.Builder
	fmt.Fprintf(&text, "<b>%s</b>\n%s · %s\n%s", escape(item.Subject), kind, escape(item.Teacher), item.StateLabel)
	if item.Description != "" {
		text.WriteString("\n📝 " + escape(item.Description))
	}
	if item.Planned != nil {
		fmt.Fprintf(&text, "\n🕒 Початок %s, %d хв", item.Planned.StartsAt.In(b.Location).Format("02.01 о 15:04"), item.Planned.Minutes)
	}
	if item.Mine != nil {
		fmt.Fprintf(&text, "\n\n📍 Ваше місце: <b>№%d</b> · %s\nПеред вами: %d", item.Mine.Position, item.Mine.StatusLabel, item.Ahead)
	}
	if item.Lesson != nil && item.Lesson.Current != "" {
		text.WriteString("\n🔔 Зараз: <b>" + escape(item.Lesson.Current) + "</b>")
	}
	text.WriteString("\n")
	if item.Count == 0 {
		text.WriteString("\nПоки нікого. Будьте першими.")
	}
	shown := 0
	for _, entry := range item.Entries {
		if entry.Name == "" {
			continue // Вільні місця показує вибір місця.
		}
		if shown == shownEntries {
			fmt.Fprintf(&text, "\n…і ще %d", item.Count-shown)
			break
		}
		shown++
		fmt.Fprintf(&text, "\n%d. %s", entry.Position, entryText(entry))
	}
	return text.String()
}

func entryText(entry queue.Entry) string {
	name := escape(entry.Name)
	if entry.Mine {
		name = "<b>" + name + "</b>"
	}
	if len(entry.Labs) > 0 {
		name += " · ЛР " + join(entry.Labs)
	}
	if entry.Status != queue.Waiting {
		name += " · " + entry.StatusLabel
	}
	return name + map[string]string{queue.WishHigher: " ⬆️", queue.WishLower: " ⬇️"}[entry.Wish]
}

func join(numbers []int) string {
	parts := make([]string, len(numbers))
	for i, number := range numbers {
		parts[i] = strconv.Itoa(number)
	}
	return strings.Join(parts, ", ")
}

func queueButtons(item queue.Queue, admin bool) buttons {
	var rows buttons
	mine := item.Mine
	switch {
	case mine != nil:
		if item.Lesson != nil && item.Lesson.Token != "" {
			rows = queue.TurnButtons(item.ID, item.Lesson.Token, item.Lesson.Turn)
		}
		if item.Lesson == nil || item.Lesson.Turn != queue.TurnServing {
			rows = append(rows, []Button{button("✅ Здав(-ла)", "qd", item.ID)})
		}
		rows = append(rows, []Button{button("🧪 Роботи і час", "qp", item.ID), button("🔁 Обмін", "qo", item.ID)},
			[]Button{button("🏁 У кінець", "ask", "qf", item.ID, mine.ID, mine.Revision), button("🚪 Вийти", "ask", "qx", item.ID, mine.ID, mine.Revision)})
	case item.State == queue.Open && item.Available:
		if item.Suggested != nil {
			text := "➕ Записатися"
			if len(item.Suggested.Labs) > 0 {
				text += " · ЛР " + join(item.Suggested.Labs)
			}
			rows = append(rows, []Button{button(text, "qj", item.ID), button("🔢 Обрати місце", "qv", item.ID)})
		}
		if len(item.Labs) > 0 {
			rows = append(rows, []Button{button("🧪 Обрати роботи", "qp", item.ID)})
		}
	}
	if admin {
		rows = append(rows, []Button{button("🛡 Керувати", "m", item.ID)})
	}
	return append(rows, []Button{button("🔄 Оновити", "q", item.ID), button("⬅️ Усі черги", "ql")})
}

// after показує коротке підтвердження на кнопці й оновлену чергу.
func (b *Bot) after(ctx context.Context, r *request, id int32, err error, done string) error {
	if apperr.CodeOf(err) == "stale" {
		// Кнопка застаріла, бо чергу вже змінили: одразу показуємо чинний стан.
		b.answer(ctx, r, "⚠️ "+err.Error(), true)
		return b.showQueue(ctx, r, id)
	}
	if err != nil {
		return err
	}
	b.answer(ctx, r, done, false)
	return b.showQueue(ctx, r, id)
}

// newQueue веде від предмета до викладача й типу черги.
func (b *Bot) newQueue(ctx context.Context, r *request) error {
	snapshot, err := b.Catalog.Get(ctx)
	if err != nil {
		return err
	}
	var rows buttons
	text := "➕ <b>Нова черга</b>\n"
	subject, chosen := snapshot.Subject(r.id(1))
	switch {
	case !chosen:
		text += "Оберіть предмет:"
		for _, item := range snapshot.Active() {
			rows = append(rows, []Button{button(item.Name, "qn", item.ID)})
		}
	case r.id(2) == 0 && len(subject.Teachers) > 1:
		text += escape(subject.Name) + "\nОберіть викладача:"
		for _, teacher := range subject.Teachers {
			rows = append(rows, []Button{button(teacher.Name, "qn", subject.ID, teacher.ID)})
		}
	case r.arg(3) == "":
		teacher := r.id(2)
		if teacher == 0 && len(subject.Teachers) == 1 {
			teacher = subject.Teachers[0].ID
		}
		text += escape(subject.Name) + "\nДе здаєте?"
		rows = buttons{{button("📖 На парі", "qn", subject.ID, teacher, catalog.Lesson), button("💬 На консультації", "qn", subject.ID, teacher, catalog.Consultation)}}
	default:
		id, err := b.Queues.Create(ctx, r.student, subject.ID, r.id(2), r.arg(3))
		return b.after(ctx, r, id, err, "Чергу відкрито")
	}
	back := "ql"
	if chosen {
		back = "qn"
	}
	return b.show(ctx, r, text, append(rows, []Button{button("⬅️ Назад", back)}))
}

// join записує одним натисканням: перша нездана робота та її звичайний час.
func (b *Bot) join(ctx context.Context, r *request) error {
	item, err := b.Queues.Get(ctx, r.student, r.id(1))
	if err != nil {
		return err
	}
	if item.Suggested == nil {
		return apperr.New(apperr.Conflict, "Усі роботи з цього предмета вже здано. Оберіть роботу вручну.")
	}
	err = b.Queues.Join(ctx, r.student, item.ID, queue.Plan{Labs: item.Suggested.Labs, Minutes: item.Suggested.Minutes, Position: int(r.id(2))})
	return b.after(ctx, r, item.ID, err, "Ви в черзі")
}

// pickPlace показує вільні місця: ті, що звільнилися, і кілька за кінцем черги.
func (b *Bot) pickPlace(ctx context.Context, r *request) error {
	item, err := b.Queues.Get(ctx, r.student, r.id(1))
	if err != nil {
		return err
	}
	var row []Button
	for _, place := range item.FreePlaces {
		row = append(row, button(fmt.Sprintf("№%d", place), "qj", item.ID, place))
	}
	var rows buttons
	for part := range slices.Chunk(row, 5) {
		rows = append(rows, part)
	}
	return b.show(ctx, r, "🔢 <b>Оберіть вільне місце</b>\n"+escape(item.Subject)+"\nБез вибору ви станете в кінець черги.",
		append(rows, []Button{button("⬅️ До черги", "q", item.ID)}))
}

// Вибір робіт зберігається в самій кнопці: біт N відповідає N-й роботі предмета.

func (r *request) mask(index int) uint64 {
	mask, _ := strconv.ParseUint(r.arg(index), 36, 64)
	return mask
}

func encode(mask uint64) string { return strconv.FormatUint(mask, 36) }

func chosenLabs(labs []queue.Lab, mask uint64) (numbers []int, limit int) {
	for i, lab := range labs {
		if mask&(1<<i) != 0 {
			numbers = append(numbers, lab.Number)
			limit += lab.MaxMinutes
		}
	}
	return numbers, limit
}

func maskOf(labs []queue.Lab, numbers []int) (mask uint64) {
	for i, lab := range labs {
		if slices.Contains(numbers, lab.Number) {
			mask |= 1 << i
		}
	}
	return mask
}

// labButtons — перемикачі робіт, по чотири в рядку.
func labButtons(labs []queue.Lab, mask uint64, visible func(queue.Lab) bool, action string, id int32) buttons {
	var row []Button
	for i, lab := range labs {
		if !visible(lab) {
			continue
		}
		mark := "▫️"
		if mask&(1<<i) != 0 {
			mark = "✅"
		}
		row = append(row, button(fmt.Sprintf("%s ЛР %d", mark, lab.Number), action, id, encode(mask^1<<i)))
	}
	var rows buttons
	for part := range slices.Chunk(row, 4) {
		rows = append(rows, part)
	}
	return rows
}

func (b *Bot) pickLabs(ctx context.Context, r *request) error {
	item, err := b.Queues.Get(ctx, r.student, r.id(1))
	if err != nil {
		return err
	}
	if len(item.Labs) == 0 {
		return apperr.New(apperr.Conflict, "У цій черзі немає переліку лабораторних.")
	}
	mask := r.mask(2)
	if r.arg(2) == "" && item.Mine != nil {
		mask = maskOf(item.Labs, item.Mine.Labs)
	}
	rows := labButtons(item.Labs, mask, func(lab queue.Lab) bool { return !lab.Done }, "qp", item.ID)
	if mask != 0 {
		rows = append(rows, []Button{button("➡️ Далі: час", "qm", item.ID, encode(mask))})
	}
	return b.show(ctx, r, "🧪 <b>Які роботи здаватимете?</b>\n"+escape(item.Subject), append(rows, []Button{button("⬅️ До черги", "q", item.ID)}))
}

func (b *Bot) pickMinutes(ctx context.Context, r *request) error {
	item, err := b.Queues.Get(ctx, r.student, r.id(1))
	if err != nil {
		return err
	}
	labs, limit := chosenLabs(item.Labs, r.mask(2))
	var row []Button
	for _, minutes := range []int{10, 15, 20, 30, 45, 60, 90} {
		if minutes < limit {
			row = append(row, button(fmt.Sprintf("%d хв", minutes), "qs", item.ID, r.arg(2), minutes))
		}
	}
	row = append(row, button(fmt.Sprintf("%d хв", limit), "qs", item.ID, r.arg(2), limit))
	var rows buttons
	for part := range slices.Chunk(row, 4) {
		rows = append(rows, part)
	}
	return b.show(ctx, r, fmt.Sprintf("⏱ <b>Скільки часу потрібно?</b>\nЛР %s · не більше %d хв", join(labs), limit),
		append(rows, []Button{button("⬅️ Назад", "qp", item.ID, r.arg(2))}))
}

// savePlan записує в чергу або змінює роботи студента, який уже в ній.
func (b *Bot) savePlan(ctx context.Context, r *request) error {
	item, err := b.Queues.Get(ctx, r.student, r.id(1))
	if err != nil {
		return err
	}
	labs, _ := chosenLabs(item.Labs, r.mask(2))
	minutes := int(r.id(3))
	if item.Mine == nil {
		err = b.Queues.Join(ctx, r.student, item.ID, queue.Plan{Labs: labs, Minutes: minutes})
		return b.after(ctx, r, item.ID, err, "Ви в черзі")
	}
	err = b.Queues.ChangePlan(ctx, r.student, item.ID, queue.Ref{ID: item.Mine.ID, Revision: item.Mine.Revision}, labs, minutes)
	return b.after(ctx, r, item.ID, err, "Збережено")
}

func (r *request) ref(index int) queue.Ref {
	return queue.Ref{ID: r.id(index), Revision: r.id(index + 1)}
}

func (b *Bot) leave(ctx context.Context, r *request) error {
	return b.after(ctx, r, r.id(1), b.Queues.Leave(ctx, r.student, r.id(1), r.ref(2)), "Ви вийшли з черги")
}

func (b *Bot) finish(ctx context.Context, r *request) error {
	return b.after(ctx, r, r.id(1), b.Queues.FinishAttempt(ctx, r.student, r.id(1), r.ref(2)), "Вас переміщено в кінець")
}

// pickPassed питає, що саме здано. Спершу позначено всі заплановані роботи.
func (b *Bot) pickPassed(ctx context.Context, r *request) error {
	item, err := b.Queues.Get(ctx, r.student, r.id(1))
	if err != nil {
		return err
	}
	if item.Mine == nil {
		return apperr.New(apperr.Conflict, "Вас уже немає в цій черзі.")
	}
	planned := maskOf(item.Labs, item.Mine.Labs)
	mask := r.mask(2)
	if r.arg(2) == "" {
		mask = planned
	}
	inPlan := func(lab queue.Lab) bool { return slices.Contains(item.Mine.Labs, lab.Number) }
	rows := labButtons(item.Labs, mask, inPlan, "qd", item.ID)
	if mask != 0 || planned == 0 {
		rows = append(rows, []Button{button("✅ Зарахувати", "qc", item.ID, item.Mine.ID, item.Mine.Revision, encode(mask))})
	}
	return b.show(ctx, r, "✅ <b>Що здано?</b>\nПозначте роботи, які прийняв викладач.", append(rows, []Button{button("⬅️ До черги", "q", item.ID)}))
}

func (b *Bot) complete(ctx context.Context, r *request) error {
	item, err := b.Queues.Get(ctx, r.student, r.id(1))
	if err != nil {
		return err
	}
	labs, _ := chosenLabs(item.Labs, r.mask(4))
	return b.after(ctx, r, item.ID, b.Queues.Complete(ctx, r.student, item.ID, r.ref(2), labs), "Зараховано")
}

// turn приймає відповідь на запитання бота під час здачі: qa:черга:ключ:дія.
func (b *Bot) turn(ctx context.Context, r *request) error {
	action := strings.TrimRight(r.arg(3), "0123456789")
	minutes, _ := strconv.Atoi(strings.TrimPrefix(r.arg(3), action))
	_, err := b.Queues.Respond(ctx, r.student, r.arg(2), action, minutes)
	return b.after(ctx, r, r.id(1), err, "Відповідь збережено")
}

func (b *Bot) swapList(ctx context.Context, r *request) error {
	item, err := b.Queues.Get(ctx, r.student, r.id(1))
	if err != nil {
		return err
	}
	mine := item.Mine
	if mine == nil {
		return apperr.New(apperr.Conflict, "Вас уже немає в цій черзі.")
	}
	wish := func(text, value string) Button {
		if mine.Wish == value {
			text, value = "✅ "+text, ""
		}
		return button(text, "qw", item.ID, mine.ID, mine.Revision, value)
	}
	rows := buttons{{wish("⬆️ Хочу вище", queue.WishHigher), wish("⬇️ Хочу нижче", queue.WishLower)}}
	others := 0
	for _, entry := range item.Entries {
		if entry.Name == "" || entry.Mine || others == shownEntries {
			continue
		}
		others++
		rows = append(rows, []Button{button(fmt.Sprintf("%d. %s", entry.Position, entry.Name), "so", item.ID, mine.ID, mine.Revision, entry.ID, entry.Revision)})
	}
	return b.show(ctx, r, fmt.Sprintf("🔁 <b>Обмін місцями</b>\nВаше місце — №%d. Оберіть, кому запропонувати обмін, або позначте бажання для всіх.", mine.Position),
		append(rows, []Button{button("⬅️ До черги", "q", item.ID)}))
}

func (b *Bot) wish(ctx context.Context, r *request) error {
	return b.after(ctx, r, r.id(1), b.Queues.SetWish(ctx, r.student, r.id(1), r.ref(2), r.arg(4)), "Збережено")
}

func (b *Bot) offerSwap(ctx context.Context, r *request) error {
	return b.after(ctx, r, r.id(1), b.Queues.OfferSwap(ctx, r.student, r.id(1), r.ref(2), r.ref(4)), "Пропозицію надіслано")
}

func (b *Bot) acceptSwap(ctx context.Context, r *request) error {
	id, err := b.Queues.AnswerSwap(ctx, r.student, r.arg(1), true)
	return b.after(ctx, r, id, err, "Місцями обмінялися")
}

func (b *Bot) declineSwap(ctx context.Context, r *request) error {
	id, err := b.Queues.AnswerSwap(ctx, r.student, r.arg(1), false)
	return b.after(ctx, r, id, err, "Обмін відхилено")
}

var questions = map[string]string{
	"qx": "🚪 <b>Вийти з черги?</b>\nВаше місце стане вільним, повернути його не вийде.",
	"qf": "🏁 <b>Перейти в кінець черги?</b>\nНездані роботи залишаться у вашому плані.",
	"mr": "🔄 <b>Почати чергу заново?</b>\nЦю буде архівовано, а студентів, які не здали, перенесено в нову.",
	"mt": "🗄 <b>Архівувати чергу?</b>\nЗаписи студентів у ній буде закрито.",
	"mc": "🗑 <b>Вилучити студента з черги?</b>",
}

// confirm запитує підтвердження незворотної дії: ask:дія:черга:….
func (b *Bot) confirm(ctx context.Context, r *request) error {
	question, ok := questions[r.arg(1)]
	if !ok {
		return apperr.New(apperr.NotFound, "Ця кнопка застаріла. Надішліть /start.")
	}
	return b.show(ctx, r, question, buttons{{button("Так", strings.Join(r.args[1:], ":")), button("Ні", "q", r.arg(2))}})
}
