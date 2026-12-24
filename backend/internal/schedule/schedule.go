package schedule

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
)

const (
	numerator   = "numerator"
	denominator = "denominator"
)

var (
	weekLabels = map[string]string{numerator: "Чисельник", denominator: "Знаменник"}
	dayNames   = map[string]string{
		"monday": "Понеділок", "tuesday": "Вівторок", "wednesday": "Середа", "thursday": "Четвер",
		"friday": "П'ятниця", "saturday": "Субота", "sunday": "Неділя",
	}
	cancelled = []string{"", "—", "-", "немає пари", "нема пари", "пари немає", "скасовано", "пару скасовано",
		"немає заняття", "заняття немає", "занять немає"}
)

// Lesson — пара певного дня з уже врахованою заміною.
type Lesson struct {
	Pair        int       `json:"pair"`
	Subject     string    `json:"subject"`
	Teacher     string    `json:"teacher"`
	Room        string    `json:"room"`
	Start       string    `json:"start"`
	End         string    `json:"end"` // Порожній для екзамену: його тривалість невідома.
	Replacement bool      `json:"replacement"`
	Cancelled   bool      `json:"cancelled"`
	Note        string    `json:"note"`
	Teachers    []string  `json:"-"`
	Begins      time.Time `json:"-"`
	Ends        time.Time `json:"-"`
}

type Day struct {
	Date    string   `json:"date"`
	Name    string   `json:"name"`
	Week    string   `json:"week"`
	Today   bool     `json:"today"`
	Instead string   `json:"instead"` // Для робочої суботи: за розкладом якого дня.
	Lessons []Lesson `json:"lessons"`
}

type Service struct {
	SemesterEnd time.Time // Останній день занять; нульовий — без обмеження.

	base     *database.DB
	catalog  *catalog.Store
	group    string
	location *time.Location
	now      func() time.Time
}

func NewService(base *database.DB, store *catalog.Store, group string, location *time.Location) *Service {
	return &Service{base: base, catalog: store, group: group, location: location, now: time.Now}
}

// Today повертає розклад на сьогодні.
func (s *Service) Today(ctx context.Context) (Day, error) {
	days, err := s.Days(ctx, s.now(), 1)
	if err != nil {
		return Day{}, err
	}
	return days[0], nil
}

// Week повертає тиждень від понеділка. offset 1 — наступний. Субота є лише тоді, коли в ній є пари.
func (s *Service) Week(ctx context.Context, offset int) ([]Day, error) {
	today := s.now().In(s.location)
	monday := today.AddDate(0, 0, -(int(today.Weekday())+6)%7+7*offset)
	days, err := s.Days(ctx, monday, 7)
	return slices.DeleteFunc(days, func(day Day) bool {
		weekend := day.Name == dayNames["saturday"] || day.Name == dayNames["sunday"]
		return weekend && len(day.Lessons) == 0
	}), err
}

// Upcoming повертає count днів, починаючи через offset днів від сьогодні.
func (s *Service) Upcoming(ctx context.Context, offset, count int) ([]Day, error) {
	return s.Days(ctx, s.now().In(s.location).AddDate(0, 0, offset), count)
}

// Days будує розклад на кілька днів поспіль, починаючи з first.
func (s *Service) Days(ctx context.Context, first time.Time, count int) ([]Day, error) {
	return s.days(ctx, s.base.Queries, first, count)
}

func (s *Service) days(ctx context.Context, q *db.Queries, first time.Time, count int) ([]Day, error) {
	snapshot, err := s.catalog.Get(ctx)
	if err != nil {
		return nil, err
	}
	local := first.In(s.location)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, s.location)
	table, err := s.load(ctx, q, start, start.AddDate(0, 0, count-1))
	if err != nil {
		return nil, err
	}
	days := make([]Day, count)
	for i := range days {
		days[i] = table.day(snapshot, start.AddDate(0, 0, i), s.now().In(s.location))
	}
	return days, nil
}

type timetable struct {
	lessons      []db.ScheduleLesson
	teachers     map[int32][]db.ScheduleTeacher
	replacements []db.Replacement
	saturdays    []db.WorkingSaturday
	finished     map[string]int64
}

