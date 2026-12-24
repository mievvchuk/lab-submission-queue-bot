package polls

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/testdb"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

var boss = students.Student{TelegramID: 1, Name: "Коваль Ольга", Admin: true}

func student(id int64) students.Student {
	return students.Student{TelegramID: id, Name: fmt.Sprintf("Студент %d", id)}
}

func newPolls(t *testing.T) (*Service, *database.DB) {
	t.Helper()
	base := testdb.New(t)
	_, err := base.Pool.Exec(t.Context(), `INSERT INTO users (telegram_id, full_name, is_blocked) VALUES
		(1, 'Коваль Ольга', FALSE), (2, 'Мельник Павло', FALSE), (3, 'Обмежений Студент', TRUE), (-1, 'Без Телеграму', FALSE)`)
	if err != nil {
		t.Fatal(err)
	}
	return NewService(base, time.UTC, 0), base
}

func queued(t *testing.T, base *database.DB, prefix string) (count int, body string) {
	t.Helper()
	err := base.Pool.QueryRow(t.Context(), "SELECT count(*), COALESCE(max(body), '') FROM notifications WHERE dedupe_key LIKE $1", prefix+"%").Scan(&count, &body)
	if err != nil {
		t.Fatal(err)
	}
	return count, body
}

func TestVoting(t *testing.T) {
	s, base := newPolls(t)
	ctx := t.Context()
	draft := Draft{Question: " Коли <консультація>? ", Options: []string{"Понеділок", "Середа", "П'ятниця"}, Multiple: true}
	if err := s.Create(ctx, boss, draft); err != nil {
		t.Fatal(err)
	}
	if count, body := queued(t, base, "poll:"); count != 2 || !strings.Contains(body, "Коли &lt;консультація&gt;?") {
		t.Errorf("%d messages: %s", count, body)
	}
	vote := func(id int64, option int) Poll {
		t.Helper()
		poll, err := s.Vote(ctx, student(id), 1, option)
		if err != nil {
			t.Fatal(err)
		}
		return poll
	}
	vote(1, 0)
	vote(1, 1)
	poll := vote(2, 1)
	if poll.Total != 2 || poll.Options[1].Votes != 2 || poll.Options[0].Mine || !poll.Options[1].Mine || poll.Options[1].Voters[0] != "Коваль Ольга" {
		t.Errorf("unexpected poll: %+v", poll)
	}
	if poll = vote(2, 1); poll.Results || poll.Options[1].Votes != 0 || poll.Total != 1 {
		t.Errorf("results are visible without a vote: %+v", poll)
	}
	if err := s.Close(ctx, boss, 1); err != nil {
		t.Fatal(err)
	}
	if count, body := queued(t, base, "poll-closed:"); count != 2 || !strings.Contains(body, "100% (1)") {
		t.Errorf("%d summaries: %s", count, body)
	}
	if err := s.Close(ctx, boss, 1); !apperr.Is(err, apperr.Conflict) {
		t.Errorf("closed twice: %v", err)
	}
}

func TestSingleChoiceAnonymousAndExpired(t *testing.T) {
	s, base := newPolls(t)
	ctx := t.Context()
	now := time.Now()
	s.now = func() time.Time { return now }
	if err := s.Create(ctx, boss, Draft{Question: "Так?", Options: []string{"Так", "Ні"}, Anonymous: true, Minutes: 10}); err != nil {
		t.Fatal(err)
	}
	for _, option := range []int{0, 1} {
		if _, err := s.Vote(ctx, student(2), 1, option); err != nil {
			t.Fatal(err)
		}
	}
	poll, err := s.Get(ctx, student(2), 1)
	if err != nil || poll.Total != 1 || poll.Options[0].Votes != 0 || poll.Options[1].Votes != 1 || len(poll.Options[1].Voters) != 0 {
		t.Errorf("unexpected poll: %+v, %v", poll, err)
	}
	if err := s.CloseExpired(ctx); err != nil {
		t.Fatal(err)
	}
	if count, _ := queued(t, base, "poll-closed:"); count != 0 {
		t.Error("closed too early")
	}
	now = now.Add(11 * time.Minute)
	if _, err := s.Vote(ctx, student(2), 1, 0); !apperr.Is(err, apperr.Conflict) {
		t.Errorf("voted after the end: %v", err)
	}
	for range 2 {
		if err := s.CloseExpired(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if count, _ := queued(t, base, "poll-closed:"); count != 2 {
		t.Errorf("%d summaries", count)
	}
}

// Закрите опитування попередньої версії зберегло лише загальні підсумки.
func TestOldPoll(t *testing.T) {
	s, base := newPolls(t)
	ctx := t.Context()
	_, err := base.Pool.Exec(ctx, `INSERT INTO polls (question, options_json, target, status, created_by, closes_at)
		VALUES ('Старе', '["А", "Б"]', 'group', 'closed', 1, '2026-10-01T10:00:00.123456+00:00')`)
	if err == nil {
		_, err = base.Pool.Exec(ctx, "INSERT INTO poll_instances (poll_id, chat_id, message_id, tg_poll_id, options_counts_json) VALUES (1, -5, 1, 'x', '[3, 1]')")
	}
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx, student(2))
	if err != nil || len(list) != 1 || list[0].Total != 4 || list[0].Options[0].Votes != 3 || list[0].Active {
		t.Errorf("unexpected polls: %+v, %v", list, err)
	}
}

func TestDraftIsChecked(t *testing.T) {
	s, _ := newPolls(t)
	two := []string{"Так", "Ні"}
	for name, draft := range map[string]Draft{
		"short question": {Question: "?", Options: two}, "one option": {Question: "Питання", Options: two[:1]},
		"repeated option": {Question: "Питання", Options: []string{"Так", " Так "}}, "empty option": {Question: "Питання", Options: []string{"Так", ""}},
		"too long": {Question: "Питання", Options: two, Minutes: maxMinutes + 1},
	} {
		if err := s.Create(t.Context(), boss, draft); !apperr.Is(err, apperr.Invalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := s.Create(t.Context(), student(2), Draft{Question: "Питання", Options: two}); !apperr.Is(err, apperr.Forbidden) {
		t.Errorf("a student created a poll: %v", err)
	}
}
