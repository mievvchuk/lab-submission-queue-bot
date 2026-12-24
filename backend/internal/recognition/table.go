package recognition

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/schedule"
)

const cancelled = "Немає пари"

// Reference — дані групи, за якими розшифровують таблицю.
type Reference struct {
	Group     string
	Planned   []schedule.Lesson     // Пари цього дня без замін.
	Timetable []schedule.BaseLesson // Постійний розклад: на нього посилаються примітки.
	Week      string
	Catalog   *catalog.Catalog
}

// Replacements вибирає з таблиці заміни групи. Порожній перелік — перевірена відсутність замін.
func (t Table) Replacements(ref Reference) ([]schedule.Replacement, error) {
	rows, err := t.groupRows(ref)
	if err != nil {
		return nil, err
	}
	overrides, err := t.overrides(ref)
	if err != nil {
		return nil, err
	}
	mapped := map[int]schedule.Replacement{}
	for _, note := range overrides {
		if note.Group != "" && normalizeGroup(note.Group) != normalizeGroup(ref.Group) {
			continue
		}
		if _, ok := mapped[note.TargetPair]; ok {
			return nil, unreadable("Кілька приміток змінюють одну пару. Внесіть заміну вручну.")
		}
		if mapped[note.TargetPair], err = note.resolve(ref.Timetable); err != nil {
			return nil, err
		}
	}
	var result []schedule.Replacement
	for _, row := range rows {
		moved, ok := mapped[row.Pair]
		switch {
		case ok && row.Time == "" && asScheduled(row.Subject):
			// Рядок «за розкладом» лише уточнює викладача чи аудиторію з примітки.
			moved.Teacher, moved.Room = cmp.Or(row.Teacher, moved.Teacher), cmp.Or(row.Room, moved.Room)
			mapped[row.Pair] = moved
			continue
		case ok && row.Time == "":
			delete(mapped, row.Pair)
		case asScheduled(row.Subject):
			row.Subject = cmp.Or(planned(ref.Planned, row.Pair), row.Subject)
		}
		result = append(result, row)
	}
	for _, row := range mapped {
		result = append(result, row)
	}
	slices.SortStableFunc(result, func(a, b schedule.Replacement) int { return cmp.Compare(a.Pair, b.Pair) })
	if len(result) == 0 && (len(t.Rows) == 0 || !t.Certain) {
		return nil, unreadable("Не вдалося впевнено визначити, чи є заміни для групи %s. Перевірте фото вручну.", ref.Group)
	}
	return result, nil
}

func planned(lessons []schedule.Lesson, pair int) string {
	var names []string
	for _, lesson := range lessons {
		if lesson.Pair == pair && !slices.Contains(names, lesson.Subject) {
			names = append(names, lesson.Subject)
		}
	}
	return strings.Join(names, " / ")
}

// Рядки таблиці.

var cancelledRow = regexp.MustCompile(`(?i)^\s*(нема\p{L}*\s+па\p{L}*|пар\p{L}*\s+нема\p{L}*)\s*\.?\s*$`)

func (t Table) groupRows(ref Reference) ([]schedule.Replacement, error) {
	target := normalizeGroup(ref.Group)
	var current []string
	var result []schedule.Replacement
	for _, row := range joinWrapped(t.Rows) {
		if row.Group != "" { // Порожня клітинка продовжує групу згори.
			current = groups(row.Group)
		}
		if !slices.Contains(current, target) {
			continue
		}
		if row.Subject == "" {
			return nil, unreadable("Не вдалося прочитати предмет заміни. Перевірте таблицю.")
		}
		change := schedule.Replacement{Subject: ref.Catalog.FullSubject(row.Subject), Teacher: ref.Catalog.FullTeacher(row.Teacher), Room: row.Room}
		if cancelledRow.MatchString(row.Subject) {
			change.Subject = cancelled
		}
		pairs := lessonPairs(row.Hours)
		if moment, ok := clock(row.Hours); ok && schedule.IsExam(row.Subject) {
			change.Time, pairs = moment.Format("15:04"), []int{schedule.ExamPair(moment)}
		}
		if len(pairs) == 0 {
			return nil, unreadable("Не вдалося прочитати номер пари «%s» для %s. Внесіть заміну вручну.", row.Hours, ref.Group)
		}
		for _, pair := range pairs {
			change.Pair = pair
			if !slices.Contains(result, change) {
				result = append(result, change)
			}
		}
	}
	return result, nil
}

