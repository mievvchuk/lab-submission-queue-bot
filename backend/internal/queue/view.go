package queue

import (
	"context"
	"slices"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/semester"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const placesAfterEnd = 5 // Скільки місць пропонувати після останнього зайнятого.

// Queue — черга очима конкретного студента. Бот і Mini App показують ті самі дані.
type Queue struct {
	ID           int32   `json:"id"`
	SubjectID    int32   `json:"subjectId"`
	Subject      string  `json:"subject"`
	ShortSubject string  `json:"shortSubject"`
	Teacher      string  `json:"teacher"`
	Type         string  `json:"type"`
	State        State   `json:"state"`
	StateLabel   string  `json:"stateLabel"`
	Description  string  `json:"description"`
	Capacity     *int32  `json:"capacity"`
	Subgroup     int     `json:"subgroup"` // 0 — для всієї групи.
	Available    bool    `json:"available"`
	Count        int     `json:"count"`
	Mine         *Entry  `json:"mine"`
	Ahead        int     `json:"ahead"`
	Labs         []Lab   `json:"labs"`
	Suggested    *Intent `json:"suggested"`
	Lesson       *Lesson `json:"lesson"`
	Planned      *Start  `json:"planned"`
	Entries      []Entry `json:"entries"`
	FreePlaces   []int   `json:"freePlaces"` // Місця, які можна обрати під час запису.
}

// Entry — місце в черзі. Порожнє ім'я означає вільне місце.
type Entry struct {
	ID          int32  `json:"id"`
	Revision    int32  `json:"revision"`
	Position    int    `json:"position"`
	Name        string `json:"name"`
	Mine        bool   `json:"mine"`
	Status      Status `json:"status"`
	StatusLabel string `json:"statusLabel"`
	Labs        []int  `json:"labs"`
	Minutes     int    `json:"minutes"`
	Wish        string `json:"wish"`
}

type Lab struct {
	Number     int    `json:"number"`
	Title      string `json:"title"`
	MaxMinutes int    `json:"maxMinutes"`
	Done       bool   `json:"done"`
}

// Intent — вибір, який дозволяє записатися одним натисканням.
type Intent struct {
	Labs    []int `json:"labs"`
	Minutes int   `json:"minutes"`
}

// Lesson — поточна здача.
type Lesson struct {
	EndsAt     time.Time  `json:"endsAt"`
	Collecting bool       `json:"collecting"`
	Current    string     `json:"current"` // Кого викликано зараз.
	Token      string     `json:"token"`   // Право студента відповісти на поточне запитання.
	Turn       Turn       `json:"turn"`
	TurnLabel  string     `json:"turnLabel"`
	Deadline   *time.Time `json:"deadline"`
	TurnEnds   *time.Time `json:"turnEnds"`
}

// Start — призначений початок консультації.
type Start struct {
	StartsAt time.Time `json:"startsAt"`
	Minutes  int       `json:"minutes"`
}

// List повертає всі незавершені черги. Спершу ті, де студент уже записаний.
func (s *Service) List(ctx context.Context, student students.Student) ([]Queue, error) {
	sessions, err := s.base.ListSessions(ctx)
	if err != nil {
		return nil, err
	}
	queues, err := s.views(ctx, student, sessions)
	slices.SortStableFunc(queues, func(a, b Queue) int { return rank(a) - rank(b) })
	return queues, err
}

func rank(queue Queue) int {
	switch {
	case queue.Mine != nil:
		return 0
	case queue.Available:
		return 1
	default:
		return 2
	}
}

func (s *Service) Get(ctx context.Context, student students.Student, queueID int32) (Queue, error) {
	session, err := s.base.GetSession(ctx, queueID)
	if database.Missing(err) || err == nil && State(session.Status) == Archived {
		return Queue{}, Archived.CanJoin()
	}
	if err != nil {
		return Queue{}, err
	}
	queues, err := s.views(ctx, student, []db.QueueSession{session})
	if err != nil {
		return Queue{}, err
	}
	return queues[0], nil
}

func (s *Service) views(ctx context.Context, student students.Student, sessions []db.QueueSession) ([]Queue, error) {
	if len(sessions) == 0 {
		return []Queue{}, nil
	}
	snapshot, err := s.catalog.Get(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now().In(s.location)
	ids := make([]int32, len(sessions))
	for i, session := range sessions {
		ids[i] = session.ID
	}
	rows, err := s.base.ListEntries(ctx, ids)
	if err != nil {
		return nil, err
	}
	entries := map[int32][]db.ListEntriesRow{}
	for _, row := range rows {
		entries[row.SessionID] = append(entries[row.SessionID], row)
	}
	done, err := s.PassedLabs(ctx, student.ID, semester.Of(now).Start(s.location))
	if err != nil {
		return nil, err
	}
	runs, err := s.base.ListActiveRunsOf(ctx, db.ListActiveRunsOfParams{Now: now.Unix(), SessionIds: ids})
	if err != nil {
		return nil, err
	}
	turns := map[int32][]db.ListTurnsRow{}
	lessons := map[int32]*db.ListActiveRunsOfRow{}
	if len(runs) > 0 {
		runIDs := make([]int32, len(runs))
		for i := range runs {
			runIDs[i] = runs[i].ID
			lessons[runs[i].SessionID] = &runs[i]
		}
		rows, err := s.base.ListTurns(ctx, runIDs)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			turns[row.SessionID] = append(turns[row.SessionID], row)
		}
	}
	plans, err := s.planned(ctx, sessions)
	if err != nil {
		return nil, err
	}
	queues := make([]Queue, len(sessions))
	for i, session := range sessions {
		queue := describe(snapshot, session, student, done[session.SubjectID])
		queue.addEntries(entries[session.ID], turns[session.ID], student.ID)
		if run := lessons[session.ID]; run != nil {
			queue.addLesson(run, turns[session.ID], student.ID, now)
		}
		queue.Planned = plans[session.ID]
		queues[i] = queue
	}
	return queues, nil
}

func describe(snapshot *catalog.Catalog, session db.QueueSession, student students.Student, done []int) Queue {
	subject, teacher := snapshot.Names(session.SubjectID, session.TeacherID)
	state := State(session.Status)
	queue := Queue{
		ID: session.ID, SubjectID: session.SubjectID, Subject: subject, ShortSubject: snapshot.ShortName(subject), Teacher: teacher,
		Type: session.QueueType, State: state, StateLabel: state.Label(), Description: session.Description, Capacity: session.Capacity,
		Subgroup: snapshot.Subgroup(session.SubjectID, session.TeacherID), Labs: []Lab{}, Entries: []Entry{}, FreePlaces: []int{},
	}
	queue.Available = queue.Subgroup == 0 || queue.Subgroup == student.Subgroup
	for _, lab := range snapshot.Labs(session.SubjectID) {
		passed := slices.Contains(done, lab.Number)
		queue.Labs = append(queue.Labs, Lab{Number: lab.Number, Title: lab.Title, MaxMinutes: lab.MaxMinutes, Done: passed})
		if queue.Suggested == nil && !passed {
			queue.Suggested = &Intent{Labs: []int{lab.Number}, Minutes: lab.MaxMinutes}
		}
	}
	if len(queue.Labs) == 0 {
		queue.Suggested = &Intent{Labs: []int{}}
	}
	return queue
}

func (q *Queue) addEntries(rows []db.ListEntriesRow, turns []db.ListTurnsRow, studentID int32) {
	for _, row := range rows {
		entry := Entry{ID: row.ID, Revision: row.EntryRevision, Position: int(value(row.Position)), Labs: readLabs(row.SelectedLabs),
			Minutes: int(value(row.PlannedMinutes)), Mine: value(row.UserID) == studentID}
		if row.UserID != nil {
			q.Count++
			turn := TurnNone
			if found := turnOf(turns, row.ID); found != nil {
				turn = Turn(found.State)
			}
			entry.Name, entry.Status = *row.FullName, StatusOf(row.Status, turn)
			entry.StatusLabel = entry.Status.Label()
		}
		if row.UserID == nil {
			q.FreePlaces = append(q.FreePlaces, entry.Position)
		}
		if row.SwapWish != nil {
			entry.Wish = *row.SwapWish
		}
		q.Entries = append(q.Entries, entry)
		if entry.Mine {
			q.Mine = &entry
			q.Ahead = q.Count - 1
		}
	}
	for place := len(rows) + 1; place <= min(len(rows)+placesAfterEnd, MaxPosition); place++ {
		q.FreePlaces = append(q.FreePlaces, place)
	}
}

func (q *Queue) addLesson(run *db.ListActiveRunsOfRow, turns []db.ListTurnsRow, studentID int32, now time.Time) {
	lesson := &Lesson{EndsAt: time.Unix(run.EndsAt, 0).UTC(), Collecting: collecting(run, turns, now)}
	if busy := findTurn(turns, Turn.Busy); busy != nil {
		lesson.Current = busy.FullName
	}
	q.Lesson = lesson
	index := slices.IndexFunc(turns, func(row db.ListTurnsRow) bool { return row.UserID == studentID })
	if index < 0 {
		return
	}
	own := turns[index]
	lesson.Token, lesson.Turn, lesson.TurnLabel = own.Token, Turn(own.State), Turn(own.State).Label()
	lesson.Deadline, lesson.TurnEnds = moment(own.Deadline), moment(own.TurnDue)
	if !lesson.Turn.Eligible() {
		return
	}
	// Під час здачі відсутні студенти не стоять попереду тих, хто вже на місці.
	q.Ahead = 0
	for _, row := range turns {
		state := Turn(row.State)
		if row.ID != own.ID && !lesson.Turn.Busy() && (state.Busy() || state == TurnPresent && row.Position < own.Position) {
			q.Ahead++
		}
	}
}

func moment(seconds *int64) *time.Time {
	if seconds == nil || *seconds == 0 {
		return nil
	}
	value := time.Unix(*seconds, 0).UTC()
	return &value
}

// PassedLabs — номери лабораторних, зданих у чергах від початку семестру, за предметами.
func (s *Service) PassedLabs(ctx context.Context, userID int32, since time.Time) (map[int32][]int, error) {
	rows, err := s.base.ListPassedLabs(ctx, db.ListPassedLabsParams{UserID: userID, Since: since})
	result := map[int32][]int{}
	for _, row := range rows {
		result[row.SubjectID] = append(result[row.SubjectID], readLabs(&row.PassedLabs)...)
	}
	for id, labs := range result {
		slices.Sort(labs)
		result[id] = slices.Compact(labs)
	}
	return result, err
}

// Past — завершений запис з історії студента.
type Past struct {
	ID          int32      `json:"id"`
	Subject     string     `json:"subject"`
	Teacher     string     `json:"teacher"`
	Type        string     `json:"type"`
	Status      Status     `json:"status"`
	StatusLabel string     `json:"statusLabel"`
	Labs        []int      `json:"labs"`
	JoinedAt    time.Time  `json:"joinedAt"`
	FinishedAt  *time.Time `json:"finishedAt"`
}

const historyPage = 20

// History повертає сторінку історії (від 1) і чи є наступна.
func (s *Service) History(ctx context.Context, student students.Student, page int) ([]Past, bool, error) {
	snapshot, err := s.catalog.Get(ctx)
	if err != nil {
		return nil, false, err
	}
	page = min(max(page, 1), 1000)
	rows, err := s.base.ListHistory(ctx, db.ListHistoryParams{
		TelegramID: student.TelegramID, PageSize: historyPage + 1, Skip: int32((page - 1) * historyPage)})
	if err != nil {
		return nil, false, err
	}
	more := len(rows) > historyPage
	if more {
		rows = rows[:historyPage]
	}
	result := make([]Past, len(rows))
	for i, row := range rows {
		subject, teacher := snapshot.Names(row.SubjectID, row.TeacherID)
		status := StatusOf(row.Status, TurnNone)
		result[i] = Past{ID: row.ID, Subject: subject, Teacher: teacher, Type: row.QueueType, Status: status, StatusLabel: status.Label(),
			Labs: readLabs(&row.PassedLabs), JoinedAt: row.CreatedAt, FinishedAt: row.CompletedAt}
	}
	return result, more, nil
}
