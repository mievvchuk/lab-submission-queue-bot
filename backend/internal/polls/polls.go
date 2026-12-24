// Package polls — опитування групи. Голосують кнопками в боті, у чаті групи або в Mini App.
package polls

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const (
	maxQuestion = 300
	maxOption   = 100
	maxOptions  = 10
	maxMinutes  = 7 * 24 * 60
	listSize    = 30
	shownVoters = 25
	barWidth    = 10

	groupState = "group_chat_id"
	groupChat  = "group" // Значення polls.target; інше — «private».
)

type Service struct {
	base        *database.DB
	location    *time.Location
	defaultChat int64 // Чат групи з конфігурації, якщо його ще не прив'язано командою.
	now         func() time.Time
}

func NewService(base *database.DB, location *time.Location, defaultChat int64) *Service {
	return &Service{base: base, location: location, defaultChat: defaultChat, now: time.Now}
}

// Draft — нове опитування. Minutes 0 — без терміну.
type Draft struct {
	Question  string   `json:"question"`
	Options   []string `json:"options"`
	Anonymous bool     `json:"anonymous"`
	Multiple  bool     `json:"multiple"`
	Group     bool     `json:"group"` // У чат групи, а не кожному окремо.
	Minutes   int      `json:"minutes"`
}

type Option struct {
	Text   string   `json:"text"`
	Votes  int      `json:"votes"`
	Mine   bool     `json:"mine"`
	Voters []string `json:"voters"` // Порожньо в анонімному опитуванні.
}

type Poll struct {
	ID        int32      `json:"id"`
	Question  string     `json:"question"`
	Options   []Option   `json:"options"`
	Anonymous bool       `json:"anonymous"`
	Multiple  bool       `json:"multiple"`
	Group     bool       `json:"group"`
	Active    bool       `json:"active"`
	ClosesAt  *time.Time `json:"closesAt"`
	Results   bool       `json:"results"` // Підсумки видно після голосування або закриття, щоб не впливати на вибір.
	Total     int        `json:"total"`   // Скільки людей проголосувало.
}

func (d *Draft) check() error {
	d.Question = strings.TrimSpace(d.Question)
	if length := utf8.RuneCountInString(d.Question); length < 3 || length > maxQuestion {
		return apperr.New(apperr.Invalid, "Питання має містити від 3 до %d символів.", maxQuestion)
	}
	if len(d.Options) < 2 || len(d.Options) > maxOptions {
		return apperr.New(apperr.Invalid, "Додайте від 2 до %d варіантів.", maxOptions)
	}
	for i, option := range d.Options {
		d.Options[i] = strings.TrimSpace(option)
		if length := utf8.RuneCountInString(d.Options[i]); length == 0 || length > maxOption {
			return apperr.New(apperr.Invalid, "Варіант має містити від 1 до %d символів.", maxOption)
		}
		if slices.Contains(d.Options[:i], d.Options[i]) {
			return apperr.New(apperr.Invalid, "Варіант «%s» повторюється.", d.Options[i])
		}
	}
	if d.Minutes < 0 || d.Minutes > maxMinutes {
		return apperr.New(apperr.Invalid, "Опитування може тривати не довше тижня.")
	}
	return nil
}

// Create зберігає опитування й надсилає його студентам або в чат групи.
func (s *Service) Create(ctx context.Context, actor students.Student, draft Draft) error {
	if err := actor.RequireAdmin(); err != nil {
		return err
	}
	if err := draft.check(); err != nil {
		return err
	}
	options, err := json.Marshal(draft.Options)
	if err != nil {
		return err
	}
	row := db.InsertPollParams{Question: draft.Question, OptionsJson: string(options), IsAnonymous: draft.Anonymous,
		AllowsMultiple: draft.Multiple, Target: "private", CreatedBy: actor.TelegramID}
	if draft.Group {
		row.Target = groupChat
	}
	if draft.Minutes > 0 {
		until := s.now().UTC().Add(time.Duration(draft.Minutes) * time.Minute).Format(time.RFC3339)
		row.ClosesAt = &until
	}
	return s.base.Tx(ctx, func(q *db.Queries) error {
		id, err := q.InsertPoll(ctx, row)
		if err != nil {
			return err
		}
		poll, err := s.get(ctx, q, id, 0)
		if err != nil {
			return err
		}
		if err := s.announce(ctx, q, poll, "poll", "🗳 <b>Нове опитування</b>\n\n"+s.HTML(poll), Buttons(poll)); err != nil {
			return err
		}
		return students.Audit(ctx, q, actor.TelegramID, "create_poll", draft.Question)
	})
}

