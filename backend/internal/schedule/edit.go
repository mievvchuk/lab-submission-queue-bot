package schedule

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const (
	maxSubject   = 200
	maxTeacher   = 100
	maxRoom      = 100
	maxNote      = 500
	maxPerPair   = 4  // Паралельні пари підгруп.
	maxTeachers  = 10 // Викладачів на одній парі.
	maxPair      = 10
	maxChanges   = 50
	daysAhead    = 366
	saturdays    = 12
	saturdayEnds = "13:30" // Після цього робочу суботу вже не змінюють.
)

// Teacher — викладач пари та його аудиторія. Порожнє ім'я означає, що відома лише аудиторія.
type Teacher struct {
	Name string `json:"name"`
	Room string `json:"room"`
}

// BaseLesson — пара постійного розкладу.
type BaseLesson struct {
	Day      string    `json:"day"`
	Week     string    `json:"week"`
	Pair     int       `json:"pair"`
	Subject  string    `json:"subject"`
	Note     string    `json:"note"`
	Teachers []Teacher `json:"teachers"`
}

// Timetable — постійний розклад. Revision змінюється разом із ним і не дає перезаписати чужу зміну.
type Timetable struct {
	Revision string       `json:"revision"`
	Lessons  []BaseLesson `json:"lessons"`
}

// Slot — нові пари на одному місці розкладу. Порожній перелік звільняє місце.
type Slot struct {
	Revision string
	Day      string
	Weeks    []string
	Pair     int
	Lessons  []BaseLesson
}

// Replacement — заміна однієї пари або екзамен із власним часом.
type Replacement struct {
	Pair    int    `json:"pair"` // Для екзамену не має значення: важливий час.
	Time    string `json:"time"`
	Subject string `json:"subject"`
	Teacher string `json:"teacher"`
	Room    string `json:"room"`
	Note    string `json:"note"`
}

// Changes — усі заміни дня поруч із парами, які він мав би за розкладом.
type Changes struct {
	Date         string        `json:"date"`
	Revision     string        `json:"revision"`
	Planned      []Lesson      `json:"planned"`
	Replacements []Replacement `json:"replacements"`
}

// ChangedDay — день, на який уже є заміни.
type ChangedDay struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
}

// Saturday — робоча субота. Порожній Day означає вихідний, порожній Week — тиждень за календарем, Pairs 0 — усі пари.
type Saturday struct {
	Date  string `json:"date"`
	Day   string `json:"day"`
	Week  string `json:"week"`
	Pairs int    `json:"pairs"`
}

// edit виконує зміну розкладу під спільним блокуванням і записує її в журнал дій.
func (s *Service) edit(ctx context.Context, actor students.Student, action, details string, act func(q *db.Queries) error) error {
	if err := actor.RequireAdmin(); err != nil {
		return err
	}
	return s.base.Tx(ctx, func(q *db.Queries) error {
		if err := q.LockTimetable(ctx); err != nil {
			return err
		}
		if err := act(q); err != nil {
			return err
		}
		return students.Audit(ctx, q, actor.TelegramID, action, details)
	})
}

func (s *Service) Timetable(ctx context.Context, actor students.Student) (Timetable, error) {
	if err := actor.RequireAdmin(); err != nil {
		return Timetable{}, err
	}
	return readTimetable(ctx, s.base.Queries)
}

func readTimetable(ctx context.Context, q *db.Queries) (Timetable, error) {
	result := Timetable{Lessons: []BaseLesson{}}
	rows, err := q.ListLessons(ctx)
	if err != nil {
		return result, err
	}
	teachers, err := q.ListLessonTeachers(ctx)
	if err != nil {
		return result, err
	}
	byLesson := map[int32][]Teacher{}
	for _, row := range teachers {
		byLesson[row.LessonID] = append(byLesson[row.LessonID], Teacher{Name: row.Name, Room: text(row.Room)})
	}
	for _, row := range rows {
		lesson := BaseLesson{Day: row.DayKey, Week: row.WeekType, Pair: int(row.Pair), Subject: row.Subject, Note: row.Note, Teachers: byLesson[row.ID]}
		if lesson.Teachers == nil {
			lesson.Teachers = []Teacher{}
			if row.Teacher != "" || row.Room != "" {
				lesson.Teachers = append(lesson.Teachers, Teacher{Name: row.Teacher, Room: row.Room})
			}
		}
		result.Lessons = append(result.Lessons, lesson)
	}
	result.Revision = Revision(result.Lessons)
	return result, nil
}

