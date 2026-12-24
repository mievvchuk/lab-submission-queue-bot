package api

import (
	"net/http"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/queue"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

func (s *server) queues(r *http.Request, student students.Student) (any, error) {
	return s.Queues.List(r.Context(), student)
}

func (s *server) queue(r *http.Request, student students.Student) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	return s.Queues.Get(r.Context(), student, id)
}

// after повертає оновлену чергу, щоб екран не робив другого запиту.
func (s *server) after(r *http.Request, student students.Student, id int32, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return s.Queues.Get(r.Context(), student, id)
}

func (s *server) createQueue(r *http.Request, student students.Student) (any, error) {
	var body struct {
		SubjectID int32  `json:"subjectId"`
		TeacherID int32  `json:"teacherId"`
		Type      string `json:"type"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	id, err := s.Queues.Create(r.Context(), student, body.SubjectID, body.TeacherID, body.Type)
	return s.after(r, student, id, err)
}

// withQueue читає id черги з адреси та тіло запиту, якщо воно потрібне.
func withQueue(r *http.Request, body any) (int32, error) {
	id, err := pathID(r, "id")
	if err == nil && body != nil {
		err = decode(r, body)
	}
	return id, err
}

func (s *server) updateQueue(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Description string `json:"description"`
		Capacity    *int   `json:"capacity"`
	}
	id, err := withQueue(r, &body)
	if err != nil {
		return nil, err
	}
	capacity := 0
	if body.Capacity != nil {
		capacity = *body.Capacity
	}
	return s.after(r, student, id, s.Queues.ChangeSettings(r.Context(), student, id, body.Description, capacity))
}

func (s *server) setQueueState(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Action queue.Action `json:"action"`
	}
	id, err := withQueue(r, &body)
	if err != nil {
		return nil, err
	}
	return nil, s.Queues.SetState(r.Context(), student, id, body.Action)
}

func (s *server) restartQueue(r *http.Request, student students.Student) (any, error) {
	id, err := withQueue(r, nil)
	if err != nil {
		return nil, err
	}
	created, err := s.Queues.Restart(r.Context(), student, id)
	return s.after(r, student, created, err)
}

func (s *server) callNext(r *http.Request, student students.Student) (any, error) {
	id, err := withQueue(r, nil)
	if err != nil {
		return nil, err
	}
	return s.after(r, student, id, s.Queues.Next(r.Context(), student, id))
}

func (s *server) startLesson(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Minutes  int        `json:"minutes"`
		StartsAt *time.Time `json:"startsAt"`
	}
	id, err := withQueue(r, &body)
	if err != nil {
		return nil, err
	}
	if body.StartsAt != nil {
		return s.after(r, student, id, s.Queues.PlanLesson(r.Context(), student, id, *body.StartsAt, body.Minutes))
	}
	return s.after(r, student, id, s.Queues.StartLesson(r.Context(), student, id, body.Minutes))
}

func (s *server) stopLesson(r *http.Request, student students.Student) (any, error) {
	id, err := withQueue(r, nil)
	if err != nil {
		return nil, err
	}
	return s.after(r, student, id, s.Queues.StopLesson(r.Context(), student, id))
}

func (s *server) joinQueue(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Labs     []int `json:"labs"`
		Minutes  int   `json:"minutes"`
		Position int   `json:"position"`
	}
	id, err := withQueue(r, &body)
	if err != nil {
		return nil, err
	}
	return s.after(r, student, id, s.Queues.Join(r.Context(), student, id, queue.Plan(body)))
}

func (s *server) addToQueue(r *http.Request, student students.Student) (any, error) {
	var body struct {
		StudentID int32 `json:"studentId"`
		Position  int   `json:"position"`
	}
	id, err := withQueue(r, &body)
	if err != nil {
		return nil, err
	}
	return s.after(r, student, id, s.Queues.AddStudent(r.Context(), student, id, body.StudentID, body.Position))
}

// entryRequest — спільні поля дій над записом. Належність запису студенту перевіряє сервіс черги.
type entryRequest struct {
	QueueID  int32 `json:"queueId"`
	Revision int32 `json:"revision"`
}

func (e *entryRequest) head() *entryRequest { return e }

type entryBody interface{ head() *entryRequest }

func entryRef(r *http.Request, body entryBody) (queue.Ref, int32, error) {
	id, err := pathID(r, "id")
	if err == nil {
		err = decode(r, body)
	}
	return queue.Ref{ID: id, Revision: body.head().Revision}, body.head().QueueID, err
}

func (s *server) changePlan(r *http.Request, student students.Student) (any, error) {
	var body struct {
		entryRequest
		Labs    []int `json:"labs"`
		Minutes int   `json:"minutes"`
	}
	ref, id, err := entryRef(r, &body)
	if err != nil {
		return nil, err
	}
	return s.after(r, student, id, s.Queues.ChangePlan(r.Context(), student, id, ref, body.Labs, body.Minutes))
}

func (s *server) leaveQueue(r *http.Request, student students.Student) (any, error) {
	var body entryRequest
	ref, id, err := entryRef(r, &body)
	if err != nil {
		return nil, err
	}
	return s.after(r, student, id, s.Queues.Leave(r.Context(), student, id, ref))
}

func (s *server) completeEntry(r *http.Request, student students.Student) (any, error) {
	var body struct {
		entryRequest
		Labs []int `json:"labs"`
	}
	ref, id, err := entryRef(r, &body)
	if err != nil {
		return nil, err
	}
	return s.after(r, student, id, s.Queues.Complete(r.Context(), student, id, ref, body.Labs))
}

func (s *server) finishAttempt(r *http.Request, student students.Student) (any, error) {
	var body entryRequest
	ref, id, err := entryRef(r, &body)
	if err != nil {
		return nil, err
	}
	return s.after(r, student, id, s.Queues.FinishAttempt(r.Context(), student, id, ref))
}

func (s *server) setWish(r *http.Request, student students.Student) (any, error) {
	var body struct {
		entryRequest
		Wish string `json:"wish"`
	}
	ref, id, err := entryRef(r, &body)
	if err != nil {
		return nil, err
	}
	return s.after(r, student, id, s.Queues.SetWish(r.Context(), student, id, ref, body.Wish))
}

func (s *server) offerSwap(r *http.Request, student students.Student) (any, error) {
	var body struct {
		entryRequest
		TargetID       int32 `json:"targetId"`
		TargetRevision int32 `json:"targetRevision"`
	}
	ref, id, err := entryRef(r, &body)
	if err != nil {
		return nil, err
	}
	return nil, s.Queues.OfferSwap(r.Context(), student, id, ref, queue.Ref{ID: body.TargetID, Revision: body.TargetRevision})
}

func (s *server) command(r *http.Request, student students.Student) (any, error) {
	var body struct {
		entryRequest
		Command  string `json:"command"`
		Position int    `json:"position"`
	}
	ref, id, err := entryRef(r, &body)
	if err != nil {
		return nil, err
	}
	return s.after(r, student, id, s.Queues.Command(r.Context(), student, id, ref, body.Command, body.Position))
}

func (s *server) respondTurn(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Token   string `json:"token"`
		Action  string `json:"action"`
		Minutes int    `json:"minutes"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	id, err := s.Queues.Respond(r.Context(), student, body.Token, body.Action, body.Minutes)
	return s.after(r, student, id, err)
}

func (s *server) swaps(r *http.Request, student students.Student) (any, error) {
	return s.Queues.Swaps(r.Context(), student)
}

func (s *server) answerSwap(r *http.Request, student students.Student) (any, error) {
	var body struct {
		Accept bool `json:"accept"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	id, err := s.Queues.AnswerSwap(r.Context(), student, r.PathValue("token"), body.Accept)
	return s.after(r, student, id, err)
}

type historyResponse struct {
	Items []queue.Past `json:"items"`
	More  bool         `json:"more"`
}

func (s *server) history(r *http.Request, student students.Student) (any, error) {
	page, err := queryInt(r, "page", 1)
	if err != nil {
		return nil, err
	}
	items, more, err := s.Queues.History(r.Context(), student, page)
	return historyResponse{items, more}, err
}