func (s *Service) announce(ctx context.Context, q *db.Queries, poll Poll, kind, body string, buttons [][]notifications.Button) error {
	message := notifications.Message{Body: body, Buttons: buttons}
	if poll.Group {
		chat, err := s.chat(ctx, q)
		if err != nil {
			return err
		}
		if chat == 0 {
			return apperr.New(apperr.Conflict, "Чат групи не прив'язано. Додайте бота в чат і надішліть там /link_group.")
		}
		message.TelegramID, message.Group, message.Key = chat, true, fmt.Sprintf("%s:%d:group", kind, poll.ID)
		return notifications.Queue(ctx, q, message)
	}
	users, err := q.ListUsers(ctx)
	if err != nil {
		return err
	}
	for _, user := range users {
		if user.IsBlocked {
			continue
		}
		message.TelegramID, message.Key = user.TelegramID, fmt.Sprintf("%s:%d:%d", kind, poll.ID, user.TelegramID)
		if err := notifications.Queue(ctx, q, message); err != nil {
			return err
		}
	}
	return nil
}

// chat повертає чат групи або 0.
func (s *Service) chat(ctx context.Context, q *db.Queries) (int64, error) {
	value, err := q.GetState(ctx, groupState)
	if database.Missing(err) {
		return s.defaultChat, nil
	}
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(value, 10, 64)
}

// LinkGroup запам'ятовує чат, куди надсилати опитування групи.
func (s *Service) LinkGroup(ctx context.Context, actor students.Student, chatID int64) error {
	if err := actor.RequireAdmin(); err != nil {
		return err
	}
	return s.base.Tx(ctx, func(q *db.Queries) error {
		if err := q.SetState(ctx, db.SetStateParams{Key: groupState, Value: strconv.FormatInt(chatID, 10)}); err != nil {
			return err
		}
		return students.Audit(ctx, q, actor.TelegramID, "link_group", "")
	})
}

// List повертає активні опитування, а потім останні закриті.
func (s *Service) List(ctx context.Context, viewer students.Student) ([]Poll, error) {
	rows, err := s.base.ListPolls(ctx, listSize)
	if err != nil {
		return nil, err
	}
	return s.describe(ctx, s.base.Queries, rows, viewer.TelegramID)
}

// Get показує опитування очима студента. Порожній студент — вигляд для чату групи, без особистих позначок.
func (s *Service) Get(ctx context.Context, viewer students.Student, id int32) (Poll, error) {
	return s.get(ctx, s.base.Queries, id, viewer.TelegramID)
}

func (s *Service) get(ctx context.Context, q *db.Queries, id int32, viewer int64) (Poll, error) {
	row, err := q.GetPoll(ctx, id)
	if database.Missing(err) {
		return Poll{}, apperr.New(apperr.NotFound, "Опитування не знайдено.")
	}
	if err != nil {
		return Poll{}, err
	}
	polls, err := s.describe(ctx, q, []db.Poll{row}, viewer)
	if err != nil {
		return Poll{}, err
	}
	return polls[0], nil
}