func (s *Service) load(ctx context.Context, q *db.Queries, first, last time.Time) (timetable, error) {
	table := timetable{teachers: map[int32][]db.ScheduleTeacher{}, finished: map[string]int64{}}
	from, to := first.Format(time.DateOnly), last.Format(time.DateOnly)
	var err error
	if table.lessons, err = q.ListLessons(ctx); err != nil {
		return table, err
	}
	teachers, err := q.ListLessonTeachers(ctx)
	if err != nil {
		return table, err
	}
	for _, teacher := range teachers {
		table.teachers[teacher.LessonID] = append(table.teachers[teacher.LessonID], teacher)
	}
	if table.replacements, err = q.ListReplacements(ctx, db.ListReplacementsParams{GroupName: s.group, First: from, Last: to}); err != nil {
		return table, err
	}
	if table.saturdays, err = q.ListWorkingSaturdays(ctx, db.ListWorkingSaturdaysParams{First: from, Last: to}); err != nil {
		return table, err
	}
	finished, err := q.ListFinishedSubjects(ctx)
	for _, subject := range finished {
		table.finished[subject.SubjectKey] = subject.CompletedAt
	}
	return table, err
}

// weekType: парний тиждень ISO — знаменник.
func weekType(day time.Time) string {
	if _, week := day.ISOWeek(); week%2 == 0 {
		return denominator
	}
	return numerator
}

// planned повертає пари дня без замін, тип тижня і день, за розкладом якого працює робоча субота.
func (t timetable) planned(date time.Time) (lessons []Lesson, week, instead string) {
	key, week := strings.ToLower(date.Weekday().String()), weekType(date)
	limit := 0
	for _, saturday := range t.saturdays {
		if saturday.Date != date.Format(time.DateOnly) {
			continue
		}
		key, instead = saturday.ReplacesDay, dayNames[saturday.ReplacesDay]
		if saturday.WeekType != nil && *saturday.WeekType != "" {
			week = *saturday.WeekType
		}
		if saturday.PairsCount != nil {
			limit = int(*saturday.PairsCount)
		}
	}
	return t.regular(key, week, limit), week, instead
}

func (t timetable) day(snapshot *catalog.Catalog, date, now time.Time) Day {
	planned, week, instead := t.planned(date)
	day := Day{Date: date.Format(time.DateOnly), Name: dayNames[strings.ToLower(date.Weekday().String())], Week: weekLabels[week], Instead: instead, Lessons: []Lesson{}}
	day.Today = day.Date == now.Format(time.DateOnly)
	lessons := t.replace(planned, day.Date)
	for _, lesson := range lessons {
		lesson.Begins = at(date, lesson.Start)
		lesson.Ends = lesson.Begins
		if lesson.End != "" {
			lesson.Ends = at(date, lesson.End)
		}
		lesson.Cancelled = lesson.Cancelled || isCancelled(lesson.Subject)
		// Предмет, усі пари якого вже відбулися, у майбутніх днях не показуємо. Остання пара лишається до дзвінка.
		finished, done := t.finished[snapshot.Key(lesson.Subject)]
		if done && !now.After(lesson.Ends) && lesson.Begins.Unix() != finished {
			continue
		}
		day.Lessons = append(day.Lessons, lesson)
	}
	return day
}

func (t timetable) regular(day, week string, limit int) []Lesson {
	var lessons []Lesson
	var pairs []int32
	for _, row := range t.lessons {
		if row.DayKey != day || row.WeekType != week {
			continue
		}
		if !slices.Contains(pairs, row.Pair) {
			pairs = append(pairs, row.Pair)
		}
		if limit > 0 && len(pairs) > limit {
			break // Робоча субота може бути коротшою за звичайний день.
		}
		lesson := Lesson{Pair: int(row.Pair), Subject: row.Subject, Teacher: row.Teacher, Room: row.Room,
			Start: row.StartTime, End: row.EndTime, Note: row.Note, Teachers: names(row.Teacher)}
		if start, end, ok := clock(lesson.Pair); ok {
			lesson.Start, lesson.End = start, end
		}
		if teachers := t.teachers[row.ID]; len(teachers) > 0 {
			var labels []string
			lesson.Teachers, lesson.Room = nil, ""
			for _, teacher := range teachers {
				label := teacher.Name
				if teacher.Room != nil && *teacher.Room != "" {
					label += " (" + *teacher.Room + ")"
				}
				labels = append(labels, label)
				lesson.Teachers = append(lesson.Teachers, teacher.Name)
			}
			lesson.Teacher = strings.Join(labels, ", ")
		}
		lessons = append(lessons, lesson)
	}
	return lessons
}