// joinWrapped приклеює продовження довгої клітинки: такий рядок не має ні годин, ні викладача, ні аудиторії.
func joinWrapped(rows []Row) []Row {
	var result []Row
	for _, row := range rows {
		if len(result) > 0 && !strings.ContainsAny(row.Hours, "0123456789") && row.Teacher == "" && row.Room == "" {
			above := &result[len(result)-1]
			above.Group = strings.TrimSpace(above.Group + " " + row.Group)
			above.Subject = strings.TrimSpace(above.Subject + " " + row.Subject)
			continue
		}
		result = append(result, row)
	}
	return result
}

var groupCode = regexp.MustCompile(`(\p{L}*)[ \t]*[-‐‑‒–—−]?[ \t]*([0-9]+)`)

// groups читає «КІ-231,233 ПІ-231,232»: номер без літер належить до попереднього коду.
func groups(cell string) []string {
	var result []string
	prefix := ""
	for _, found := range groupCode.FindAllStringSubmatchIndex(cell, -1) {
		letters, number := cell[found[2]:found[3]], cell[found[4]:found[5]]
		next, _ := utf8.DecodeRuneInString(cell[found[5]:])
		if len(number) != 3 || unicode.IsLetter(next) {
			continue
		}
		prefix = cmp.Or(letters, prefix)
		if prefix != "" {
			result = append(result, normalizeGroup(prefix+number))
		}
	}
	return result
}

// normalizeGroup зводить схожі кириличні й латинські літери: модель їх плутає.
func normalizeGroup(group string) string {
	group = strings.Join(strings.Fields(strings.ToLower(group)), "")
	return strings.NewReplacer("-", "", "–", "", "п", "p", "і", "i", "к", "k", "а", "a", "т", "t", "е", "e").Replace(group)
}

var (
	hours    = regexp.MustCompile(`^(\d{1,2})(?:\s*[-‐‑‒–—−]\s*(\d{1,2}))?$`)
	dayClock = regexp.MustCompile(`^([01]?\d|2[0-3])\s*[:.]\s*([0-5]\d)$`)
)

func clock(text string) (time.Time, bool) {
	parts := dayClock.FindStringSubmatch(strings.TrimSpace(text))
	if parts == nil {
		return time.Time{}, false
	}
	hour, _ := strconv.Atoi(parts[1])
	minute, _ := strconv.Atoi(parts[2])
	return time.Date(0, 1, 1, hour, minute, 0, 0, time.UTC), true
}

// lessonPairs перетворює академічні години («3-4») або час дзвінка («10:00») на номери пар.
func lessonPairs(text string) []int {
	text = strings.TrimSpace(text)
	if moment, ok := clock(text); ok {
		if pair := schedule.ExamPair(moment); pair <= len(schedule.Pairs) {
			return []int{pair}
		}
		return nil
	}
	parts := hours.FindStringSubmatch(text)
	if parts == nil {
		return nil
	}
	first, _ := strconv.Atoi(parts[1])
	last, _ := strconv.Atoi(cmp.Or(parts[2], parts[1]))
	var result []int
	for pair := (first + 1) / 2; first >= 1 && last <= 10 && pair <= (last+1)/2; pair++ {
		result = append(result, pair)
	}
	return result
}

// Примітки над таблицею.

var (
	ordinals = []string{"перш", "друг", "трет", "четверт", "п'ят"}
	dayStems = []struct{ stem, key string }{
		{"понеділ", "monday"}, {"вівтор", "tuesday"}, {"серед", "wednesday"}, {"четвер", "thursday"},
		{"п'ятниц", "friday"}, {"субот", "saturday"}, {"неділ", "sunday"},
	}
	apostrophes  = strings.NewReplacer("’", "'", "ʼ", "'", "`", "'", "´", "'")
	scheduleRef  = regexp.MustCompile(`(?i)(?:за|по|згідно\s+з)\s+розклад`)
	headerNote   = regexp.MustCompile(`^(.*?)\s*(?:(?:проводят\p{L}*|відбуд\p{L}*|буд\p{L}*)\s+)?(?:за|по|згідно\s+з)\s+розклад\p{L}*\s+(.*)$`)
	changesPairs = regexp.MustCompile(`(?i)пар.*(?:розклад|провод|відбуд)`)
	pairAhead    = regexp.MustCompile(`(\d+|[а-яіїєґ']+)\S*\s+пар`)
	pairAfter    = regexp.MustCompile(`пар[аи]?\s*№?\s*(\d)`)
	fourth       = regexp.MustCompile(`четверт\p{L}*`)
	scheduled    = regexp.MustCompile(`(?i)^\s*(по|за|згідно(\s+з)?)\s+розкл`)
)