func (s *Service) describe(ctx context.Context, q *db.Queries, rows []db.Poll, viewer int64) ([]Poll, error) {
	polls := make([]Poll, len(rows))
	index := map[int32]*Poll{}
	ids := make([]int32, len(rows))
	for i, row := range rows {
		poll := Poll{ID: row.ID, Question: row.Question, Anonymous: row.IsAnonymous, Multiple: row.AllowsMultiple,
			Group: row.Target == groupChat, Active: s.open(row), ClosesAt: closesAt(row)}
		var options []string
		if err := json.Unmarshal([]byte(row.OptionsJson), &options); err != nil {
			return nil, fmt.Errorf("poll %d: %w", row.ID, err)
		}
		for _, text := range options {
			poll.Options = append(poll.Options, Option{Text: text, Voters: []string{}})
		}
		polls[i], ids[i], index[row.ID] = poll, row.ID, &polls[i]
	}
	votes, err := q.ListVotes(ctx, ids)
	if err != nil {
		return nil, err
	}
	people := map[int32]map[int64]bool{}
	for _, vote := range votes {
		poll := index[vote.PollID]
		if vote.OptionIndex < 0 || int(vote.OptionIndex) >= len(poll.Options) {
			continue
		}
		option := &poll.Options[vote.OptionIndex]
		option.Votes++
		option.Mine = option.Mine || vote.VoterTelegramID == viewer
		if !poll.Anonymous {
			option.Voters = append(option.Voters, vote.Name)
		}
		if people[poll.ID] == nil {
			people[poll.ID] = map[int64]bool{}
		}
		people[poll.ID][vote.VoterTelegramID] = true
		poll.Total = len(people[poll.ID])
	}
	counts, err := q.ListPollCounts(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range counts {
		var numbers []int
		poll := index[row.PollID]
		if json.Unmarshal([]byte(row.Counts), &numbers) != nil || len(people[poll.ID]) > 0 || len(numbers) != len(poll.Options) {
			continue
		}
		for i, number := range numbers {
			poll.Options[i].Votes += number
			poll.Total += number
		}
	}
	for i := range polls {
		poll := &polls[i]
		poll.Results = !poll.Active || slices.ContainsFunc(poll.Options, func(option Option) bool { return option.Mine })
		if !poll.Results {
			for j := range poll.Options {
				poll.Options[j].Votes, poll.Options[j].Voters = 0, []string{}
			}
		}
	}
	return polls, nil
}

func closesAt(row db.Poll) *time.Time {
	if row.ClosesAt == nil {
		return nil
	}
	moment, err := time.Parse(time.RFC3339, *row.ClosesAt)
	if err != nil {
		return nil
	}
	return &moment
}

func (s *Service) open(row db.Poll) bool {
	until := closesAt(row)
	return row.Status == "active" && (until == nil || s.now().Before(*until))
}

// Vote обирає варіант, а повторне натискання скасовує вибір. Якщо варіант лише один, новий вибір замінює попередній.
func (s *Service) Vote(ctx context.Context, student students.Student, id int32, option int) (Poll, error) {
	var poll Poll
	err := s.base.Tx(ctx, func(q *db.Queries) error {
		row, err := q.LockPoll(ctx, id)
		if database.Missing(err) {
			return apperr.New(apperr.NotFound, "Опитування не знайдено.")
		}
		if err != nil {
			return err
		}
		if !s.open(row) {
			return apperr.New(apperr.Conflict, "Опитування вже закрито.")
		}
		before, err := s.get(ctx, q, id, student.TelegramID)
		if err != nil {
			return err
		}
		if option < 0 || option >= len(before.Options) {
			return apperr.New(apperr.Invalid, "Такого варіанта немає.")
		}
		index := int32(option)
		remove := db.DeleteVotesParams{PollID: id, VoterTelegramID: student.TelegramID}
		if before.Multiple {
			remove.OptionIndex = &index
		}
		if err := q.DeleteVotes(ctx, remove); err != nil {
			return err
		}
		if !before.Options[option].Mine {
			vote := db.InsertVoteParams{PollID: id, VoterTelegramID: student.TelegramID, VoterName: student.Name, OptionIndex: index}
			if err := q.InsertVote(ctx, vote); err != nil {
				return err
			}
		}
		poll, err = s.get(ctx, q, id, student.TelegramID)
		return err
	})
	return poll, err
}

// Close закриває опитування достроково.
func (s *Service) Close(ctx context.Context, actor students.Student, id int32) error {
	if err := actor.RequireAdmin(); err != nil {
		return err
	}
	return s.base.Tx(ctx, func(q *db.Queries) error {
		if err := s.finish(ctx, q, id); err != nil {
			return err
		}
		return students.Audit(ctx, q, actor.TelegramID, "close_poll", fmt.Sprint(id))
	})
}

// CloseExpired закриває опитування, термін яких минув.
func (s *Service) CloseExpired(ctx context.Context) error {
	rows, err := s.base.ListActivePolls(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if s.open(row) {
			continue
		}
		err := s.base.Tx(ctx, func(q *db.Queries) error { return s.finish(ctx, q, row.ID) })
		if err != nil && !apperr.Is(err, apperr.Conflict) {
			return err
		}
	}
	return nil
}

func (s *Service) finish(ctx context.Context, q *db.Queries, id int32) error {
	row, err := q.LockPoll(ctx, id)
	if database.Missing(err) {
		return apperr.New(apperr.NotFound, "Опитування не знайдено.")
	}
	if err != nil {
		return err
	}
	if row.Status != "active" {
		return apperr.New(apperr.Conflict, "Опитування вже закрито.")
	}
	if err := q.ClosePoll(ctx, id); err != nil {
		return err
	}
	poll, err := s.get(ctx, q, id, 0)
	if err != nil {
		return err
	}
	if chat, err := s.chat(ctx, q); err != nil || poll.Group && chat == 0 {
		return err // Чат відв'язали: підсумок лишається в Mini App.
	}
	return s.announce(ctx, q, poll, "poll-closed", s.HTML(poll), nil)
}

// HTML — опитування для Telegram: питання, а якщо підсумки вже можна бачити — смужки з відсотками.
func (s *Service) HTML(poll Poll) string {
	text := "📊 <b>" + html.EscapeString(poll.Question) + "</b>\n"
	for _, option := range poll.Options {
		if !poll.Results {
			text += "\n• " + html.EscapeString(option.Text)
			continue
		}
		share := 0
		if poll.Total > 0 {
			share = (option.Votes*100 + poll.Total/2) / poll.Total
		}
		filled := min(share*barWidth/100, barWidth)
		text += fmt.Sprintf("\n%s\n%s%s %d%% (%d)\n", html.EscapeString(option.Text),
			strings.Repeat("🟩", filled), strings.Repeat("⬜", barWidth-filled), share, option.Votes)
		if count := len(option.Voters); count > 0 {
			names := strings.Join(option.Voters[:min(count, shownVoters)], ", ")
			if count > shownVoters {
				names += fmt.Sprintf(" та ще %d", count-shownVoters)
			}
			text += "<i>" + html.EscapeString(names) + "</i>\n"
		}
	}
	var notes []string
	if poll.Anonymous {
		notes = append(notes, "анонімне")
	}
	if poll.Multiple {
		notes = append(notes, "можна обрати кілька")
	}
	switch {
	case !poll.Active:
		notes = append(notes, "закрито")
	case poll.ClosesAt != nil:
		notes = append(notes, "до "+poll.ClosesAt.In(s.location).Format("02.01 15:04"))
	}
	text += fmt.Sprintf("\nПроголосували: %d", poll.Total)
	if len(notes) > 0 {
		text += " · " + strings.Join(notes, " · ")
	}
	return text
}

// Buttons — варіанти для голосування. У закритого опитування кнопок немає.
func Buttons(poll Poll) [][]notifications.Button {
	if !poll.Active {
		return nil
	}
	var rows [][]notifications.Button
	for i, option := range poll.Options {
		text := option.Text
		if option.Mine {
			text = "✅ " + text
		}
		rows = append(rows, []notifications.Button{{Text: text, Data: fmt.Sprintf("v:%d:%d", poll.ID, i)}})
	}
	return rows
}
