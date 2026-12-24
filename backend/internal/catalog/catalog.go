// Package catalog — предмети, викладачі, лабораторні та правила групи з таблиць catalog_*.
package catalog

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
)

// Типи черг.
const (
	Lesson       = "lesson"
	Consultation = "consultation"
)

const (
	MinMinutes = 5
	maxLabs    = 20
	// testBase відділяє тести від лабораторних у номерах журналу.
	testBase = 50
)

type Teacher struct {
	ID   int32
	Name string
}

type Subject struct {
	ID       int32
	Name     string
	Archived bool // Нових черг немає, журнал та історія лишаються.
	Teachers []Teacher
}

type Lab struct {
	Number     int
	Title      string
	MinMinutes int
	MaxMinutes int
}

// Work — рядок журналу: лабораторна, тест або курсова.
type Work struct {
	Number       int
	Title        string
	Parts        int
	OptionalLast bool // Остання оцінка необов'язкова й не входить до потрібної кількості.
	Attestation  int  // 1 або 2; 0 — робота поза атестаціями (курсова).
}

type layout struct {
	first, tests, firstTests int
	title                    string
	optional                 bool
	parts                    []int
}

type priority struct {
	from, to string
	skip     []int32
	students map[int32][]string // Викладач → студенти з курсовою.
}

// Catalog — незмінний знімок каталогу.
type Catalog struct {
	Subjects   []Subject
	labs       map[int32][]Lab
	aliases    map[string]string
	short      map[string]string
	shortcuts  map[string]string
	extra      []string
	subgroups  map[[2]int32]int
	layouts    map[string]layout // Ключ — нормалізована назва предмета.
	coursework string            // Ключ предмета з курсовою.
	parent     string            // Ключ предмета, до другої атестації якого входить курсова.
	priority   *priority
	// Розшифрування таблиць замін: скорочення предмета й початок прізвища викладача.
	fullSubjects, fullTeachers map[string]string
}

func (c *Catalog) Subject(id int32) (Subject, bool) {
	index := slices.IndexFunc(c.Subjects, func(s Subject) bool { return s.ID == id })
	if index < 0 {
		return Subject{}, false
	}
	return c.Subjects[index], true
}

// Active — предмети, для яких можна створювати черги.
func (c *Catalog) Active() []Subject {
	return slices.DeleteFunc(slices.Clone(c.Subjects), func(s Subject) bool { return s.Archived })
}

func (s Subject) Teacher(id int32) (Teacher, bool) {
	index := slices.IndexFunc(s.Teachers, func(t Teacher) bool { return t.ID == id })
	if index < 0 {
		return Teacher{}, false
	}
	return s.Teachers[index], true
}

// Names повертає назви навіть для видаленого предмета: історія має лишатися читабельною.
func (c *Catalog) Names(subjectID, teacherID int32) (subject, teacher string) {
	found, ok := c.Subject(subjectID)
	if !ok {
		return "Предмет", "Викладач"
	}
	if person, ok := found.Teacher(teacherID); ok {
		return found.Name, person.Name
	}
	return found.Name, "Викладач"
}

// ShortName — скорочення для вузьких кнопок Telegram.
func (c *Catalog) ShortName(name string) string {
	if short := c.short[c.Key(name)]; short != "" {
		return short
	}
	return name
}

// FullSubject розшифровує скорочення з таблиці замін: «ТМБ» → «Тестовий модуль Бета (ТМБ)».
func (c *Catalog) FullSubject(name string) string {
	full, ok := c.fullSubjects[strings.ToLower(strings.NewReplacer(".", "", " ", "").Replace(name))]
	switch {
	case !ok:
		return name
	case strings.ToUpper(name) == name:
		return full + " (" + name + ")"
	default:
		return full
	}
}

