package alerts

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/testdb"
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

func alert(title, kind, finished string) string {
	return fmt.Sprintf(`{"location_title":%q,"location_type":%q,"alert_type":"air_raid","finished_at":%s}`, title, kind, finished)
}

func TestParse(t *testing.T) {
	cases := []struct {
		name, body    string
		active, valid bool
	}{
		{"quiet", `{"alerts":[]}`, false, true},
		{"this district", `{"alerts":[` + alert(district, "raion", "null") + `]}`, true, true},
		{"finished", `{"alerts":[` + alert(district, "raion", `"2026-12-24T10:00:00Z"`) + `]}`, false, true},
		{"another district", `{"alerts":[` + alert("Шепетівський район", "raion", "null") + `]}`, false, true},
		{"community of the same name", `{"alerts":[` + alert(district, "hromada", "null") + `]}`, false, true},
		{"no list", `{"message":"ok"}`, false, false},
		{"unknown shape", `{"alerts":[{"id":1}]}`, false, false},
		{"not json", `<html>`, false, false},
	}
	for _, tc := range cases {
		active, err := parse(strings.NewReader(tc.body))
		if active != tc.active || (err == nil) != tc.valid {
			t.Errorf("%s: active=%v, err=%v", tc.name, active, err)
		}
	}
}

type world struct {
	*Service
	t      *testing.T
	time   time.Time
	status int
	body   string
	header string
	calls  int
}

const (
	quiet = `{"alerts":[]}`
	loud  = `{"alerts":[{"location_title":"Хмельницький район","location_type":"raion","finished_at":null}]}`
)

func newWorld(t *testing.T, base *database.DB) *world {
	w := &world{t: t, time: time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC), status: http.StatusOK, body: quiet}
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, r *http.Request) {
		w.calls++
		if r.Header.Get("Authorization") != "Bearer synthetic" {
			t.Errorf("unexpected credentials")
		}
		if w.header != "" {
			response.Header().Set("Retry-After", w.header)
		}
		response.WriteHeader(w.status)
		fmt.Fprint(response, w.body)
	}))
	t.Cleanup(server.Close)
	w.Service = New(base, "synthetic")
	w.url, w.now = server.URL, func() time.Time { return w.time }
	return w
}

// pass рухає час кроками фонової роботи.
func (w *world) pass(duration time.Duration) {
	w.t.Helper()
	for end := w.time.Add(duration); w.time.Before(end); {
		w.time = w.time.Add(5 * time.Second)
		if err := w.Watch(w.t.Context()); err != nil {
			w.t.Fatal(err)
		}
	}
}

func (w *world) expect(paused bool, when string) {
	w.t.Helper()
	if w.Paused() != paused {
		w.t.Fatalf("%s: paused = %v", when, !paused)
	}
}

func TestPauseAndGrace(t *testing.T) {
	w := newWorld(t, testdb.New(t))
	w.expect(true, "before the first check")
	w.pass(4 * time.Minute)
	w.expect(true, "during the first grace period")
	w.pass(2 * time.Minute)
	w.expect(false, "after a calm check")
	w.body = loud
	w.pass(20 * time.Second)
	w.expect(true, "during the alert")
	w.body = quiet
	w.pass(4 * time.Minute)
	w.expect(true, "right after the alert")
	w.pass(2 * time.Minute)
	w.expect(false, "after the grace period")
	w.time = w.time.Add(61 * time.Second)
	w.expect(true, "when checks stopped")
}

func TestFailuresPauseAndBackOff(t *testing.T) {
	w := newWorld(t, testdb.New(t))
	w.pass(6 * time.Minute)
	w.expect(false, "at the start")
	w.status, w.header = http.StatusTooManyRequests, "90"
	w.pass(20 * time.Second)
	w.expect(true, "after a failure")
	w.status, w.header, w.calls = http.StatusOK, "", 0
	w.pass(time.Minute)
	if w.calls != 0 {
		t.Errorf("the server asked to wait, but got %d requests", w.calls)
	}
	w.pass(3 * time.Minute)
	if w.calls < 3 || w.calls > 5 {
		t.Errorf("a limited client must check every 45 s, got %d requests in 3 minutes", w.calls)
	}
}

func TestPauseReturnsTimeEvenAfterRestart(t *testing.T) {
	base := testdb.New(t)
	w := newWorld(t, base)
	w.pass(6 * time.Minute)
	start := w.time.Unix()
	_, err := base.Pool.Exec(t.Context(), `
		INSERT INTO users (id, telegram_id, full_name) VALUES (1, 1, 'Студент Перший');
		INSERT INTO queue_sessions (id, subject_id, teacher_id) VALUES (1, 1, 1);
		INSERT INTO queue_entries (id, session_id, user_id, position) VALUES (1, 1, 1, 1);
		INSERT INTO lesson_runs (id, session_id, started_at, ends_at) VALUES (1, 1, 0, 1 << 30);`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = base.Pool.Exec(t.Context(), `UPDATE lesson_runs SET started_at = $1::bigint, ends_at = $1::bigint + 90000`, start)
	if err != nil {
		t.Fatal(err)
	}
	_, err = base.Pool.Exec(t.Context(), `INSERT INTO lesson_attendance (run_id, entry_id, user_id, state, token, deadline, turn_due)
		VALUES (1, 1, 1, 'called', 'x', $1::bigint + 600, 0)`, start)
	if err != nil {
		t.Fatal(err)
	}
	w.body = loud
	w.pass(10 * time.Minute)

	restarted := newWorld(t, base)
	restarted.time = w.time.Add(5 * time.Minute) // Сервер не працював п'ять хвилин.
	restarted.pass(6 * time.Minute)
	restarted.expect(false, "after the alert")

	var deadline, due, started, ends int64
	err = base.Pool.QueryRow(t.Context(), `SELECT a.deadline, a.turn_due, r.started_at, r.ends_at FROM lesson_attendance a JOIN lesson_runs r ON r.id = a.run_id`).
		Scan(&deadline, &due, &started, &ends)
	if err != nil {
		t.Fatal(err)
	}
	// 10 хв тривоги (мінус час до першої перевірки) + 5 хв простою + 5 хв після відбою.
	if shift := deadline - start - 600; shift < 19*60 || shift > 21*60 || started-start != shift {
		t.Errorf("deadline moved by %d s, start by %d s", shift, started-start)
	}
	if due != 0 || ends != start+90000 {
		t.Errorf("due = %d, the end moved by %d s", due, ends-start-90000)
	}
}
