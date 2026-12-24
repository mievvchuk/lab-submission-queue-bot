package api

import (
	"net/http"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/grades"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

type settings struct {
	Schedule bool `json:"schedule"`
	Swaps    bool `json:"swaps"`
	Labs     bool `json:"labs"`
}

type profile struct {
	Name     string   `json:"name"`
	Subgroup int      `json:"subgroup"`
	Group    string   `json:"group"`
	Admin    bool     `json:"admin"`
	Owner    bool     `json:"owner"`
	Title    string   `json:"title"`
	Settings settings `json:"settings"`
}

func (s *server) describe(student students.Student) profile {
	return profile{Name: student.Name, Subgroup: student.Subgroup, Group: s.Group, Admin: student.Admin, Owner: student.Owner,
		Title: student.Title, Settings: settings(student.Settings)}
}

func (s *server) profile(_ *http.Request, student students.Student) (any, error) {
	return s.describe(student), nil
}

type nameRequest struct {
	Name string `json:"name"`
}

func (s *server) register(r *http.Request, telegramID int64) (any, error) {
	var body nameRequest
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	student, err := s.Students.Register(r.Context(), telegramID, body.Name)
	if err != nil {
		return nil, err
	}
	return s.describe(student), nil
}

func (s *server) updateProfile(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Name     *string `json:"name"`
		Subgroup *int    `json:"subgroup"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if (body.Name == nil) == (body.Subgroup == nil) {
		return nil, apperr.New(apperr.Invalid, "Змініть ім'я або підгрупу.")
	}
	var err error
	if body.Name != nil {
		student.Name, err = s.Students.Rename(r.Context(), student, *body.Name)
	} else if err = s.Students.SetSubgroup(r.Context(), student, *body.Subgroup); err == nil {
		student.Subgroup = *body.Subgroup
	}
	if err != nil {
		return nil, err
	}
	return s.describe(student), nil
}

func (s *server) updateSettings(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Schedule *bool `json:"schedule"`
		Swaps    *bool `json:"swaps"`
		Labs     *bool `json:"labs"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	saved, err := s.Students.ChangeSettings(r.Context(), student, students.SettingsChange(body))
	return settings(saved), err
}

type member struct {
	Name     string `json:"name"`
	Subgroup int    `json:"subgroup"`
	Role     string `json:"role"`
	Me       bool   `json:"me"`
}

type groupResponse struct {
	Name    string   `json:"name"`
	Members []member `json:"members"`
}

func (s *server) group(r *http.Request, student students.Student) (any, error) {
	members, err := s.Students.Group(r.Context(), student)
	if err != nil {
		return nil, err
	}
	response := groupResponse{Name: s.Group, Members: make([]member, len(members))}
	for i, item := range members {
		response.Members[i] = member(item)
	}
	return response, nil
}

type subjectLab struct {
	Number     int    `json:"number"`
	Title      string `json:"title"`
	MinMinutes int    `json:"minMinutes"`
	MaxMinutes int    `json:"maxMinutes"`
}

type subjectTeacher struct {
	ID       int32  `json:"id"`
	Name     string `json:"name"`
	Subgroup int    `json:"subgroup"`
}

type subject struct {
	ID         int32            `json:"id"`
	Name       string           `json:"name"`
	Coursework bool             `json:"coursework"`
	Archived   bool             `json:"archived"`
	Teachers   []subjectTeacher `json:"teachers"`
	Labs       []subjectLab     `json:"labs"`
}

func (s *server) subjects(r *http.Request, _ students.Student) (any, error) {
	snapshot, err := s.Catalog.Get(r.Context())
	if err != nil {
		return nil, err
	}
	response := make([]subject, len(snapshot.Subjects))
	for i, item := range snapshot.Subjects {
		row := subject{ID: item.ID, Name: item.Name, Archived: item.Archived, Coursework: snapshot.IsCoursework(item.ID), Teachers: []subjectTeacher{}, Labs: []subjectLab{}}
		for _, teacher := range item.Teachers {
			row.Teachers = append(row.Teachers, subjectTeacher{teacher.ID, teacher.Name, snapshot.Subgroup(item.ID, teacher.ID)})
		}
		for _, lab := range snapshot.Labs(item.ID) {
			row.Labs = append(row.Labs, subjectLab(lab))
		}
		response[i] = row
	}
	return response, nil
}

func (s *server) schedule(r *http.Request, _ students.Student) (any, error) {
	week, err := queryInt(r, "week", 0)
	if err != nil {
		return nil, err
	}
	if week < -20 || week > 20 {
		return nil, apperr.New(apperr.Invalid, "Цей тиждень поза межами розкладу.")
	}
	return s.Schedule.Week(r.Context(), week)
}

func (s *server) labs(r *http.Request, student students.Student) (any, error) {
	return s.Grades.Progress(r.Context(), student)
}

func (s *server) journal(r *http.Request, student students.Student) (any, error) {
	return s.Grades.Journal(r.Context(), student, r.URL.Query().Get("period"))
}

func (s *server) saveGrade(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Period   string `json:"period"`
		Subject  string `json:"subject"`
		Kind     string `json:"kind"`
		Number   int    `json:"number"`
		Part     int    `json:"part"`
		Grade    *int   `json:"grade"`
		Revision *int32 `json:"revision"`
		Note     string `json:"note"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if err := s.Grades.Save(r.Context(), student, grades.Change(body)); err != nil {
		return nil, err
	}
	return s.Grades.Journal(r.Context(), student, body.Period)
}

func (s *server) setControl(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Period  string `json:"period"`
		Subject string `json:"subject"`
		Control string `json:"control"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return nil, s.Grades.SetControl(r.Context(), student, body.Period, body.Subject, body.Control)
}

func (s *server) sendReport(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Text string `json:"text"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return nil, s.Admin.SendReport(r.Context(), student, body.Text, "")
}