// FullTeacher доповнює прізвище з таблиці замін ініціалами.
func (c *Catalog) FullTeacher(name string) string {
	surname, _, _ := strings.Cut(strings.ToLower(name), " ")
	for _, key := range slices.Sorted(maps.Keys(c.fullTeachers)) {
		if key != "" && strings.Contains(surname, key) {
			return c.fullTeachers[key]
		}
	}
	return name
}

func normalized(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, value)
}

func plainKey(name string) string {
	return strings.ReplaceAll(normalized(name), "проект", "проєкт")
}

var decorated = regexp.MustCompile(`^(.*?)\s*\(([^()]*)\)\s*$`)

// Key — стабільний ключ предмета: за ним звіряються розклад, журнал і каталог.
func (c *Catalog) Key(name string) string {
	resolve := func(key string) string {
		if target, ok := c.aliases[key]; ok {
			return target
		}
		return key
	}
	// «Повна назва (АБР)» — той самий предмет, якщо обидві частини ведуть до одного ключа.
	if parts := decorated.FindStringSubmatch(name); parts != nil {
		base, suffix := resolve(plainKey(parts[1])), resolve(plainKey(parts[2]))
		if base == suffix {
			return base
		}
	}
	return resolve(plainKey(name))
}

// Find шукає предмет журналу за назвою, скороченням або початком назви.
func (c *Catalog) Find(label string) []GradeSubject {
	key := c.Key(label)
	if key == "" {
		return nil
	}
	if target, ok := c.shortcuts[key]; ok {
		key = c.Key(target)
	}
	var exact, prefix []GradeSubject
	for _, subject := range c.GradeSubjects() {
		switch {
		case subject.Key == key:
			exact = append(exact, subject)
		case strings.HasPrefix(subject.Key, key):
			prefix = append(prefix, subject)
		}
	}
	if exact != nil {
		return exact
	}
	return prefix
}

func (c *Catalog) Labs(subjectID int32) []Lab { return c.labs[subjectID] }

// SelectLabs перевіряє вибір студента й повертає номери за зростанням.
func (c *Catalog) SelectLabs(subjectID int32, numbers []int) ([]int, error) {
	labs := c.labs[subjectID]
	if len(labs) == 0 {
		return nil, apperr.New(apperr.Invalid, "У цій черзі немає переліку лабораторних.")
	}
	sorted := slices.Sorted(slices.Values(numbers))
	if len(sorted) == 0 || len(slices.Compact(slices.Clone(sorted))) != len(sorted) {
		return nil, apperr.New(apperr.Invalid, "Оберіть конкретні лабораторні без повторів.")
	}
	for _, number := range sorted {
		if !slices.ContainsFunc(labs, func(lab Lab) bool { return lab.Number == number }) {
			return nil, apperr.New(apperr.Invalid, "Такої лабораторної немає в переліку цього предмета.")
		}
	}
	return sorted, nil
}

// TimeLimit — найбільший сумарний час для обраних робіт.
func (c *Catalog) TimeLimit(subjectID int32, numbers []int) int {
	total := 0
	for _, lab := range c.labs[subjectID] {
		if slices.Contains(numbers, lab.Number) {
			total += lab.MaxMinutes
		}
	}
	return total
}

func (c *Catalog) CheckMinutes(subjectID int32, numbers []int, minutes int) error {
	if minutes < MinMinutes {
		return apperr.New(apperr.Invalid, "Введіть цілу кількість хвилин, не менше %d.", MinMinutes)
	}
	if limit := c.TimeLimit(subjectID, numbers); minutes > limit {
		return apperr.New(apperr.Invalid, "Максимальний час для обраних лабораторних — %d хв.", limit)
	}
	return nil
}

// Subgroup повертає підгрупу, для якої призначено чергу; 0 — для всієї групи.
func (c *Catalog) Subgroup(subjectID, teacherID int32) int {
	return c.subgroups[[2]int32{subjectID, teacherID}]
}

