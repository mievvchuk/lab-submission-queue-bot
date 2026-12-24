package recognition

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// Оголошення текстом: «Завтра 4 пара за розкладом 1 пари вівторка».
var (
	notice      = regexp.MustCompile(`(?is)^\s*(післязавтра|завтра|сьогодні|\d{1,2}\.\d{1,2}\.\d{4}|\d{4}-\d{2}-\d{2})[\s,:].*пар.*(?:за|по|згідно\s+з)\s+розклад`)
	noticeGroup = regexp.MustCompile(`(?i)(?:^|\s)(\p{L}{1,5}[-–]\d{2,4})`)
	noticeDays  = map[string]int{"сьогодні": 0, "завтра": 1, "післязавтра": 2}
)

func IsNotice(text string) bool { return notice.MatchString(text) }

// ReadNotice перетворює оголошення на таблицю без рядків. sent — коли його написали: від цього залежить «завтра».
func ReadNotice(text, group string, sent time.Time) (Table, error) {
	found := notice.FindStringSubmatch(text)
	if found == nil || len(scheduleRef.FindAllString(text, -1)) != 1 {
		return Table{}, unreadable("Не вдалося визначити заміну. Надішліть одну зміну: «Завтра 4 пара за розкладом 1 пари вівторка».")
	}
	named := noticeGroup.FindAllStringSubmatch(text, -1)
	if len(named) > 0 && !slices.ContainsFunc(named, func(match []string) bool { return normalizeGroup(match[1]) == normalizeGroup(group) }) {
		return Table{}, unreadable("Оголошення стосується іншої групи.")
	}
	day := strings.ToLower(found[1])
	date := sent.AddDate(0, 0, noticeDays[day])
	if _, relative := noticeDays[day]; !relative {
		var err error
		if date, err = time.Parse("2.1.2006", day); err != nil {
			if date, err = time.Parse(time.DateOnly, day); err != nil {
				return Table{}, unreadable("Вкажіть правильну дату.")
			}
		}
	}
	return Table{Date: date.Format(time.DateOnly), Notes: []string{text}}, nil
}