// replace підміняє пари оголошеними замінами цього дня.
func (t timetable) replace(planned []Lesson, date string) []Lesson {
	replaced := map[int]bool{}
	var changes []Lesson
	for _, row := range t.replacements {
		if row.Date != date {
			continue
		}
		pair := int(row.LessonNumber)
		replaced[pair] = true
		lesson := Lesson{Pair: pair, Subject: row.NewSubject, Teacher: text(row.Teacher), Room: text(row.Room), Note: text(row.SourceNote), Replacement: true}
		lesson.Start, lesson.End, _ = clock(pair)
		if exam := text(row.ExamTime); exam != "" {
			lesson.Start, lesson.End = exam, ""
		} else if original, ok := match(planned, pair, row.NewSubject); ok {
			// Викладача й аудиторію успадковуємо лише від однозначної пари, а не від іншої підгрупи.
			if lesson.Teacher == "" {
				lesson.Teacher = original.Teacher
			}
			if lesson.Room == "" {
				lesson.Room = original.Room
			}
			if text(row.Teacher) == "" {
				lesson.Teachers = original.Teachers
			}
		}
		if lesson.Teachers == nil {
			lesson.Teachers = names(lesson.Teacher)
		}
		if isCancelled(row.NewSubject) {
			lesson.Cancelled = true
			if original := subjects(planned, pair); original != "" {
				lesson.Subject = original // «Скасовано: Бази даних» зрозуміліше, ніж «Немає пари».
			}
		}
		changes = append(changes, lesson)
	}
	result := slices.DeleteFunc(slices.Clone(planned), func(lesson Lesson) bool { return replaced[lesson.Pair] })
	result = append(result, changes...)
	slices.SortStableFunc(result, func(a, b Lesson) int { return strings.Compare(a.Start, b.Start) })
	return result
}

func isCancelled(subject string) bool {
	return slices.Contains(cancelled, strings.ToLower(strings.TrimSpace(subject)))
}

// subjects — предмети, які мали бути на парі. У підгруп вони різні.
func subjects(planned []Lesson, pair int) string {
	var result []string
	for _, lesson := range planned {
		if lesson.Pair == pair && !slices.Contains(result, lesson.Subject) {
			result = append(result, lesson.Subject)
		}
	}
	return strings.Join(result, " / ")
}

func match(planned []Lesson, pair int, subject string) (Lesson, bool) {
	var same, exact []Lesson
	for _, lesson := range planned {
		if lesson.Pair != pair {
			continue
		}
		same = append(same, lesson)
		if lesson.Subject == subject {
			exact = append(exact, lesson)
		}
	}
	if len(same) > 1 {
		same = exact
	}
	if len(same) != 1 {
		return Lesson{}, false
	}
	return same[0], true
}

func clock(number int) (start, end string, ok bool) {
	for _, pair := range Pairs {
		if pair.Number == number {
			return pair.Start, pair.End, true
		}
	}
	return "", "", false
}

// names розбирає рядок «Прізвище І.Б. (101), Інший В.Г.» на імена.
func names(teacher string) []string {
	var result []string
	for part := range strings.FieldsFuncSeq(teacher, func(r rune) bool { return strings.ContainsRune(",;/\n", r) }) {
		name, _, _ := strings.Cut(part, "(")
		if name = strings.TrimSpace(name); name != "" {
			result = append(result, name)
		}
	}
	return result
}

func text(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}
