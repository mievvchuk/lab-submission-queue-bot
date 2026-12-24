package api

import (
	"net/http"
	"strconv"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

func (s *server) people(r *http.Request, student students.Student) (any, error) {
	return s.Admin.People(r.Context(), student)
}

func (s *server) addPerson(r *http.Request, student students.Student) (any, error) {
	var body nameRequest
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return nil, s.Admin.AddPerson(r.Context(), student, body.Name)
}

func (s *server) renamePerson(r *http.Request, student students.Student) (any, error) {
	var body nameRequest
	id, err := withQueue(r, &body)
	if err != nil {
		return nil, err
	}
	return nil, s.Admin.RenamePerson(r.Context(), student, id, body.Name)
}

func (s *server) deletePerson(r *http.Request, student students.Student) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	return nil, s.Admin.DeletePerson(r.Context(), student, id)
}

func (s *server) ban(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Days int `json:"days"`
	}
	id, err := withQueue(r, &body)
	if err != nil {
		return nil, err
	}
	return nil, s.Admin.Ban(r.Context(), student, id, body.Days)
}

func (s *server) unban(r *http.Request, student students.Student) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	return nil, s.Admin.Unban(r.Context(), student, id)
}

func (s *server) setCoordinator(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Enabled bool   `json:"enabled"`
		Role    string `json:"role"`
	}
	id, err := withQueue(r, &body)
	if err != nil {
		return nil, err
	}
	return nil, s.Students.SetCoordinator(r.Context(), student, id, body.Enabled, body.Role)
}

func (s *server) saveLab(r *http.Request, student students.Student) (any, error) {
	var body struct {
		SubjectID int32 `json:"subjectId"`
		subjectLab
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return nil, s.Admin.SaveLab(r.Context(), student, body.SubjectID, catalog.Lab(body.subjectLab))
}

func (s *server) deleteLab(r *http.Request, student students.Student) (any, error) {
	subjectID, err := pathID(r, "subject")
	if err != nil {
		return nil, err
	}
	number, err := strconv.Atoi(r.PathValue("number"))
	if err != nil {
		return nil, notFound()
	}
	return nil, s.Admin.DeleteLab(r.Context(), student, subjectID, number)
}

func (s *server) maintenance(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Enabled bool   `json:"enabled"`
		Until   string `json:"until"`
		Notify  bool   `json:"notify"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return nil, s.Admin.Maintenance(r.Context(), student, body.Enabled, body.Until, body.Notify)
}

func (s *server) announce(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Text string `json:"text"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return nil, s.Admin.Announce(r.Context(), student, body.Text)
}

func (s *server) log(r *http.Request, student students.Student) (any, error) {
	return s.Admin.Log(r.Context(), student)
}

func (s *server) reports(r *http.Request, student students.Student) (any, error) {
	return s.Admin.Reports(r.Context(), student)
}

func (s *server) closeReport(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Reply string `json:"reply"`
	}
	id, err := withQueue(r, &body)
	if err != nil {
		return nil, err
	}
	return nil, s.Admin.CloseReport(r.Context(), student, id, body.Reply)
}
