package api

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/schedule"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const maxPhoto = 5 << 20

func (s *server) timetable(r *http.Request, student students.Student) (any, error) {
	return s.Schedule.Timetable(r.Context(), student)
}

func (s *server) saveSlot(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Revision string   `json:"revision"`
		Day      string   `json:"day"`
		Weeks    []string `json:"weeks"`
		Pair     int      `json:"pair"`
		Lessons  []struct {
			Subject  string             `json:"subject"`
			Note     string             `json:"note"`
			Teachers []schedule.Teacher `json:"teachers"`
		} `json:"lessons"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	slot := schedule.Slot{Revision: body.Revision, Day: body.Day, Weeks: body.Weeks, Pair: body.Pair}
	for _, lesson := range body.Lessons {
		slot.Lessons = append(slot.Lessons, schedule.BaseLesson{Subject: lesson.Subject, Note: lesson.Note, Teachers: lesson.Teachers})
	}
	if err := s.Schedule.SaveSlot(r.Context(), student, slot); err != nil {
		return nil, err
	}
	return s.Schedule.Timetable(r.Context(), student)
}

func (s *server) sendTimetable(r *http.Request, student students.Student) (any, error) {
	file, err := s.Schedule.ExportFile(r.Context(), student)
	if err != nil {
		return nil, err
	}
	return nil, s.Files.SendFile(r.Context(), student.TelegramID, "schedule.json", file)
}

func (s *server) saveTimetable(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Revision string                     `json:"revision"`
		Days     map[string]json.RawMessage `json:"days"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if err := s.Schedule.SaveFile(r.Context(), student, body.Revision, body.Days); err != nil {
		return nil, err
	}
	return s.Schedule.Timetable(r.Context(), student)
}

// uploadPhoto приймає одне фото таблиці замін. Дві частини таблиці мають спільний album.
func (s *server) uploadPhoto(r *http.Request, student students.Student) (any, error) {
	if err := student.RequireAdmin(); err != nil {
		return nil, err
	}
	photo, err := io.ReadAll(io.LimitReader(r.Body, maxPhoto+1))
	if err != nil {
		return nil, err
	}
	if len(photo) > maxPhoto {
		return nil, apperr.New(apperr.Invalid, "Фото завелике: до 5 МБ.")
	}
	if kind := http.DetectContentType(photo); kind != "image/jpeg" && kind != "image/png" && kind != "image/webp" {
		return nil, apperr.New(apperr.Invalid, "Підтримуються фото JPEG, PNG і WebP.")
	}
	message, fileID, err := s.Files.UploadPhoto(r.Context(), student.TelegramID, photo)
	if err != nil {
		return nil, err
	}
	_, err = s.Imports.AddPhoto(r.Context(), student, r.URL.Query().Get("album"), message, fileID)
	return nil, err
}

func (s *server) changedDays(r *http.Request, student students.Student) (any, error) {
	return s.Schedule.ChangedDays(r.Context(), student)
}

func (s *server) changes(r *http.Request, student students.Student) (any, error) {
	return s.Schedule.Changes(r.Context(), student, r.PathValue("date"))
}

func (s *server) saveChanges(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Revision     string                 `json:"revision"`
		Replacements []schedule.Replacement `json:"replacements"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	date := r.PathValue("date")
	if err := s.Schedule.SaveChanges(r.Context(), student, date, body.Revision, body.Replacements); err != nil {
		return nil, err
	}
	return s.Schedule.Changes(r.Context(), student, date)
}

func (s *server) saturdays(r *http.Request, student students.Student) (any, error) {
	return s.Schedule.Saturdays(r.Context(), student)
}

func (s *server) saveSaturday(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Day   string `json:"day"`
		Week  string `json:"week"`
		Pairs int    `json:"pairs"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	saturday := schedule.Saturday{Date: r.PathValue("date"), Day: body.Day, Week: body.Week, Pairs: body.Pairs}
	return nil, s.Schedule.SaveSaturday(r.Context(), student, saturday)
}

func (s *server) announceSchedule(r *http.Request, student students.Student) (any, error) {
	return nil, s.Schedule.Announce(r.Context(), student, r.PathValue("date"))
}

func (s *server) importList(r *http.Request, student students.Student) (any, error) {
	return s.Imports.List(r.Context(), student)
}

func (s *server) saveImport(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Revision     string                 `json:"revision"`
		Date         string                 `json:"date"`
		Replacements []schedule.Replacement `json:"replacements"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return s.Imports.Save(r.Context(), student, r.PathValue("id"), body.Revision, body.Date, body.Replacements)
}

type decision struct {
	Revision string `json:"revision"`
}

func (s *server) publishImport(r *http.Request, student students.Student) (any, error) {
	var body decision
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return nil, s.Imports.Publish(r.Context(), student, r.PathValue("id"), body.Revision)
}

func (s *server) rejectImport(r *http.Request, student students.Student) (any, error) {
	var body decision
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return nil, s.Imports.Reject(r.Context(), student, r.PathValue("id"), body.Revision)
}
