package api

import (
	"net/http"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

func (s *server) addSubject(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Name    string `json:"name"`
		Teacher string `json:"teacher"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return nil, s.Admin.AddSubject(r.Context(), student, body.Name, body.Teacher)
}

func (s *server) updateSubject(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Name     *string `json:"name"`
		Archived *bool   `json:"archived"`
	}
	id, err := withQueue(r, &body)
	if err != nil {
		return nil, err
	}
	switch {
	case (body.Name == nil) == (body.Archived == nil):
		return nil, apperr.New(apperr.Invalid, "Змініть назву або стан предмета.")
	case body.Name != nil:
		return nil, s.Admin.RenameSubject(r.Context(), student, id, *body.Name)
	default:
		return nil, s.Admin.ArchiveSubject(r.Context(), student, id, *body.Archived)
	}
}

func (s *server) deleteSubject(r *http.Request, student students.Student) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	return nil, s.Admin.DeleteSubject(r.Context(), student, id)
}

func (s *server) addTeacher(r *http.Request, student students.Student) (any, error) {
	var body nameRequest
	id, err := withQueue(r, &body)
	if err != nil {
		return nil, err
	}
	return nil, s.Admin.AddTeacher(r.Context(), student, id, body.Name)
}

func (s *server) removeTeacher(r *http.Request, student students.Student) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	teacher, err := pathID(r, "teacher")
	if err != nil {
		return nil, err
	}
	return nil, s.Admin.RemoveTeacher(r.Context(), student, id, teacher)
}

func (s *server) propose(r *http.Request, student students.Student) (any, error) {
	var body struct {
		SubjectID int32  `json:"subjectId"`
		Subject   string `json:"subject"`
		Teacher   string `json:"teacher"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return nil, s.Admin.Propose(r.Context(), student, body.SubjectID, body.Subject, body.Teacher)
}

func (s *server) proposals(r *http.Request, student students.Student) (any, error) {
	return s.Admin.Proposals(r.Context(), student)
}

func (s *server) decideProposal(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Approve bool `json:"approve"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return nil, s.Admin.Decide(r.Context(), student, r.PathValue("id"), body.Approve)
}

func (s *server) remaining(r *http.Request, _ students.Student) (any, error) {
	return s.Schedule.Remaining(r.Context())
}

func (s *server) saveRemaining(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Subject string `json:"subject"`
		Count   *int   `json:"count"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return nil, s.Schedule.SaveRemaining(r.Context(), student, body.Subject, body.Count)
}