// asScheduled: на фото слово часто обрізане — «По розклад», «за розкл.».
func asScheduled(subject string) bool { return scheduled.MatchString(subject) }

func pairBefore(text string) int {
	for _, found := range pairAhead.FindAllStringSubmatch(text, -1) {
		if number, err := strconv.Atoi(found[1]); err == nil {
			return number
		}
		for i, stem := range ordinals {
			if strings.HasPrefix(found[1], stem) && !strings.HasPrefix(found[1], "п'ятниц") {
				return i + 1
			}
		}
	}
	if found := pairAfter.FindStringSubmatch(text); found != nil {
		number, _ := strconv.Atoi(found[1])
		return number
	}
	return 0
}

// parseNote: «ЧЕТВЕРТІ ПАРИ ПРОВОДЯТЬСЯ ЗА РОЗКЛАДОМ 3-Ї пари ПОНЕДІЛКА (знаменник)».
func parseNote(text, week string) (Override, bool) {
	parts := headerNote.FindStringSubmatch(strings.Join(strings.Fields(apostrophes.Replace(strings.ToLower(text))), " "))
	if parts == nil {
		return Override{}, false
	}
	note := Override{TargetPair: pairBefore(parts[1] + " "), SourcePair: pairBefore(parts[2]), Week: week, Text: text}
	source := fourth.ReplaceAllString(parts[2], "") // «Четвертої пари п'ятниці» — не четвер.
	for _, day := range dayStems {
		if strings.Contains(source, day.stem) {
			note.SourceDay = day.key
			break
		}
	}
	if strings.Contains(source, "знаменник") {
		note.Week = "denominator"
	} else if strings.Contains(source, "чисельник") {
		note.Week = "numerator"
	}
	return note, note.TargetPair != 0 && note.SourcePair != 0 && note.SourceDay != "" && note.Week != ""
}

// overrides: примітки, які код розібрав сам, важать більше за тлумачення моделі.
func (t Table) overrides(ref Reference) ([]Override, error) {
	week := cmp.Or(t.Week, ref.Week)
	texts := slices.Concat(t.Notes, t.Unparsed)
	parsed := map[int]Override{}
	for _, text := range texts {
		if note, ok := parseNote(text, week); ok {
			parsed[note.TargetPair] = note
		}
	}
	if len(parsed) == 0 {
		// Оголошення на всю ширину модель інколи ділить на кілька рядків.
		joined := strings.Join(texts, " ")
		if note, ok := parseNote(joined, week); ok && len(scheduleRef.FindAllString(joined, -1)) == 1 {
			parsed[note.TargetPair] = note
		}
	}
	if len(parsed) == 0 && len(t.Overrides) == 0 && slices.ContainsFunc(texts, changesPairs.MatchString) {
		return nil, unreadable("Не вдалося підставити розклад за оголошенням над таблицею. Внесіть заміну вручну.")
	}
	if slices.ContainsFunc(t.Unparsed, func(text string) bool { _, ok := parseNote(text, week); return !ok }) {
		return nil, unreadable("Не вдалося однозначно прочитати примітку над таблицею. Надішліть чіткіше фото або внесіть заміну вручну.")
	}
	var result []Override
	for _, note := range parsed {
		result = append(result, note)
	}
	for _, note := range t.Overrides {
		if _, ok := parsed[note.TargetPair]; ok && note.Group == "" {
			continue
		}
		note.Week = cmp.Or(note.Week, week)
		result = append(result, note)
	}
	return result, nil
}

