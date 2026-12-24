package api

import (
	"net/http"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/polls"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

func (s *server) polls(r *http.Request, student students.Student) (any, error) {
	return s.Polls.List(r.Context(), student)
}

func (s *server) vote(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Option int `json:"option"`
	}
	id, err := withQueue(r, &body)
	if err != nil {
		return nil, err
	}
	return s.Polls.Vote(r.Context(), student, id, body.Option)
}

func (s *server) createPoll(r *http.Request, student students.Student) (any, error) {
	var draft polls.Draft
	if err := decode(r, &draft); err != nil {
		return nil, err
	}
	return nil, s.Polls.Create(r.Context(), student, draft)
}

func (s *server) closePoll(r *http.Request, student students.Student) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	return nil, s.Polls.Close(r.Context(), student, id)
}