// SaveSlot замінює всі пари на одному місці розкладу.
func (s *Service) SaveSlot(ctx context.Context, actor students.Student, slot Slot) error {
	start, end, ok := clock(slot.Pair)
	if dayNames[slot.Day] == "" || !ok || len(slot.Weeks) == 0 || len(slot.Lessons) > maxPerPair {
		return apperr.New(apperr.Invalid, "Перевірте день, тиждень і номер пари.")
	}
	for _, week := range slot.Weeks {
		if weekLabels[week] == "" {
			return apperr.New(apperr.Invalid, "Перевірте тип тижня.")
		}
	}
	for i := range slot.Lessons {
		if err := slot.Lessons[i].clean(); err != nil {
			return err
		}
	}
	details := fmt.Sprintf("%s, %d пара", dayNames[slot.Day], slot.Pair)
	return s.edit(ctx, actor, "save_timetable", details, func(q *db.Queries) error {
		current, err := readTimetable(ctx, q)
		if err != nil {
			return err
		}
		if current.Revision != slot.Revision {
			return stale()
		}
		for _, week := range slot.Weeks {
			if err := q.DeleteLessons(ctx, db.DeleteLessonsParams{DayKey: slot.Day, WeekType: week, Pair: int32(slot.Pair)}); err != nil {
				return err
			}
			for position, lesson := range slot.Lessons {
				row := db.InsertLessonParams{DayKey: slot.Day, WeekType: week, Pair: int32(slot.Pair), Position: int32(position), Subject: lesson.Subject,
					Lessons: fmt.Sprintf("%d-%d", slot.Pair*2-1, slot.Pair*2), StartTime: start, EndTime: end, Note: lesson.Note}
				if err := insertLesson(ctx, q, row, lesson.Teachers); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// insertLesson зберігає одного викладача в самій парі, а кількох — окремими рядками, як Python-версія.
func insertLesson(ctx context.Context, q *db.Queries, row db.InsertLessonParams, teachers []Teacher) error {
	if len(teachers) == 1 {
		row.Teacher, row.Room = teachers[0].Name, teachers[0].Room
		teachers = nil
	}
	id, err := q.InsertLesson(ctx, row)
	if err != nil {
		return err
	}
	for position, teacher := range teachers {
		err := q.InsertLessonTeacher(ctx, db.InsertLessonTeacherParams{LessonID: id, Position: int32(position), Name: teacher.Name, Room: optional(teacher.Room)})
		if err != nil {
			return err
		}
	}
	return nil
}

func (l *BaseLesson) clean() error {
	l.Subject, l.Note = strings.TrimSpace(l.Subject), strings.TrimSpace(l.Note)
	if l.Subject == "" {
		return apperr.New(apperr.Invalid, "Вкажіть предмет.")
	}
	if len(l.Teachers) > maxTeachers {
		return apperr.New(apperr.Invalid, "На одній парі може бути до %d викладачів.", maxTeachers)
	}
	for i := range l.Teachers {
		teacher := &l.Teachers[i]
		teacher.Name, teacher.Room = strings.TrimSpace(teacher.Name), strings.TrimSpace(teacher.Room)
		if teacher.Name == "" && len(l.Teachers) > 1 {
			return apperr.New(apperr.Invalid, "Вкажіть ім'я кожного викладача.")
		}
		if tooLong(teacher.Name, maxTeacher) || tooLong(teacher.Room, maxRoom) {
			return apperr.New(apperr.Invalid, "Ім'я викладача або аудиторія задовгі.")
		}
	}
	if tooLong(l.Subject, maxSubject) || tooLong(l.Note, maxNote) {
		return apperr.New(apperr.Invalid, "Назва предмета або примітка задовгі.")
	}
	return nil
}

// ChangedDays перелічує сьогоднішні й майбутні дні із замінами.
func (s *Service) ChangedDays(ctx context.Context, actor students.Student) ([]ChangedDay, error) {
	if err := actor.RequireAdmin(); err != nil {
		return nil, err
	}
	today := s.now().In(s.location)
	rows, err := s.base.ListReplacements(ctx, db.ListReplacementsParams{
		GroupName: s.group, First: today.Format(time.DateOnly), Last: today.AddDate(0, 0, daysAhead).Format(time.DateOnly)})
	days := []ChangedDay{}
	for _, row := range rows {
		if len(days) == 0 || days[len(days)-1].Date != row.Date {
			days = append(days, ChangedDay{Date: row.Date})
		}
		days[len(days)-1].Count++
	}
	return days, err
}

func (s *Service) Changes(ctx context.Context, actor students.Student, date string) (Changes, error) {
	if err := actor.RequireAdmin(); err != nil {
		return Changes{}, err
	}
	day, err := s.parse(date)
	if err != nil {
		return Changes{}, err
	}
	return s.readChanges(ctx, s.base.Queries, day)
}

func (s *Service) readChanges(ctx context.Context, q *db.Queries, day time.Time) (Changes, error) {
	table, err := s.load(ctx, q, day, day)
	if err != nil {
		return Changes{}, err
	}
	planned, _, _ := table.planned(day)
	result := Changes{Date: day.Format(time.DateOnly), Planned: planned, Replacements: []Replacement{}}
	if planned == nil {
		result.Planned = []Lesson{}
	}
	for _, row := range table.replacements {
		result.Replacements = append(result.Replacements, Replacement{Pair: int(row.LessonNumber), Time: text(row.ExamTime),
			Subject: row.NewSubject, Teacher: text(row.Teacher), Room: text(row.Room), Note: text(row.SourceNote)})
	}
	result.Revision = Revision(result.Replacements)
	return result, nil
}

// SaveChanges замінює весь перелік замін дня. Вилучені заміни лишаються в базі як архівні.
func (s *Service) SaveChanges(ctx context.Context, actor students.Student, date, known string, changes []Replacement) error {
	day, err := s.parse(date)
	if err != nil {
		return err
	}
	if err := cleanChanges(changes); err != nil {
		return err
	}
	return s.edit(ctx, actor, "save_replacements", fmt.Sprintf("%s: %d", date, len(changes)), func(q *db.Queries) error {
		current, err := s.readChanges(ctx, q, day)
		if err != nil {
			return err
		}
		if current.Revision != known {
			return stale()
		}
		return s.writeChanges(ctx, q, current, changes)
	})
}

func (s *Service) writeChanges(ctx context.Context, q *db.Queries, current Changes, changes []Replacement) error {
	if err := q.ArchiveReplacements(ctx, db.ArchiveReplacementsParams{GroupName: s.group, Date: current.Date}); err != nil {
		return err
	}
	for _, change := range changes {
		err := q.SaveReplacement(ctx, db.SaveReplacementParams{Date: current.Date, GroupName: s.group, LessonNumber: int32(change.Pair),
			OldSubject: optional(subjects(current.Planned, change.Pair)), NewSubject: change.Subject, Teacher: optional(change.Teacher),
			Room: optional(change.Room), SourceNote: optional(change.Note), ExamTime: optional(change.Time)})
		if err != nil {
			return err
		}
	}
	return nil
}

// Check повертає впорядковані заміни або причину, через яку їх не можна опублікувати на цей день.
func (s *Service) Check(date string, changes []Replacement) ([]Replacement, error) {
	result := slices.Clone(changes)
	if err := cleanChanges(result); err != nil {
		return changes, err
	}
	_, err := s.parse(date)
	return result, err
}

// Existing повертає заміни, які вже діють цього дня.
func (s *Service) Existing(ctx context.Context, q *db.Queries, date string) ([]Replacement, error) {
	day, err := time.ParseInLocation(time.DateOnly, date, s.location)
	if err != nil {
		return nil, nil // Дату ще треба виправити.
	}
	current, err := s.readChanges(ctx, q, day)
	return current.Replacements, err
}

// Publish зберігає всі заміни дня й повідомляє групу в транзакції викликача. Права перевіряє викликач.
func (s *Service) Publish(ctx context.Context, q *db.Queries, date string, changes []Replacement) error {
	changes, err := s.Check(date, changes)
	if err != nil {
		return err
	}
	day, err := s.parse(date)
	if err != nil {
		return err
	}
	current, err := s.readChanges(ctx, q, day)
	if err != nil {
		return err
	}
	if err := s.writeChanges(ctx, q, current, changes); err != nil {
		return err
	}
	err = s.announce(ctx, q, day, true)
	if apperr.CodeOf(err) == "announced" {
		return nil // Розклад дня не змінився, друге повідомлення зайве.
	}
	return err
}

func cleanChanges(changes []Replacement) error {
	if len(changes) > maxChanges {
		return apperr.New(apperr.Invalid, "На один день можна зберегти до %d замін.", maxChanges)
	}
	seen := map[string]bool{}
	for i := range changes {
		change := &changes[i]
		change.Subject, change.Teacher = strings.TrimSpace(change.Subject), strings.TrimSpace(change.Teacher)
		change.Room, change.Note = strings.TrimSpace(change.Room), strings.TrimSpace(change.Note)
		if tooLong(change.Subject, maxSubject) || tooLong(change.Teacher, maxNote) || tooLong(change.Room, maxNote) || tooLong(change.Note, maxNote) {
			return apperr.New(apperr.Invalid, "Текст заміни задовгий.")
		}
		if IsExam(change.Subject) {
			moment, err := time.Parse("15:04", change.Time)
			if err != nil {
				return apperr.New(apperr.Invalid, "Вкажіть час екзамену, наприклад 08:30.")
			}
			change.Time, change.Pair = moment.Format("15:04"), ExamPair(moment)
		} else {
			change.Time = ""
			if change.Subject == "" || change.Pair < 1 || change.Pair > maxPair {
				return apperr.New(apperr.Invalid, "Для кожної заміни вкажіть предмет і номер пари.")
			}
		}
		key := fmt.Sprint(change.Pair, strings.ToLower(change.Subject))
		if seen[key] {
			return apperr.New(apperr.Invalid, "«%s» повторюється на тій самій парі.", change.Subject)
		}
		seen[key] = true
	}
	return nil
}

// ExamPair: екзамен не за дзвінком отримує власний номер, щоб не замінити звичайну пару. Правило спільне з Python.
func ExamPair(moment time.Time) int {
	for _, pair := range Pairs {
		if pair.Start == moment.Format("15:04") {
			return pair.Number
		}
	}
	return 11 + moment.Hour()*60 + moment.Minute()
}

// IsExam: екзамен має власний час замість номера пари.
func IsExam(subject string) bool {
	words := strings.FieldsFunc(strings.ToLower(subject), func(r rune) bool { return !unicode.IsLetter(r) })
	return slices.ContainsFunc(words, func(word string) bool { return word == "екзамен" || word == "іспит" || word == "екз" })
}

// Saturdays повертає найближчі суботи, зокрема вихідні.
func (s *Service) Saturdays(ctx context.Context, actor students.Student) ([]Saturday, error) {
	if err := actor.RequireAdmin(); err != nil {
		return nil, err
	}
	now := s.now().In(s.location)
	first := now.AddDate(0, 0, (int(time.Saturday)-int(now.Weekday())+7)%7)
	if saturdayOver(first, now) {
		first = first.AddDate(0, 0, 7)
	}
	last := first.AddDate(0, 0, 7*(saturdays-1))
	rows, err := s.base.ListWorkingSaturdays(ctx, db.ListWorkingSaturdaysParams{First: first.Format(time.DateOnly), Last: last.Format(time.DateOnly)})
	if err != nil {
		return nil, err
	}
	result := make([]Saturday, saturdays)
	for i := range result {
		result[i].Date = first.AddDate(0, 0, 7*i).Format(time.DateOnly)
		for _, row := range rows {
			if row.Date != result[i].Date {
				continue
			}
			result[i].Day, result[i].Week = row.ReplacesDay, text(row.WeekType)
			if row.PairsCount != nil {
				result[i].Pairs = int(*row.PairsCount)
			}
		}
	}
	return result, nil
}

// SaveSaturday робить суботу робочою або вихідною.
func (s *Service) SaveSaturday(ctx context.Context, actor students.Student, saturday Saturday) error {
	day, err := s.parse(saturday.Date)
	if err != nil {
		return err
	}
	if day.Weekday() != time.Saturday {
		return apperr.New(apperr.Invalid, "Оберіть суботу.")
	}
	if saturdayOver(day, s.now().In(s.location)) {
		return apperr.New(apperr.Conflict, "Ця субота вже завершилася.")
	}
	known := saturday.Day == "" || (dayNames[saturday.Day] != "" && saturday.Day != "saturday" && saturday.Day != "sunday")
	if !known || (saturday.Week != "" && weekLabels[saturday.Week] == "") || saturday.Pairs < 0 || saturday.Pairs > len(Pairs) {
		return apperr.New(apperr.Invalid, "Перевірте день, тиждень і кількість пар.")
	}
	details := saturday.Date + ": вихідний"
	if saturday.Day != "" {
		details = saturday.Date + ": " + dayNames[saturday.Day]
	}
	return s.edit(ctx, actor, "save_saturday", details, func(q *db.Queries) error {
		if saturday.Day == "" {
			_, err := q.DeleteWorkingSaturday(ctx, saturday.Date)
			return err
		}
		params := db.SaveWorkingSaturdayParams{Date: saturday.Date, ReplacesDay: saturday.Day, WeekType: optional(saturday.Week)}
		if saturday.Pairs > 0 {
			count := int32(saturday.Pairs)
			params.PairsCount = &count
		}
		return q.SaveWorkingSaturday(ctx, params)
	})
}

func saturdayOver(day, now time.Time) bool { return !now.Before(at(day, saturdayEnds)) }

// Announce надсилає групі розклад зміненого дня. Той самий розклад двічі не надсилається.
func (s *Service) Announce(ctx context.Context, actor students.Student, date string) error {
	day, err := s.parse(date)
	if err != nil {
		return err
	}
	return s.edit(ctx, actor, "announce_schedule", date, func(q *db.Queries) error {
		return s.announce(ctx, q, day, false)
	})
}

// announce ставить у чергу повідомлення групі. confirmed дозволяє повідомити й про те, що замін немає.
func (s *Service) announce(ctx context.Context, q *db.Queries, day time.Time, confirmed bool) error {
	days, err := s.days(ctx, q, day, 1)
	if err != nil {
		return err
	}
	date := days[0].Date
	body, key := "📢 <b>Зміни в розкладі</b>\n\n"+days[0].HTML(), "schedule_announced:"+date
	previous, err := q.GetState(ctx, key)
	if err != nil && !database.Missing(err) {
		return err
	}
	changed := days[0].Instead != "" || slices.ContainsFunc(days[0].Lessons, func(lesson Lesson) bool { return lesson.Replacement })
	if previous == "" && !changed {
		if !confirmed {
			return apperr.New(apperr.Conflict, "У цей день змін немає.")
		}
		body = "✅ <b>Замін немає</b>\n\n" + days[0].HTML()
	}
	current := Revision(body)
	if previous == current {
		return apperr.WithCode(apperr.Conflict, "announced", "Групу вже повідомлено про цей розклад.")
	}
	if err := q.SetState(ctx, db.SetStateParams{Key: key, Value: current}); err != nil {
		return err
	}
	users, err := q.ListUsers(ctx)
	if err != nil {
		return err
	}
	sent := s.now().UnixNano()
	for _, user := range users {
		if user.IsBlocked {
			continue
		}
		err := notifications.Queue(ctx, q, notifications.Message{
			TelegramID: user.TelegramID, Key: fmt.Sprintf("%s:%d:%d", key, sent, user.TelegramID), Body: body})
		if err != nil {
			return err
		}
	}
	return nil
}

// parse приймає лише сьогоднішній або майбутній день: минулий розклад не змінюють.
func (s *Service) parse(date string) (time.Time, error) {
	day, err := time.ParseInLocation(time.DateOnly, date, s.location)
	if err != nil {
		return day, apperr.New(apperr.Invalid, "Вкажіть правильну дату.")
	}
	now := s.now().In(s.location)
	if date < now.Format(time.DateOnly) {
		return day, apperr.New(apperr.Conflict, "Цей день уже минув.")
	}
	if date > now.AddDate(0, 0, daysAhead).Format(time.DateOnly) {
		return day, apperr.New(apperr.Invalid, "Дата занадто далека.")
	}
	return day, nil
}

// Reference — розклад, за яким розшифровують таблицю замін на цю дату.
func (s *Service) Reference(ctx context.Context, date string) (planned []Lesson, timetable []BaseLesson, week string, err error) {
	day, err := time.ParseInLocation(time.DateOnly, date, s.location)
	if err != nil {
		return nil, nil, "", apperr.New(apperr.Invalid, "Вкажіть правильну дату.")
	}
	table, err := s.load(ctx, s.base.Queries, day, day)
	if err != nil {
		return nil, nil, "", err
	}
	planned, week, _ = table.planned(day)
	all, err := readTimetable(ctx, s.base.Queries)
	return planned, all.Lessons, week, err
}

func stale() error {
	return apperr.WithCode(apperr.Conflict, "stale", "Розклад щойно змінив інший координатор. Перевірте його ще раз.")
}

// Revision — короткий відбиток даних: за ним видно, що екран застарів.
func Revision(value any) string {
	raw, _ := json.Marshal(value) // Структури лише з рядками й числами завжди перетворюються на JSON.
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:12])
}

func tooLong(value string, limit int) bool { return utf8.RuneCountInString(value) > limit }

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