// resolve знаходить у постійному розкладі пару, на яку посилається примітка.
func (o Override) resolve(timetable []schedule.BaseLesson) (schedule.Replacement, error) {
	var found []schedule.BaseLesson
	for _, lesson := range timetable {
		if lesson.Day == o.SourceDay && lesson.Week == o.Week && lesson.Pair == o.SourcePair {
			found = append(found, lesson)
		}
	}
	if o.TargetPair < 1 || o.TargetPair > len(schedule.Pairs) || len(found) != 1 {
		return schedule.Replacement{}, unreadable("Примітка посилається на пару, якої немає або яку неоднозначно задано в розкладі. Внесіть заміну вручну.")
	}
	var names, rooms []string
	for _, teacher := range found[0].Teachers {
		if teacher.Name != "" {
			names = append(names, teacher.Name)
		}
		if teacher.Room != "" {
			rooms = append(rooms, teacher.Room)
		}
	}
	// Прочерк не дає успадкувати викладача пари, яку замінюють.
	return schedule.Replacement{Pair: o.TargetPair, Subject: found[0].Subject, Teacher: cmp.Or(strings.Join(names, ", "), "—"),
		Room: cmp.Or(strings.Join(rooms, ", "), "—"), Note: shorten(o.Text, 400)}, nil
}

func shorten(text string, limit int) string {
	if runes := []rune(text); len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return text
}

// Дата таблиці.

var (
	// Модель плутає «ї» та «й» з «і», тому слова порівнюємо без цих відмінностей.
	fold        = strings.NewReplacer("і", "и", "ї", "и", "й", "и", "є", "е", "ґ", "г", "’", "'", "ʼ", "'", "`", "'")
	months      = []string{"сич", "лют", "берез", "квит", "трав", "черв", "лип", "серп", "верес", "жовт", "листоп", "груд"}
	wordDate    = regexp.MustCompile(`(\d{1,2})\s*(\p{L}+)\s*(\d\d[\dбзо]{2})`) // Останні цифри року бувають схожі на літери.
	numericDate = regexp.MustCompile(`(?:^|\D)(\d{1,2})[./](\d{1,2})[./](\d{4})(?:\D|$)`)
	serviceLine = regexp.MustCompile(`пар|чергов|викладач`)
)

// parseDate читає дату із заголовка й звіряє її з днем тижня. Загублену цифру («4» замість «14»)
// відновлює лише тоді, коли в місяці підходить рівно один день.
func parseDate(lines []string) string {
	var all, weekdays []string
	for _, line := range lines {
		line = fold.Replace(strings.ToLower(line))
		all = append(all, line)
		if !serviceLine.MatchString(line) { // Оголошення називає інший день тижня, а не день таблиці.
			weekdays = append(weekdays, line)
		}
	}
	text, weekdayText := strings.Join(all, " "), strings.Join(weekdays, " ")
	day, month, year := "", 0, 0
	if found := wordDate.FindStringSubmatch(text); found != nil {
		month = slices.IndexFunc(months, func(stem string) bool { return strings.HasPrefix(found[2], stem) }) + 1
		day = found[1]
		year, _ = strconv.Atoi(strings.NewReplacer("б", "6", "з", "3", "о", "0").Replace(found[3]))
	}
	if month == 0 {
		found := numericDate.FindStringSubmatch(text)
		if found == nil {
			return ""
		}
		day = found[1]
		month, _ = strconv.Atoi(found[2])
		year, _ = strconv.Atoi(found[3])
	}
	if year == 0 || month < 1 || month > 12 {
		return ""
	}
	weekday := -1
	for i, item := range dayStems {
		if strings.Contains(weekdayText, fold.Replace(item.stem)) {
			weekday = (i + 1) % 7
			break
		}
	}
	number, _ := strconv.Atoi(day)
	var similar []string
	for date := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC); date.Month() == time.Month(month); date = date.AddDate(0, 0, 1) {
		matches := weekday < 0 || int(date.Weekday()) == weekday
		if matches && date.Day() == number {
			return date.Format(time.DateOnly)
		}
		if matches && weekday >= 0 && strings.Contains(strconv.Itoa(date.Day()), day) {
			similar = append(similar, date.Format(time.DateOnly))
		}
	}
	if len(similar) == 1 {
		return similar[0]
	}
	return ""
}