// IsCoursework — черга з курсової завжди є консультацією.
func (c *Catalog) IsCoursework(subjectID int32) bool {
	subject, ok := c.Subject(subjectID)
	return ok && strings.Contains(subject.Name, "Курсова")
}

// CourseworkFirst каже, чи студент із курсовою стає попереду цього дня.
func (c *Catalog) CourseworkFirst(subjectID, teacherID int32, fullName string, today time.Time) bool {
	day := today.Format(time.DateOnly)
	if c.priority == nil || day < c.priority.from || day > c.priority.to || slices.Contains(c.priority.skip, subjectID) {
		return false
	}
	return slices.ContainsFunc(c.priority.students[teacherID], func(name string) bool {
		return comparableName(name) == comparableName(fullName)
	})
}

var apostrophes = strings.NewReplacer("`", "'", "’", "'", "ʼ", "'")

func comparableName(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(apostrophes.Replace(name)), " "))
}

// GradeSubject — предмет журналу з його роботами.
type GradeSubject struct {
	Key           string
	Name          string
	Works         []Work
	CourseworkFor string // Для курсової: предмет, до якого входить її оцінка.
}

// GradeSubjects — предмети журналу в українському алфавітному порядку.
func (c *Catalog) GradeSubjects() []GradeSubject {
	var result []GradeSubject
	seen := map[string]bool{}
	add := func(name string) {
		if key := c.Key(name); key != "" && !seen[key] {
			seen[key] = true
			result = append(result, c.GradeSubject(name))
		}
	}
	for _, subject := range c.Subjects {
		add(subject.Name)
	}
	for _, name := range c.extra {
		add(name)
	}
	slices.SortFunc(result, func(a, b GradeSubject) int { return CompareUkrainian(a.Name, b.Name) })
	return result
}

// GradeSubject будує структуру журналу одного предмета.
func (c *Catalog) GradeSubject(name string) GradeSubject {
	subject := GradeSubject{Key: c.Key(name), Name: name}
	if c.coursework != "" && subject.Key == c.coursework {
		subject.CourseworkFor = c.parent
		subject.Works = []Work{{Number: 1, Title: "Курсова робота", Parts: 1}}
		return subject
	}
	plan, ok := c.layouts[subject.Key]
	if !ok {
		subject.Works = []Work{{Number: 1, Title: "Оцінка", Parts: 1, Attestation: 1}}
		return subject
	}
	title := plan.title
	if title == "" {
		title = "ЛР"
	}
	single := len(plan.parts) == 1 && plan.parts[0] == 1 && plan.tests == 0
	for i, parts := range plan.parts {
		work := Work{Number: i + 1, Title: title, Parts: parts, OptionalLast: plan.optional, Attestation: half(i+1, plan.first)}
		if !single {
			work.Title = fmt.Sprintf("%s %d", title, i+1)
		}
		subject.Works = append(subject.Works, work)
	}
	for n := 1; n <= plan.tests; n++ {
		subject.Works = append(subject.Works, Work{Number: testBase + n, Title: fmt.Sprintf("Тест %d", n), Parts: 1, Attestation: half(n, plan.firstTests)})
	}
	return subject
}

func half(number, first int) int {
	if number <= first {
		return 1
	}
	return 2
}

const alphabet = "абвгґдеєжзиіїйклмнопрстуфхцчшщьюя"

// CompareUkrainian упорядковує за українською абеткою, де «і», «ї», «є», «ґ» стоять на своїх місцях.
func CompareUkrainian(a, b string) int {
	return slices.Compare(sortKey(a), sortKey(b))
}

func sortKey(name string) []int {
	var key []int
	for _, r := range strings.ToLower(name) {
		if strings.ContainsRune("'’ʼ`", r) {
			continue
		}
		if unicode.IsSpace(r) {
			key = append(key, 0)
		} else if index := strings.IndexRune(alphabet, r); index >= 0 {
			key = append(key, index/2+1)
		} else {
			key = append(key, 100+int(r))
		}
	}
	return key
}
