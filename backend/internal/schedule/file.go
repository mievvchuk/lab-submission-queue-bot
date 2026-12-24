package schedule

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const maxFileLessons = 400

// fileLesson — пара у файлі розкладу. Формат той самий, що й у попередньої версії, тому старі файли читаються.
type fileLesson struct {
	Pair     int       `json:"pair"`
	Number   int       `json:"number,omitempty"` // Давня назва поля pair.
	Subject  string    `json:"subject"`
	Week     string    `json:"week_type"`
	Note     string    `json:"note,omitempty"`
	Teacher  string    `json:"teacher,omitempty"`
	Room     string    `json:"room,omitempty"`
	Teachers []Teacher `json:"teachers,omitempty"`
}

var fileWeeks = map[string][]string{
	"": {"numerator", "denominator"}, "both": {"numerator", "denominator"}, "regular": {"numerator", "denominator"},
	"numerator": {"numerator"}, "denominator": {"denominator"},
}

// ExportFile повертає постійний розклад файлом JSON.
func (s *Service) ExportFile(ctx context.Context, actor students.Student) ([]byte, error) {
	table, err := s.Timetable(ctx, actor)
	if err != nil {
		return nil, err
	}
	days := map[string][]fileLesson{}
	for _, lesson := range table.Lessons {
		days[lesson.Day] = append(days[lesson.Day], fileLesson{Pair: lesson.Pair, Subject: lesson.Subject, Week: lesson.Week, Note: lesson.Note, Teachers: lesson.Teachers})
	}
	return json.MarshalIndent(days, "", "  ")
}

// SaveFile замінює весь постійний розклад вмістом файлу. Заміни та робочі суботи не змінюються.
func (s *Service) SaveFile(ctx context.Context, actor students.Student, revision string, days map[string]json.RawMessage) error {
	lessons, err := readFile(days)
	if err != nil {
		return err
	}
	return s.edit(ctx, actor, "import_timetable", fmt.Sprintf("%d пар", len(lessons)), func(q *db.Queries) error {
		current, err := readTimetable(ctx, q)
		if err != nil {
			return err
		}
		if current.Revision != revision {
			return stale()
		}
		if err := q.DeleteTimetable(ctx); err != nil {
			return err
		}
		places := map[string]int32{}
		for _, lesson := range lessons {
			place := fmt.Sprint(lesson.Day, lesson.Week, lesson.Pair)
			start, end, _ := clock(lesson.Pair)
			row := db.InsertLessonParams{DayKey: lesson.Day, WeekType: lesson.Week, Pair: int32(lesson.Pair), Position: places[place], Subject: lesson.Subject,
				Lessons: fmt.Sprintf("%d-%d", lesson.Pair*2-1, lesson.Pair*2), StartTime: start, EndTime: end, Note: lesson.Note}
			places[place]++
			if err := insertLesson(ctx, q, row, lesson.Teachers); err != nil {
				return err
			}
		}
		return nil
	})
}

func readFile(days map[string]json.RawMessage) ([]BaseLesson, error) {
	wrong := apperr.New(apperr.Invalid, "Файл має містити дні monday–sunday, а в кожному — перелік пар.")
	var result []BaseLesson
	places := map[string]int{}
	for day, raw := range days {
		if dayNames[day] == "" {
			return nil, wrong
		}
		// День — або перелік пар, або переліки за тижнями: regular, numerator, denominator.
		lists := map[string][]fileLesson{}
		var err error
		if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("[")) {
			var list []fileLesson
			err = json.Unmarshal(raw, &list)
			lists[""] = list
		} else {
			err = json.Unmarshal(raw, &lists)
		}
		if err != nil {
			return nil, wrong
		}
		for _, list := range slices.Sorted(maps.Keys(lists)) { // Порядок паралельних занять не має бути випадковим.
			for _, item := range lists[list] {
				week := item.Week
				if list != "" && list != "regular" {
					week = list
				}
				if item.Pair == 0 {
					item.Pair = item.Number
				}
				if _, _, ok := clock(item.Pair); !ok || fileWeeks[week] == nil || fileWeeks[list] == nil {
					return nil, apperr.New(apperr.Invalid, "%s: перевірте номер пари й тип тижня.", dayNames[day])
				}
				lesson := BaseLesson{Day: day, Pair: item.Pair, Subject: item.Subject, Note: item.Note, Teachers: item.Teachers}
				if len(lesson.Teachers) == 0 && item.Teacher+item.Room != "" {
					lesson.Teachers = []Teacher{{Name: item.Teacher, Room: item.Room}}
				}
				if err := lesson.clean(); err != nil {
					return nil, err
				}
				for _, lesson.Week = range fileWeeks[week] {
					place := fmt.Sprint(day, lesson.Week, lesson.Pair)
					if places[place]++; places[place] > maxPerPair {
						return nil, apperr.New(apperr.Invalid, "%s, %d пара: забагато паралельних занять.", dayNames[day], lesson.Pair)
					}
					result = append(result, lesson)
				}
			}
		}
	}
	if len(result) == 0 || len(result) > maxFileLessons {
		return nil, apperr.New(apperr.Invalid, "У файлі немає пар або їх забагато.")
	}
	return result, nil
}
